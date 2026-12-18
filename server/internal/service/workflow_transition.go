package service

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
)

// blockTransition preserves the accepted evidence and approval. Resuming this
// state retries dispatch, not the professional work that already passed review.
func (s *WorkflowService) blockTransition(ctx context.Context, q *db.Queries, i db.WorkflowInstance, step db.WorkflowStep, next string, cause error) error {
	if _, err := q.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{WorkspaceID: i.WorkspaceID, ID: step.IssueID, Status: "blocked"}); err != nil {
		return err
	}
	content := fmt.Sprintf("阶段结果和已有审核已保留，但无法交接到 %s：%v。请修复小队角色或调用条件后回复恢复，无需重做上一阶段。", next, cause)
	comment, err := q.CreateComment(ctx, db.CreateCommentParams{ID: dbid.NewV7(), WorkspaceID: i.WorkspaceID, IssueID: step.IssueID, AuthorType: "agent", AuthorID: step.AgentID, SourceTaskID: step.TaskID, ParentID: step.SourceCommentID, Content: content, Type: "comment"})
	if err != nil {
		return err
	}
	if _, err = q.CreateWorkflowNotification(ctx, db.CreateWorkflowNotificationParams{ID: dbid.NewV7(), WorkspaceID: i.WorkspaceID, InstanceID: i.ID, StepID: step.ID, IssueID: step.IssueID, AgentID: step.AgentID, TaskID: step.TaskID, CommentID: comment.ID, Content: content}); err != nil {
		return err
	}
	if _, err = q.UpdateWorkflowStepStatus(ctx, db.UpdateWorkflowStepStatusParams{WorkspaceID: i.WorkspaceID, ID: step.ID, Status: "dispatch_blocked", ApprovalCommentID: step.ApprovalCommentID}); err != nil {
		return err
	}
	if _, err = q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: i.WorkspaceID, ID: i.ID, Status: "blocked", CurrentStepID: step.ID}); err != nil {
		return err
	}
	return s.event(ctx, q, i, step.ID, "dispatch_blocked", step.TaskID, comment.ID, map[string]any{"next": next, "reason": cause.Error()})
}

func (s *WorkflowService) stopCurrentTask(ctx context.Context, ws, stepID, userID pgtype.UUID) error {
	if !stepID.Valid || s.Tasks == nil {
		return nil
	}
	step, err := s.Queries.GetWorkflowStep(ctx, db.GetWorkflowStepParams{WorkspaceID: ws, ID: stepID})
	if err != nil {
		return err
	}
	_, err = s.Tasks.CancelTaskByUser(ctx, step.TaskID, TaskCancellationActor{Type: "member", ID: userID})
	return err
}

// MarkEntryStarted announces only the first claimed entry step. Later stage
// starts and submit-only recoveries do not add user-facing notifications.
func (s *WorkflowService) MarkEntryStarted(ctx context.Context, c WorkflowContext, taskID pgtype.UUID) error {
	if c.Step.TaskID != taskID || c.Step.RecoveryCount > 0 || c.Step.Status != "running" {
		return nil
	}
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	i, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: c.Instance.WorkspaceID, ID: c.Instance.ID})
	if err != nil {
		return err
	}
	if i.CurrentStepID != c.Step.ID || i.Status != "running" {
		return nil
	}
	row, err := q.GetWorkflowRelease(ctx, db.GetWorkflowReleaseParams{WorkspaceID: i.WorkspaceID, ID: i.ReleaseID})
	if err != nil {
		return err
	}
	release, err := workflowRelease(row)
	if err != nil {
		return err
	}
	stage := release.Definition.Stages[c.Step.StageKey]
	if !stage.NotifyStart && (release.Definition.Entry != c.Step.StageKey || (stage.Notify != nil && !*stage.Notify)) {
		return nil
	}
	exists, err := q.HasWorkflowEntryStarted(ctx, db.HasWorkflowEntryStartedParams{WorkspaceID: i.WorkspaceID, InstanceID: i.ID})
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	content := wf.StageStartNotice()
	post, postErr := wf.StageStartPost()
	if postErr != nil {
		return postErr
	}
	comment, err := q.CreateComment(ctx, db.CreateCommentParams{ID: dbid.NewV7(), WorkspaceID: i.WorkspaceID, IssueID: c.Step.IssueID, AuthorType: "agent", AuthorID: c.Step.AgentID, SourceTaskID: taskID, Content: content, Type: "comment"})
	if err != nil {
		return err
	}
	if _, err = q.CreateWorkflowNotification(ctx, db.CreateWorkflowNotificationParams{ID: dbid.NewV7(), WorkspaceID: i.WorkspaceID, InstanceID: i.ID, StepID: c.Step.ID, IssueID: c.Step.IssueID, AgentID: c.Step.AgentID, TaskID: taskID, CommentID: comment.ID, Content: content, Post: post}); err != nil {
		return err
	}
	if err = s.event(ctx, q, i, c.Step.ID, "entry_started", taskID, comment.ID, map[string]any{}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
