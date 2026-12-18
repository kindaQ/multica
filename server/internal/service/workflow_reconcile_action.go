package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type WorkflowActionResolution struct {
	StepID          pgtype.UUID       `json:"step_id"`
	ActionID        pgtype.UUID       `json:"action_id"`
	ExpectedVersion string            `json:"expected_version"`
	Decision        string            `json:"decision"`
	Evidence        string            `json:"evidence"`
	Receipt         *wf.ActionReceipt `json:"receipt,omitempty"`
}

// ResolveAction records an explicit operator reconciliation. A timeout alone
// never proves that publication failed. Agents cannot call this human endpoint.
func (s *WorkflowService) ResolveAction(ctx context.Context, ws, instanceID, userID pgtype.UUID, p WorkflowActionResolution) (WorkflowView, error) {
	if !userID.Valid || !slices.Contains([]string{"completed", "not_performed"}, p.Decision) || strings.TrimSpace(p.Evidence) == "" || len(p.Evidence) > 4000 {
		return WorkflowView{}, errors.New("decision and concrete reconciliation evidence are required")
	}
	if p.Decision == "completed" && (p.Receipt == nil || p.Receipt.Status != "completed") {
		return WorkflowView{}, errors.New("completed reconciliation needs the recovered success receipt")
	}
	if p.Decision == "not_performed" && p.Receipt != nil {
		return WorkflowView{}, errors.New("not_performed must not carry a success receipt")
	}
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return WorkflowView{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	i, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: ws, ID: instanceID})
	if err != nil {
		return WorkflowView{}, err
	}
	events, err := q.ListWorkflowEvents(ctx, db.ListWorkflowEventsParams{WorkspaceID: ws, InstanceID: instanceID})
	if err != nil {
		return WorkflowView{}, err
	}
	for _, event := range events {
		if event.EventType == "operator_action_resolution" {
			var prior struct {
				UserID     pgtype.UUID              `json:"user_id"`
				Resolution WorkflowActionResolution `json:"resolution"`
			}
			if json.Unmarshal(event.Payload, &prior) == nil && prior.UserID == userID && wf.EqualJSON(workflowJSON(prior.Resolution), workflowJSON(p)) {
				return workflowView(ctx, q, ws, instanceID)
			}
		}
	}
	step, err := q.GetWorkflowStep(ctx, db.GetWorkflowStepParams{WorkspaceID: ws, ID: p.StepID})
	if err != nil {
		return WorkflowView{}, err
	}
	if step.InstanceID != instanceID || i.CurrentStepID != step.ID || i.Status != "blocked" || step.ResultVersion != p.ExpectedVersion {
		return WorkflowView{}, workflowConflict("reconciliation must reference the current blocked stage version")
	}
	task, err := q.GetAgentTask(ctx, step.TaskID)
	if err != nil {
		return WorkflowView{}, err
	}
	if !slices.Contains([]string{"completed", "failed", "cancelled"}, task.Status) {
		return WorkflowView{}, workflowConflict("wait for the original native task to terminate")
	}
	actions, err := q.ListWorkflowActions(ctx, db.ListWorkflowActionsParams{WorkspaceID: ws, StepID: step.ID})
	if err != nil {
		return WorkflowView{}, err
	}
	var action db.WorkflowAction
	for _, candidate := range actions {
		if candidate.ID == p.ActionID {
			action = candidate
			break
		}
	}
	if !action.ID.Valid || !slices.Contains([]string{"unknown", "running", "failed"}, action.Status) {
		return WorkflowView{}, workflowConflict("action has no unresolved execution to reconcile")
	}
	if p.Decision == "completed" {
		if action.Status == "failed" {
			if _, err = q.UpdateWorkflowAction(ctx, db.UpdateWorkflowActionParams{WorkspaceID: ws, ID: action.ID, Status: "unknown", Receipt: action.Receipt}); err != nil {
				return WorkflowView{}, err
			}
		}
		nested := *s
		nested.Queries = q
		nested.TxStarter = tx
		nested.Tasks = nil
		nested.Bus = nil
		if _, err = nested.Act(ctx, ws, step.TaskID, action.ID, p.Receipt); err != nil {
			return WorkflowView{}, err
		}
	} else {
		// Still blocked: the usual human resume schedules the pending work. Keep
		// completed sibling actions and change the receipt generation on resume.
		receipt := wf.ActionReceipt{Status: "missing_capability", Summary: "Operator confirmed the operation was not performed; explicit resume may retry."}
		if _, err = q.UpdateWorkflowAction(ctx, db.UpdateWorkflowActionParams{WorkspaceID: ws, ID: action.ID, Status: "missing_capability", Receipt: workflowJSON(receipt)}); err != nil {
			return WorkflowView{}, err
		}
	}
	if err = s.event(ctx, q, i, step.ID, "operator_action_resolution", step.TaskID, pgtype.UUID{}, map[string]any{"user_id": userID, "resolution": p}); err != nil {
		return WorkflowView{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return WorkflowView{}, err
	}
	view, err := s.View(ctx, ws, instanceID)
	if err != nil {
		return WorkflowView{}, err
	}
	var next db.AgentTaskQueue
	if view.Instance.CurrentStepID != step.ID {
		for _, candidate := range view.Steps {
			if candidate.ID == view.Instance.CurrentStepID {
				next, _ = s.Queries.GetAgentTask(ctx, candidate.TaskID)
				break
			}
		}
	}
	s.afterCommit(ctx, ws, step.IssueID, next)
	return view, nil
}
