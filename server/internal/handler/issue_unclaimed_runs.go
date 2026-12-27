package handler

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/issuestatus"
	"github.com/multica-ai/multica/server/internal/issueworkflow"
	"github.com/multica-ai/multica/server/internal/service"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// reconcileUnclaimedRuns brings the runs an agent assignee holds on an issue
// but no daemon has claimed yet in line with a status or assignee change,
// before the write's own run is decided. Runs answering a comment, wakeups, and claimed or running
// work are never touched: a reassignment still does not interrupt work in
// flight (MUL-4113).
//
//   - The issue went to someone else: the previous owner's runs were queued
//     for work it no longer has, so they are cancelled (MUL-10519). A workflow
//     handoff leaves that to the handoff's own stop_previous_assignee_runs
//     choice.
//   - The issue left in_review, and no handoff sent it back to the same owner:
//     the review the run was queued for is no longer wanted (MUL-10519).
//   - A handoff into the owner's own step: the handoff's admission moves the
//     runs in the same transaction that decides whether one covers it
//     (createDirectWorkflowHandoffTask), and followHandoffStep moves any left
//     once the write's run is decided. Moving them here, before that
//     transaction, would let a daemon claim one already bound to the entered
//     step, and the handoff would queue a second run for the same step.
//   - Otherwise the owner keeps the work, and its runs move to the step the
//     issue is on now, so a run started later can act on it instead of being
//     refused as working a step the issue left (MUL-10597).
func (h *Handler) reconcileUnclaimedRuns(ctx context.Context, prev, issue db.Issue, handoff bool, actorType, actorID string) {
	if h.TaskService == nil {
		return
	}
	// A squad keeps one run per stage it was handed, never rewritten once
	// queued, so only an agent's own runs follow the issue.
	if prev.AssigneeType.String != "agent" || !prev.AssigneeID.Valid {
		return
	}
	if prev.Status != issue.Status && h.rebindDeclaredBackStatusRuns(ctx, prev, issue) {
		return
	}
	prevAgent := prev.AssigneeID
	sameOwner := issue.AssigneeType.String == "agent" && issue.AssigneeID == prevAgent
	switch {
	case !sameOwner:
		if !handoff {
			h.cancelUnclaimedRuns(ctx, issue, prevAgent, actorType, actorID, "reassigned")
		}
	case prev.Status == issue.Status, handoff:
	case leftInReview(ctx, h.Queries, prev, issue):
		h.cancelUnclaimedRuns(ctx, issue, prevAgent, actorType, actorID, "left_in_review")
	default:
		h.rebindUnclaimedRuns(ctx, prev, issue)
	}
}

// followHandoffStep moves the owner's unclaimed runs to the step a handoff
// into its own step entered, once the write's run is decided. A handoff that
// queued or reused a run already moved them in its transaction; this covers a
// handoff that admitted none (suppressed, declined or refused). Nothing is
// admitted after it, so a daemon claiming a run meanwhile cannot double the
// step, and the move only applies while the issue still sits at that step, so
// a newer write that moved it on keeps its runs.
func (h *Handler) followHandoffStep(ctx context.Context, prev, issue db.Issue) {
	if h.TaskService == nil || prev.AssigneeType.String != "agent" || !prev.AssigneeID.Valid {
		return
	}
	if issue.AssigneeType.String != "agent" || issue.AssigneeID != prev.AssigneeID || prev.Status == issue.Status {
		return
	}
	h.rebindUnclaimedRuns(ctx, prev, issue)
}

// rebindDeclaredBackStatusRuns reconciles the assignment lane runs of a status
// change that follows the workflow's declared back_status_key. That move is a
// rework hand-back to the same assignee, not a takeover: a status-only change
// keeps the assignee and enqueues no new run, so runs bound to the step left
// behind must follow the issue to the back step, or the workflow guard would
// refuse their rework completion with workflow_step_moved.
func (h *Handler) rebindDeclaredBackStatusRuns(ctx context.Context, prev, issue db.Issue) bool {
	if issue.AssigneeType.String != "agent" || !issue.AssigneeID.Valid || issue.AssigneeID != prev.AssigneeID {
		return false
	}
	def, _, err := issueworkflow.ForProject(ctx, h.Queries, prev.WorkspaceID, issue.ProjectID)
	if err != nil || def == nil {
		return false
	}
	step, ok := def.Step(prev.Status)
	if !ok || step.BackStatusKey != issue.Status {
		return false
	}
	moved, err := h.Queries.RebindRunsForDeclaredBackStatus(ctx, db.RebindRunsForDeclaredBackStatusParams{
		IssueID:      issue.ID,
		AgentID:      issue.AssigneeID,
		WorkflowStep: pgtype.Text{String: issue.Status, Valid: true},
		FromStep:     pgtype.Text{String: prev.Status, Valid: true},
	})
	if err != nil {
		slog.Warn("rebind runs for declared back status failed",
			"issue_id", uuidToString(issue.ID), "agent_id", uuidToString(issue.AssigneeID), "error", err)
		return false
	}
	if len(moved) > 0 {
		slog.Info("rebound runs to declared back status",
			"issue_id", uuidToString(issue.ID), "agent_id", uuidToString(issue.AssigneeID),
			"count", len(moved), "from_status", prev.Status, "status", issue.Status)
	}
	return true
}

func (h *Handler) rebindUnclaimedRuns(ctx context.Context, prev, issue db.Issue) {
	moved, err := h.TaskService.RebindUnclaimedAssignmentTasks(ctx, issue.ID, prev.AssigneeID, issue.Status)
	if err != nil {
		slog.Warn("rebind unclaimed runs failed",
			"issue_id", uuidToString(issue.ID), "agent_id", uuidToString(prev.AssigneeID), "error", err)
	} else if moved > 0 {
		slog.Info("moved unclaimed runs to the issue's step",
			"issue_id", uuidToString(issue.ID), "agent_id", uuidToString(prev.AssigneeID),
			"count", moved, "prev_status", prev.Status, "status", issue.Status)
	}
}

// afterUnclaimedRunsReconciledHook is nil in production; tests set it to
// inject a daemon claim between reconcileUnclaimedRuns and the write's own run
// decision.
var afterUnclaimedRunsReconciledHook func(ctx context.Context)

func (h *Handler) cancelUnclaimedRuns(ctx context.Context, issue db.Issue, agentID pgtype.UUID, actorType, actorID, reason string) {
	actor := service.TaskCancellationActor{Type: actorType}
	if id, err := parseUUIDString(actorID); err == nil {
		actor.ID = id
		actor.Name = h.actorDisplayName(ctx, issue.WorkspaceID, actorType, id)
	}
	cancelled, err := h.TaskService.CancelUnclaimedAssignmentTasks(ctx, issue.ID, agentID, actor)
	if err != nil {
		slog.Warn("cancel unclaimed runs failed",
			"issue_id", uuidToString(issue.ID), "agent_id", uuidToString(agentID), "error", err)
		return
	}
	if len(cancelled) > 0 {
		slog.Info("cancelled unclaimed runs",
			"issue_id", uuidToString(issue.ID), "agent_id", uuidToString(agentID),
			"count", len(cancelled), "reason", reason)
	}
}

// leftInReview reports whether a write moved the issue out of in_review,
// resolving custom statuses to the built-in behavior they inherit.
func leftInReview(ctx context.Context, q issuestatus.Querier, prev, issue db.Issue) bool {
	return issuestatus.Effective(ctx, q, prev.WorkspaceID, prev.Status) == "in_review" &&
		issuestatus.Effective(ctx, q, issue.WorkspaceID, issue.Status) != "in_review"
}
