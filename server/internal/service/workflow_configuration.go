package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/events"
	skillpkg "github.com/multica-ai/multica/server/internal/skill"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

type workflowConfigurationChanges struct {
	agents []pgtype.UUID
	skills []pgtype.UUID
}

// WorkflowRoleInstructions is shared by persisted role configuration and
// runtime claims. Instances continue to read their own immutable release.
func WorkflowRoleInstructions(release wf.Release, role string) string {
	file := release.Definition.RoleInstructions[role]
	if auxiliary := release.Definition.AuxiliaryRoles[role]; auxiliary != "" {
		file = auxiliary
	}
	return strings.TrimSpace(release.Bundle.Files[release.Definition.ContextFile] + "\n\n" + release.Bundle.Files[file])
}

// syncWorkflowConfiguration runs in the same transaction as release enablement.
// The existing configuration pages expose the active release's editable copies.
func (s *WorkflowService) syncWorkflowConfiguration(ctx context.Context, q *db.Queries, row db.WorkflowRelease) (workflowConfigurationChanges, error) {
	changes := workflowConfigurationChanges{}
	release, err := workflowRelease(row)
	if err != nil {
		return changes, err
	}
	entries := map[string]bool{}
	roleSkills := map[string]map[string]bool{}
	for _, stage := range release.Definition.Stages {
		if roleSkills[stage.Role] == nil {
			roleSkills[stage.Role] = map[string]bool{}
		}
		for _, entry := range stage.Skills {
			entries[entry] = true
			roleSkills[stage.Role][path.Base(path.Dir(entry))] = true
		}
	}
	paths := make([]string, 0, len(entries))
	for entry := range entries {
		paths = append(paths, entry)
	}
	sort.Strings(paths)
	skills := WorkflowSkills(WorkflowContext{ReleaseHash: release.Hash, Files: release.Bundle.Files, Contract: wf.Stage{Skills: paths}})
	skillIDs := map[string]pgtype.UUID{}
	for index, skill := range skills {
		if _, duplicate := skillIDs[skill.Name]; duplicate {
			return changes, workflowConflict("workflow skill directories have the same name: " + skill.Name)
		}
		existing, err := q.GetSkillByWorkspaceAndName(ctx, db.GetSkillByWorkspaceAndNameParams{WorkspaceID: row.WorkspaceID, Name: skill.Name})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return changes, err
		}
		config := map[string]any{}
		_ = json.Unmarshal(existing.Config, &config)
		if config == nil {
			config = map[string]any{}
		}
		config["workflow"] = map[string]string{"release_id": util.UUIDToString(row.ID), "name": row.Name, "version": row.Version, "path": paths[index]}
		_, description := skillpkg.ParseSkillFrontmatter(skill.Content)
		if errors.Is(err, pgx.ErrNoRows) {
			existing, err = q.CreateSkill(ctx, db.CreateSkillParams{WorkspaceID: row.WorkspaceID, Name: skill.Name, Description: description, Content: skill.Content, Config: workflowJSON(config), CreatedBy: row.CreatedBy})
		} else {
			existing, err = q.UpdateSkill(ctx, db.UpdateSkillParams{ID: existing.ID, Description: pgtype.Text{String: description, Valid: true}, Content: pgtype.Text{String: skill.Content, Valid: true}, Config: workflowJSON(config)})
		}
		if err != nil {
			return changes, err
		}
		if err = q.DeleteSkillFilesBySkill(ctx, existing.ID); err != nil {
			return changes, err
		}
		for _, file := range skill.Files {
			if _, err = q.UpsertSkillFile(ctx, db.UpsertSkillFileParams{SkillID: existing.ID, Path: file.Path, Content: file.Content}); err != nil {
				return changes, err
			}
		}
		skillIDs[skill.Name] = existing.ID
		changes.skills = append(changes.skills, existing.ID)
	}
	members, err := q.ListSquadMemberPreviewRows(ctx, row.WorkspaceID)
	if err != nil {
		return changes, err
	}
	agentRoles := map[pgtype.UUID][]string{}
	for _, member := range members {
		if member.MemberType != "agent" || (!slices.Contains(release.Definition.Roles, member.Role) && release.Definition.AuxiliaryRoles[member.Role] == "") {
			continue
		}
		if !slices.Contains(agentRoles[member.MemberID], member.Role) {
			agentRoles[member.MemberID] = append(agentRoles[member.MemberID], member.Role)
		}
	}
	for id, roles := range agentRoles {
		agent, err := q.GetAgentInWorkspace(ctx, db.GetAgentInWorkspaceParams{WorkspaceID: row.WorkspaceID, ID: id})
		if err != nil {
			return changes, err
		}
		if agent.ArchivedAt.Valid {
			continue
		}
		sort.Strings(roles)
		instructions := []string{}
		desired := map[string]bool{}
		for _, role := range roles {
			if len(roles) > 1 {
				instructions = append(instructions, fmt.Sprintf("# %s\n\n%s", role, WorkflowRoleInstructions(release, role)))
			} else {
				instructions = append(instructions, WorkflowRoleInstructions(release, role))
			}
			for name := range roleSkills[role] {
				desired[name] = true
			}
		}
		if _, err = q.UpdateAgent(ctx, db.UpdateAgentParams{ID: id, Instructions: pgtype.Text{String: strings.Join(instructions, "\n\n"), Valid: true}}); err != nil {
			return changes, err
		}
		if err = q.RemoveAllAgentSkills(ctx, id); err != nil {
			return changes, err
		}
		for name := range desired {
			if err = q.AddAgentSkill(ctx, db.AddAgentSkillParams{AgentID: id, SkillID: skillIDs[name]}); err != nil {
				return changes, err
			}
		}
		changes.agents = append(changes.agents, id)
	}
	return changes, nil
}

func (s *WorkflowService) publishWorkflowConfiguration(ws pgtype.UUID, changes workflowConfigurationChanges) {
	if s.Bus == nil {
		return
	}
	for _, id := range changes.skills {
		s.Bus.Publish(events.Event{Type: protocol.EventSkillUpdated, WorkspaceID: util.UUIDToString(ws), ActorType: "system", Payload: map[string]any{"skill": map[string]any{"id": util.UUIDToString(id)}}})
	}
	for _, id := range changes.agents {
		s.Bus.Publish(events.Event{Type: protocol.EventAgentStatus, WorkspaceID: util.UUIDToString(ws), ActorType: "system", Payload: map[string]any{"agent_id": util.UUIDToString(id)}})
	}
}
