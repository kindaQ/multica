package service

import (
	"context"
	"github.com/jackc/pgx/v5/pgtype"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// replaceStage invalidates dependent results without deleting their evidence.
// Call only after the previous native run has released its execution directory.
func (s *WorkflowService) replaceStage(ctx context.Context, q *db.Queries, i db.WorkflowInstance, step db.WorkflowStep, release wf.Release, target string, commentID pgtype.UUID) (db.AgentTaskQueue, error) {
	active, err := q.GetAgentTask(ctx, step.TaskID)
	if err != nil {
		return db.AgentTaskQueue{}, err
	}
	if active.Status == "running" || active.Status == "dispatched" {
		return db.AgentTaskQueue{}, workflowConflict("wait for the current native run to finish before replacing its stage")
	}
	if _, cause := s.stageAgent(ctx, q, i, release, target); cause != nil {
		if err := s.blockTransition(ctx, q, i, step, target, cause); err != nil {
			return db.AgentTaskQueue{}, err
		}
		if _, err := q.UpdateWorkflowStepStatus(ctx, db.UpdateWorkflowStepStatusParams{WorkspaceID: i.WorkspaceID, ID: step.ID, Status: "revision_blocked", ApprovalCommentID: step.ApprovalCommentID}); err != nil {
			return db.AgentTaskQueue{}, err
		}
		return db.AgentTaskQueue{}, s.event(ctx, q, i, step.ID, "revision_blocked", step.TaskID, commentID, map[string]any{"target_stage": target})
	}
	history, err := q.ListWorkflowSteps(ctx, db.ListWorkflowStepsParams{WorkspaceID: i.WorkspaceID, InstanceID: i.ID})
	if err != nil {
		return db.AgentTaskQueue{}, err
	}
	start := -1
	for n, prior := range history {
		if prior.StageKey == target {
			start = n
		}
	}
	if start < 0 {
		return db.AgentTaskQueue{}, workflowConflict("revision target was never entered")
	}
	for _, prior := range history[start:] {
		if _, err := q.UpdateWorkflowStepStatus(ctx, db.UpdateWorkflowStepStatusParams{WorkspaceID: i.WorkspaceID, ID: prior.ID, Status: "superseded", ApprovalCommentID: prior.ApprovalCommentID}); err != nil {
			return db.AgentTaskQueue{}, err
		}
	}
	_, next, err := s.enterStage(ctx, q, i, release, target)
	return next, err
}
