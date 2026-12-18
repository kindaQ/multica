package service

import (
	"context"
	"encoding/json"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"slices"
)

// resumeActions keeps operation IDs and completed receipts. It never creates
// a new professional stage merely to retry a mechanical publication.
func (s *WorkflowService) resumeActions(ctx context.Context, q *db.Queries, i db.WorkflowInstance, step db.WorkflowStep, release wf.Release, actions []db.WorkflowAction) (db.AgentTaskQueue, error) {
	old, err := q.GetAgentTask(ctx, step.TaskID)
	if err != nil {
		return db.AgentTaskQueue{}, err
	}
	if !slices.Contains([]string{"completed", "failed", "cancelled"}, old.Status) {
		return db.AgentTaskQueue{}, workflowConflict("wait for the previous native run to finish before resuming actions")
	}
	for _, action := range actions {
		var spec wf.Action
		if err := json.Unmarshal(action.Spec, &spec); err != nil {
			return db.AgentTaskQueue{}, err
		}
		if action.Status == "unknown" || action.Status == "running" || (action.Status == "failed" && spec.External) {
			return db.AgentTaskQueue{}, workflowConflict("external result is unresolved; acknowledge the original verified receipt before resuming, do not repeat the stage")
		}
	}
	agent, err := s.resolveRole(ctx, q, i.WorkspaceID, i.SquadID, release.Definition.Stages[step.StageKey].Role)
	if err != nil {
		return db.AgentTaskQueue{}, err
	}
	if s.CanInvoke != nil && !s.CanInvoke(ctx, agent, i.CreatedBy) {
		return db.AgentTaskQueue{}, ErrWorkflowForbidden
	}
	issue, err := q.SetWorkflowIssueOwner(ctx, db.SetWorkflowIssueOwnerParams{WorkspaceID: i.WorkspaceID, ID: step.IssueID, AssigneeID: agent.ID})
	if err != nil {
		return db.AgentTaskQueue{}, err
	}
	next, err := (&TaskService{Queries: q}).EnqueueTaskForIssueWithHandoff(ctx, issue, "Resume pinned workflow actions only. Preserve prior receipts; do not repeat professional work.", i.CreatedBy)
	if err != nil {
		return db.AgentTaskQueue{}, err
	}
	if _, err = q.ResumeWorkflowActionStep(ctx, db.ResumeWorkflowActionStepParams{WorkspaceID: i.WorkspaceID, ID: step.ID, TaskID: next.ID, AgentID: agent.ID}); err != nil {
		return db.AgentTaskQueue{}, err
	}
	if err = q.RebindWorkflowActions(ctx, db.RebindWorkflowActionsParams{WorkspaceID: i.WorkspaceID, StepID: step.ID, TaskID: next.ID}); err != nil {
		return db.AgentTaskQueue{}, err
	}
	if _, err = q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: i.WorkspaceID, ID: i.ID, Status: "awaiting_actions", CurrentStepID: step.ID}); err != nil {
		return db.AgentTaskQueue{}, err
	}
	if err = s.event(ctx, q, i, step.ID, "actions_resumed", old.ID, step.SourceCommentID, map[string]any{"next_task_id": next.ID}); err != nil {
		return db.AgentTaskQueue{}, err
	}
	return next, nil
}
