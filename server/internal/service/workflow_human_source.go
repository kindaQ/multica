package service

import (
	"context"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// This is a verified reference to an existing human input, not a synthesized
// issue comment. Chat sources retain their own identity in the workflow event.
type workflowHumanSource struct {
	ID            pgtype.UUID
	ChatSessionID pgtype.UUID
	AuthorID      pgtype.UUID
	ParentID      pgtype.UUID
	CreatedAt     pgtype.Timestamptz
	Content       string
}

func loadWorkflowHumanSource(ctx context.Context, q *db.Queries, ws, issueID pgtype.UUID, p WorkflowHumanResponse) (workflowHumanSource, error) {
	if p.SourceCommentID.Valid == p.SourceChatMessageID.Valid {
		return workflowHumanSource{}, workflowConflict("provide exactly one source_comment_id or source_chat_message_id")
	}
	if p.SourceCommentID.Valid {
		c, err := q.GetCommentInWorkspace(ctx, db.GetCommentInWorkspaceParams{WorkspaceID: ws, ID: p.SourceCommentID})
		if err != nil {
			return workflowHumanSource{}, err
		}
		if c.AuthorType != "member" || c.IssueID != issueID {
			return workflowHumanSource{}, workflowConflict("source must be a member comment on this step's issue")
		}
		return workflowHumanSource{ID: c.ID, AuthorID: c.AuthorID, ParentID: c.ParentID, CreatedAt: c.CreatedAt, Content: c.Content}, nil
	}
	message, err := q.GetChatMessage(ctx, p.SourceChatMessageID)
	if err != nil {
		return workflowHumanSource{}, err
	}
	if message.Role != "user" {
		return workflowHumanSource{}, workflowConflict("chat source must be a real user message")
	}
	session, err := q.GetChatSessionInWorkspace(ctx, db.GetChatSessionInWorkspaceParams{WorkspaceID: ws, ID: message.ChatSessionID})
	if err != nil {
		return workflowHumanSource{}, err
	}
	return workflowHumanSource{ChatSessionID: session.ID, AuthorID: session.CreatorID, CreatedAt: message.CreatedAt, Content: message.Content}, nil
}
