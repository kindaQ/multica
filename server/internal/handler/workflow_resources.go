package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type WorkflowAgentLink struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	SquadID   string `json:"squad_id"`
	SquadName string `json:"squad_name"`
}

type WorkflowSkillResource struct {
	Name             string   `json:"name"`
	Path             string   `json:"path"`
	Files            []string `json:"files"`
	WorkspaceSkillID string   `json:"workspace_skill_id,omitempty"`
}

type WorkflowStageResources struct {
	Role        string                  `json:"role"`
	ContextFile string                  `json:"context_file"`
	RoleFile    string                  `json:"role_file"`
	Agents      []WorkflowAgentLink     `json:"agents"`
	Skills      []WorkflowSkillResource `json:"skills"`
}

func (h *Handler) workflowSnapshotForView(w http.ResponseWriter, r *http.Request) (db.WorkflowRelease, wf.Release, bool) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return db.WorkflowRelease{}, wf.Release{}, false
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "releaseId"), "release id")
	if !ok {
		return db.WorkflowRelease{}, wf.Release{}, false
	}
	row, err := h.Queries.GetWorkflowRelease(r.Context(), db.GetWorkflowReleaseParams{WorkspaceID: ws, ID: id})
	if err != nil {
		workflowError(w, err)
		return row, wf.Release{}, false
	}
	var release wf.Release
	if err = json.Unmarshal(row.Snapshot, &release); err != nil {
		writeError(w, http.StatusInternalServerError, "workflow release snapshot is unreadable")
		return row, release, false
	}
	return row, release, true
}

// GetWorkflowStageResources links immutable instructions to current workspace
// configuration. A role may have different agents in different squads.
func (h *Handler) GetWorkflowStageResources(w http.ResponseWriter, r *http.Request) {
	row, release, ok := h.workflowSnapshotForView(w, r)
	if !ok {
		return
	}
	stage, found := release.Definition.Stages[chi.URLParam(r, "stageKey")]
	if !found {
		writeError(w, http.StatusNotFound, "workflow stage not found")
		return
	}
	result := WorkflowStageResources{
		Role: stage.Role, ContextFile: release.Definition.ContextFile,
		RoleFile: release.Definition.RoleInstructions[stage.Role],
		Agents:   []WorkflowAgentLink{}, Skills: []WorkflowSkillResource{},
	}
	if auxiliary := release.Definition.AuxiliaryRoles[stage.Role]; auxiliary != "" {
		result.RoleFile = auxiliary
	}
	members, err := h.Queries.ListSquadMemberPreviewRows(r.Context(), row.WorkspaceID)
	if err != nil {
		workflowError(w, err)
		return
	}
	agents := map[string]db.Agent{}
	squads := map[string]db.Squad{}
	for _, member := range members {
		if member.MemberType != "agent" || member.Role != stage.Role {
			continue
		}
		agentID, squadID := util.UUIDToString(member.MemberID), util.UUIDToString(member.SquadID)
		agent, exists := agents[agentID]
		if !exists {
			agent, err = h.Queries.GetAgentInWorkspace(r.Context(), db.GetAgentInWorkspaceParams{WorkspaceID: row.WorkspaceID, ID: member.MemberID})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				workflowError(w, err)
				return
			}
			agents[agentID] = agent
		}
		if agent.ArchivedAt.Valid {
			continue
		}
		squad, exists := squads[squadID]
		if !exists {
			squad, err = h.Queries.GetSquadInWorkspace(r.Context(), db.GetSquadInWorkspaceParams{WorkspaceID: row.WorkspaceID, ID: member.SquadID})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				workflowError(w, err)
				return
			}
			squads[squadID] = squad
		}
		result.Agents = append(result.Agents, WorkflowAgentLink{ID: agentID, Name: agent.Name, SquadID: squadID, SquadName: squad.Name})
	}
	for _, entry := range stage.Skills {
		directory := path.Dir(entry)
		skill := WorkflowSkillResource{Name: path.Base(directory), Path: entry, Files: []string{}}
		for file := range release.Bundle.Files {
			if file != entry && strings.HasPrefix(file, directory+"/") {
				skill.Files = append(skill.Files, file)
			}
		}
		sort.Strings(skill.Files)
		current, err := h.Queries.GetSkillByWorkspaceAndName(r.Context(), db.GetSkillByWorkspaceAndNameParams{WorkspaceID: row.WorkspaceID, Name: skill.Name})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			workflowError(w, err)
			return
		}
		if err == nil {
			var config struct {
				Workflow struct {
					Name string `json:"name"`
					Path string `json:"path"`
				} `json:"workflow"`
			}
			if json.Unmarshal(current.Config, &config) == nil && config.Workflow.Name == row.Name && config.Workflow.Path == entry {
				skill.WorkspaceSkillID = util.UUIDToString(current.ID)
			}
		}
		result.Skills = append(result.Skills, skill)
	}
	writeJSON(w, http.StatusOK, result)
}

// GetWorkflowReleaseFile reads only from the authorized release snapshot.
// No filesystem access or lookup of current editable skill content occurs.
func (h *Handler) GetWorkflowReleaseFile(w http.ResponseWriter, r *http.Request) {
	_, release, ok := h.workflowSnapshotForView(w, r)
	if !ok {
		return
	}
	file := r.URL.Query().Get("path")
	if !wf.SafePath(file) {
		writeError(w, http.StatusBadRequest, "invalid workflow file path")
		return
	}
	content, exists := release.Bundle.Files[file]
	if !exists {
		writeError(w, http.StatusNotFound, "workflow file not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": file, "content": content})
}
