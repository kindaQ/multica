package service

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// handoffBranch reads the delivery branch from a handoff object. An empty or
// malformed handoff simply has no branch.
func handoffBranch(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return ""
	}
	var branch string
	if err := json.Unmarshal(obj["branch"], &branch); err != nil {
		return ""
	}
	return strings.TrimSpace(branch)
}

// withHandoffBranch pins a branch into a handoff object, preserving its other
// fields. The branch is decided once at intake and must survive every later
// stage handoff unchanged.
func withHandoffBranch(raw json.RawMessage, branch string) json.RawMessage {
	obj := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
			obj = map[string]json.RawMessage{}
		}
	}
	value, err := json.Marshal(branch)
	if err != nil {
		return raw
	}
	obj["branch"] = value
	out, err := json.Marshal(obj)
	if err != nil {
		return raw
	}
	return out
}

type WorkflowContext struct {
	Preparation    *wf.Preparation      `json:"preparation,omitempty"`
	Instance       db.WorkflowInstance  `json:"instance"`
	Step           db.WorkflowStep      `json:"step"`
	Contract       wf.Stage             `json:"contract"`
	ReleaseName    string               `json:"release_name"`
	ReleaseVersion string               `json:"release_version"`
	ReleaseHash    string               `json:"release_hash"`
	Files          map[string]string    `json:"files,omitempty"`
	Inputs         []wf.StageInput      `json:"inputs"`
	HumanInputs    []WorkflowHumanInput `json:"human_inputs"`
	Instructions   string               `json:"instructions,omitempty"`
	Handoff        json.RawMessage      `json:"handoff,omitempty"`
}

// Human input is a source index, not an agent-authored paraphrase of approval.
type WorkflowHumanInput struct {
	SourceChatMessageID string `json:"source_chat_message_id,omitempty"`
	SourceCommentID     string `json:"source_comment_id"`
	IssueID             string `json:"issue_id"`
	StepID              string `json:"step_id"`
	Intent              string `json:"intent"`
	Content             string `json:"content"`
}

// ContextForTask resolves dispatched tasks and ordinary human-reply tasks.
// Ambiguous root-issue contexts fail closed instead of guessing an approval.
func (s *WorkflowService) ContextForTask(ctx context.Context, workspaceID, taskID pgtype.UUID, includeFiles bool) (WorkflowContext, error) {
	task, err := s.Queries.GetAgentTaskInWorkspace(ctx, db.GetAgentTaskInWorkspaceParams{WorkspaceID: workspaceID, ID: taskID})
	if err != nil {
		return WorkflowContext{}, err
	}
	if includeFiles && task.RetryOfTaskID.Valid {
		if err := s.AdoptRetry(ctx, workspaceID, taskID); err != nil {
			return WorkflowContext{}, err
		}
	}
	step, err := s.Queries.GetWorkflowStepByTask(ctx, db.GetWorkflowStepByTaskParams{WorkspaceID: workspaceID, TaskID: task.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		matches, listErr := s.Queries.ListWorkflowCurrentStepsForTask(ctx, db.ListWorkflowCurrentStepsForTaskParams{WorkspaceID: workspaceID, ID: task.ID})
		if listErr != nil {
			return WorkflowContext{}, listErr
		}
		if len(matches) == 0 {
			return WorkflowContext{}, pgx.ErrNoRows
		}
		if len(matches) > 1 {
			return WorkflowContext{}, workflowConflict("multiple workflow contexts; reply to the specific stage comment")
		}
		step = matches[0]
		err = nil
	}
	if err != nil {
		return WorkflowContext{}, err
	}
	instance, err := s.Queries.GetWorkflowInstance(ctx, db.GetWorkflowInstanceParams{WorkspaceID: workspaceID, ID: step.InstanceID})
	if err != nil {
		return WorkflowContext{}, err
	}
	row, err := s.Queries.GetWorkflowRelease(ctx, db.GetWorkflowReleaseParams{WorkspaceID: workspaceID, ID: instance.ReleaseID})
	if err != nil {
		return WorkflowContext{}, err
	}
	release, err := workflowRelease(row)
	if err != nil {
		return WorkflowContext{}, err
	}
	result := WorkflowContext{Instance: instance, Step: step, Contract: release.Definition.Stages[step.StageKey], ReleaseName: release.Definition.Name, ReleaseVersion: release.Definition.Version, ReleaseHash: release.Hash}
	result.Instructions = WorkflowRoleInstructions(release, result.Contract.Role)
	history, err := s.Queries.ListWorkflowSteps(ctx, db.ListWorkflowStepsParams{WorkspaceID: workspaceID, InstanceID: instance.ID})
	if err != nil {
		return WorkflowContext{}, err
	}
	latest := map[string]wf.StageInput{}
	// The delivery branch is named once at intake and never re-named. Keep the
	// earliest handoff branch (history is ordered by created_at, id) so a later
	// stage cannot replace it or drop it by omitting branch in its own handoff.
	var pinnedBranch string
	for _, prior := range history {
		if prior.CreatedAt.Time.After(step.CreatedAt.Time) {
			continue
		}
		if prior.ID == step.ID || len(prior.Result) == 0 {
			continue
		}
		var r wf.Result
		if err := json.Unmarshal(prior.Result, &r); err != nil {
			return WorkflowContext{}, err
		}
		if len(r.Handoff) > 0 {
			if pinnedBranch == "" {
				pinnedBranch = handoffBranch(r.Handoff)
			}
			result.Handoff = r.Handoff
		}
		latest[prior.StageKey] = wf.StageInput{Handoff: r.Handoff, Authoritative: prior.Status == "completed", StageKey: prior.StageKey, Status: prior.Status, Version: prior.ResultVersion, SourceCommentID: util.UUIDToString(prior.SourceCommentID), Summary: truncateForSummary(r.Summary, 2000), Artifacts: r.Artifacts}
	}
	events, err := s.Queries.ListWorkflowEvents(ctx, db.ListWorkflowEventsParams{WorkspaceID: workspaceID, InstanceID: instance.ID})
	if err != nil {
		return WorkflowContext{}, err
	}
	result.HumanInputs = []WorkflowHumanInput{}
	for _, event := range events {
		if event.EventType != "human_response" {
			continue
		}
		var response WorkflowHumanResponse
		if err := json.Unmarshal(event.Payload, &response); err != nil {
			return WorkflowContext{}, err
		}
		if response.SourceChatMessageID.Valid {
			message, err := s.Queries.GetChatMessage(ctx, response.SourceChatMessageID)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return WorkflowContext{}, err
			}
			result.HumanInputs = append(result.HumanInputs, WorkflowHumanInput{SourceChatMessageID: util.UUIDToString(message.ID), StepID: util.UUIDToString(event.StepID), Intent: response.Intent, Content: truncateForSummary(message.Content, 2000)})
			if len(result.HumanInputs) == 20 {
				break
			}
			continue
		}
		comment, err := s.Queries.GetCommentInWorkspace(ctx, db.GetCommentInWorkspaceParams{WorkspaceID: workspaceID, ID: event.SourceCommentID})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return WorkflowContext{}, err
		}
		if comment.IssueID != step.IssueID {
			continue
		}
		result.HumanInputs = append(result.HumanInputs, WorkflowHumanInput{SourceCommentID: util.UUIDToString(comment.ID), IssueID: util.UUIDToString(comment.IssueID), StepID: util.UUIDToString(event.StepID), Intent: response.Intent, Content: truncateForSummary(comment.Content, 2000)})
		if len(result.HumanInputs) == 20 {
			break
		}
	}
	result.Inputs = []wf.StageInput{}
	for _, prior := range history {
		if input, ok := latest[prior.StageKey]; ok {
			result.Inputs = append(result.Inputs, input)
			delete(latest, prior.StageKey)
		}
	}
	if len(step.Result) > 0 {
		var own wf.Result
		if err := json.Unmarshal(step.Result, &own); err != nil {
			return WorkflowContext{}, err
		}
		if len(own.Handoff) > 0 {
			result.Handoff = own.Handoff
		}
	}
	// Restore the intake branch into whatever handoff survived above.
	if pinnedBranch != "" {
		result.Handoff = withHandoffBranch(result.Handoff, pinnedBranch)
	}
	if includeFiles {
		result.Files = release.Bundle.Files
		if release.Definition.Prepare != "" && len(result.Handoff) > 0 {
			result.Preparation = &wf.Preparation{StepID: util.UUIDToString(step.ID), Script: release.Definition.Prepare, Content: release.Bundle.Files[release.Definition.Prepare], Handoff: result.Handoff}
		}
	}
	return result, nil
}

// WorkflowSkills uses the existing inline skill transport and pins supporting files.
func WorkflowSkills(context WorkflowContext) []AgentSkillData {
	var skills []AgentSkillData
	keys := make([]string, 0, len(context.Files))
	for key := range context.Files {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, entry := range context.Contract.Skills {
		directory := path.Dir(entry)
		name := path.Base(directory)
		skill := AgentSkillData{ID: "workflow:" + context.ReleaseHash + ":" + name, Source: "workflow", Name: name, Content: context.Files[entry]}
		for _, key := range keys {
			if key != entry && strings.HasPrefix(key, directory+"/") {
				skill.Files = append(skill.Files, AgentSkillFileData{Path: strings.TrimPrefix(key, directory+"/"), Content: context.Files[key]})
			}
		}
		skills = append(skills, skill)
	}
	return skills
}
