package service

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

// DeliverNotification leases one outbox item without holding a DB transaction
// across a network call. Delivery never re-enters a phase or creates its comment.
func (s *WorkflowService) DeliverNotification(ctx context.Context, send func(context.Context, db.WorkflowNotification) error) (bool, error) {
	row, err := s.Queries.ClaimWorkflowNotification(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if send == nil && s.Bus == nil {
		err = errors.New("workflow notification has no delivery channel")
	} else if s.Bus != nil && (send == nil || row.Attempts == 0) {
		var comment db.Comment
		comment, err = s.Queries.GetCommentInWorkspace(ctx, db.GetCommentInWorkspaceParams{WorkspaceID: row.WorkspaceID, ID: row.CommentID})
		if err == nil {
			fields := commentEventFields(comment)
			fields["revision"] = comment.Revision
			payload := map[string]any{"workflow_owned": true, "comment": fields}
			if issue, err := s.Queries.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{WorkspaceID: row.WorkspaceID, ID: row.IssueID}); err == nil {
				payload["issue_title"] = issue.Title
				payload["issue_status"] = issue.Status
				payload["issue_revision"] = issue.Revision
			}
			s.Bus.Publish(events.Event{Type: protocol.EventCommentCreated, WorkspaceID: util.UUIDToString(row.WorkspaceID), ActorType: "agent", ActorID: util.UUIDToString(row.AgentID), Payload: payload})
		}
	}
	if send != nil && err == nil {
		deliveryCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		err = send(deliveryCtx, row)
		cancel()
	}
	status, message := "sent", ""
	available := time.Now()
	if err != nil {
		status = "pending"
		message = "Notification delivery failed; the workflow result and comment are preserved."
		delay := time.Duration(1<<min(row.Attempts, 8)) * 15 * time.Second
		available = available.Add(delay)
	}
	err = s.Queries.UpdateWorkflowNotification(ctx, db.UpdateWorkflowNotificationParams{WorkspaceID: row.WorkspaceID, ID: row.ID, Status: status, LastError: message, AvailableAt: pgtype.Timestamptz{Time: available, Valid: true}})
	return true, err
}
