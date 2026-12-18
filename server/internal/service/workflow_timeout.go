package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// applyStepDeadline records when the step's current status must be considered
// stalled. A zero duration means the stage did not opt in, so no deadline is
// written and the step keeps its historical, watchdog-free behaviour.
func (s *WorkflowService) applyStepDeadline(ctx context.Context, q *db.Queries, step db.WorkflowStep, stage wf.Stage, status string) (db.WorkflowStep, error) {
	timeout, lease, approval, action, _ := stage.Reliability()
	var duration time.Duration
	switch status {
	case "running":
		duration = timeout
	case "awaiting_approval":
		duration = approval
	case "awaiting_actions":
		duration = action
	}
	if duration <= 0 {
		return step, nil
	}
	var leaseUntil pgtype.Timestamptz
	if lease > 0 && lease < duration {
		leaseUntil = pgtype.Timestamptz{Time: time.Now().Add(lease), Valid: true}
	}
	return q.SetWorkflowStepDeadline(ctx, db.SetWorkflowStepDeadlineParams{
		WorkspaceID: step.WorkspaceID,
		ID:          step.ID,
		DeadlineAt:  pgtype.Timestamptz{Time: time.Now().Add(duration), Valid: true},
		LeaseOwner:  "",
		LeaseUntil:  leaseUntil,
	})
}

// ReconcileStalledSteps is the reliability watchdog. It runs inside Multica's
// existing runtime sweeper, so a crashed or silent agent cannot leave a step
// running forever. When a deadline passes it preserves the accepted evidence
// and blocks the step for an explicit human resume; it never fabricates a
// result on the agent's behalf.
func (s *WorkflowService) ReconcileStalledSteps(ctx context.Context) error {
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	q := s.Queries
	steps, err := q.ListStalledWorkflowSteps(ctx, now)
	if err != nil {
		return err
	}
	for _, step := range steps {
		if err := s.expireStep(ctx, step); err != nil && !errors.Is(err, ErrWorkflowConflict) {
			slog.Warn("workflow step deadline reconciliation failed", "step_id", util.UUIDToString(step.ID), "error", err)
		}
	}
	actions, err := q.ListStalledWorkflowActions(ctx, now)
	if err != nil {
		return err
	}
	for _, action := range actions {
		if err := s.expireAction(ctx, action); err != nil && !errors.Is(err, ErrWorkflowConflict) {
			slog.Warn("workflow action deadline reconciliation failed", "action_id", util.UUIDToString(action.ID), "error", err)
		}
	}
	return nil
}

func (s *WorkflowService) expireStep(ctx context.Context, step db.WorkflowStep) error {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)

	current, err := q.GetWorkflowStep(ctx, db.GetWorkflowStepParams{WorkspaceID: step.WorkspaceID, ID: step.ID})
	if err != nil {
		return err
	}
	if current.DeadlineAt.Time.IsZero() || !current.DeadlineAt.Time.Before(time.Now()) {
		return nil
	}
	if !slicesContains(current.Status, "running", "awaiting_actions", "awaiting_approval") {
		return nil
	}
	i, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: step.WorkspaceID, ID: current.InstanceID})
	if err != nil {
		return err
	}
	if i.CurrentStepID != current.ID || i.Status == "cancelled" || i.Status == "completed" {
		return nil
	}

	// A deadline alone never proves the work failed. Preserve any submitted
	// evidence and require an explicit human resume, matching the same rule
	// used for external action receipts.
	if err = q.ClearWorkflowStepDeadline(ctx, db.ClearWorkflowStepDeadlineParams{WorkspaceID: step.WorkspaceID, ID: current.ID}); err != nil {
		return err
	}
	if err = s.blockTransition(ctx, q, i, current, current.StageKey, fmt.Errorf("阶段超时：%s", current.Status)); err != nil {
		return err
	}
	if err = s.event(ctx, q, i, current.ID, "step_deadline_exceeded", current.TaskID, pgtype.UUID{}, map[string]any{
		"stage": current.StageKey,
		"from":  current.Status,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *WorkflowService) expireAction(ctx context.Context, action db.WorkflowAction) error {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)

	current, err := q.GetWorkflowActionById(ctx, db.GetWorkflowActionByIdParams{WorkspaceID: action.WorkspaceID, ID: action.ID})
	if err != nil {
		return err
	}
	if current.DeadlineAt.Time.IsZero() || !current.DeadlineAt.Time.Before(time.Now()) {
		return nil
	}
	if current.Status != "running" {
		return nil
	}
	i, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: action.WorkspaceID, ID: action.InstanceID})
	if err != nil {
		return err
	}
	if i.Status == "cancelled" || i.Status == "completed" {
		return nil
	}

	// Timeout cannot prove a external action failed, so it becomes unknown for
	// operator reconciliation rather than a fabricated failure receipt.
	if _, err = q.ExpireWorkflowAction(ctx, db.ExpireWorkflowActionParams{WorkspaceID: action.WorkspaceID, ID: current.ID}); err != nil {
		return err
	}
	if err = q.ClearWorkflowStepDeadline(ctx, db.ClearWorkflowStepDeadlineParams{WorkspaceID: action.WorkspaceID, ID: current.StepID}); err != nil {
		return err
	}
	if _, err = q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: action.WorkspaceID, ID: i.ID, Status: "blocked", CurrentStepID: i.CurrentStepID}); err != nil {
		return err
	}
	if err = s.event(ctx, q, i, current.StepID, "action_deadline_exceeded", current.TaskID, pgtype.UUID{}, map[string]any{
		"action": current.ActionName,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func slicesContains(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}
