package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

// ParseIssueSteer recognizes only the leading command, never quoted context.
func ParseIssueSteer(content string) (string, bool) {
	text := strings.TrimSpace(content)
	end := strings.IndexFunc(text, unicode.IsSpace)
	if end < 0 {
		end = len(text)
	}
	if !strings.EqualFold(text[:end], "/steer") {
		return "", false
	}
	return strings.TrimSpace(text[end:]), true
}

func IssueSteerCapability(metadata []byte) bool {
	var value struct {
		Capabilities []string `json:"capabilities"`
	}
	if json.Unmarshal(metadata, &value) != nil {
		return false
	}
	for _, c := range value.Capabilities {
		if c == protocol.DaemonCapabilityIssueSteerV1 {
			return true
		}
	}
	return false
}

// PrepareIssueSteer is called inside the source-comment transaction when available.
// It never creates, cancels or queues an execution. Unsupported is a business result.
func (s *TaskService) PrepareIssueSteer(ctx context.Context, q *db.Queries, issue db.Issue, agentID, commentID, deliveryID pgtype.UUID, text, discussion string) (db.TaskLiveInput, string, error) {
	var empty db.TaskLiveInput
	if strings.TrimSpace(text) == "" {
		return empty, "请在 /steer 后填写要插入的指令。", nil
	}
	attachments, err := q.ListAttachmentsByComment(ctx, db.ListAttachmentsByCommentParams{CommentID: commentID, WorkspaceID: issue.WorkspaceID})
	if err != nil {
		return empty, "", err
	}
	if len(attachments) != 0 {
		return empty, "未插入：当前 /steer 仅支持纯文本，请去掉附件后重新发送。", nil
	}
	for _, word := range strings.Fields(text) {
		if strings.EqualFold(word, "/fresh") || strings.EqualFold(word, "/force") || strings.EqualFold(word, "/interrupt") {
			return empty, "/steer 不能与新会话或强制中断命令混用。", nil
		}
	}
	tasks, err := q.GetRunningIssueTasksForLiveInput(ctx, db.GetRunningIssueTasksForLiveInputParams{IssueID: issue.ID, AgentID: agentID, WorkspaceID: issue.WorkspaceID})
	if err != nil {
		return empty, "", err
	}
	if len(tasks) != 1 {
		return empty, "未插入：没有唯一的当前运行任务。原任务和普通消息队列未改变。", nil
	}
	task := tasks[0]
	runtime, err := q.GetAgentRuntime(ctx, task.RuntimeID)
	if err != nil {
		return empty, "", err
	}
	if runtime.Provider != "codex" || !IssueSteerCapability(runtime.Metadata) {
		return empty, "未插入：当前 Runtime 或 Daemon 不支持运行中插入。请使用支持此功能的 Codex Daemon；原任务不受影响。", nil
	}
	if _, ok := s.Wakeup.(TaskSteerNotifier); !ok {
		return empty, "未插入：运行中消息通道不可用。", nil
	}
	receipt, err := q.CreateComment(ctx, db.CreateCommentParams{
		IssueID: issue.ID, WorkspaceID: issue.WorkspaceID, AuthorType: "system", AuthorID: agentID,
		ParentID: commentID, Type: "comment", Content: IssueSteerReceipt("pending"),
	})
	if err != nil {
		return empty, "", err
	}
	input, err := q.CreateTaskLiveInput(ctx, db.CreateTaskLiveInputParams{
		ID: dbid.NewV7(), WorkspaceID: issue.WorkspaceID, IssueID: issue.ID, AgentID: agentID,
		TaskID: task.ID, RuntimeID: task.RuntimeID, CommentID: commentID, ReceiptCommentID: receipt.ID,
		DeliveryID: deliveryID, Content: text + protocol.FeishuDiscussionBlock(discussion),
	})
	return input, IssueSteerReceipt("pending"), err
}

func IssueSteerReceipt(status string) string {
	switch status {
	case "delivered":
		return "已送达当前运行任务。Codex 将在当前会话中处理这条指令。"
	case "unavailable":
		return "未插入：当前任务已结束或运行会话不可用。未创建新任务。"
	case "unknown":
		return "插入结果待确认。为避免重复执行，未自动重发或创建新任务。"
	default:
		return "运行中指令等待接收确认；尚未确认送达。若状态未更新，请勿视为已执行。"
	}
}

func (s *TaskService) PublishIssueSteer(ctx context.Context, input db.TaskLiveInput) {
	if !input.ID.Valid {
		return
	}
	s.publishIssueSteerReceipt(ctx, input, protocol.EventCommentCreated)
	if notifier, ok := s.Wakeup.(TaskSteerNotifier); ok {
		notifier.NotifyTaskSteerAvailable(protocol.TaskSteerAvailablePayload{
			InputID: util.UUIDToString(input.ID), RuntimeID: util.UUIDToString(input.RuntimeID), ActiveTaskID: util.UUIDToString(input.TaskID),
		})
	}
}

// Claim is intentionally non-replayable: a lost HTTP response must not cause
// another daemon/process to inject the same message a second time.
func (s *TaskService) ClaimIssueSteer(ctx context.Context, taskID, inputID pgtype.UUID) (protocol.IssueSteerClaimResponse, error) {
	input, err := s.Queries.ClaimTaskLiveInput(ctx, db.ClaimTaskLiveInputParams{ID: inputID, TaskID: taskID})
	if errors.Is(err, pgx.ErrNoRows) {
		return protocol.IssueSteerClaimResponse{}, nil
	}
	if err != nil {
		return protocol.IssueSteerClaimResponse{}, err
	}
	return protocol.IssueSteerClaimResponse{Claimed: true, Content: fmt.Sprintf("User input received during this task:\n%s\n\nSource issue: %s\nSource comment: %s\nFor a reply to this input, use this source comment as --parent. Keep other replies on their original threads. Continue in the current session; do not post a separate receipt comment.", input.Content, util.UUIDToString(input.IssueID), util.UUIDToString(input.CommentID))}, nil
}

func (s *TaskService) FinishIssueSteer(ctx context.Context, taskID, inputID pgtype.UUID, status string) error {
	if status != "delivered" && status != "unknown" && status != "unavailable" {
		return errors.New("invalid live input status")
	}
	var input db.TaskLiveInput
	err := s.runInTx(ctx, func(q *db.Queries) error {
		current, err := q.GetTaskLiveInput(ctx, db.GetTaskLiveInputParams{ID: inputID, TaskID: taskID})
		if err != nil {
			return err
		}
		if _, err := q.LockIssueForDelete(ctx, db.LockIssueForDeleteParams{ID: current.IssueID, WorkspaceID: current.WorkspaceID}); err != nil {
			return err
		}
		input, err = q.FinishTaskLiveInput(ctx, db.FinishTaskLiveInputParams{ID: inputID, TaskID: taskID, Status: status})
		if err != nil {
			return err
		}
		_, err = q.UpdateComment(ctx, db.UpdateCommentParams{ID: input.ReceiptCommentID, Content: IssueSteerReceipt(status)})
		return err
	})
	if err == nil {
		s.publishIssueSteerReceipt(ctx, input, protocol.EventCommentUpdated)
	}
	return err
}

func (s *TaskService) publishIssueSteerReceipt(ctx context.Context, input db.TaskLiveInput, kind string) {
	if s.Bus == nil {
		return
	}
	comment, err := s.Queries.GetComment(ctx, input.ReceiptCommentID)
	if err != nil {
		return
	}
	body := commentEventFields(comment)
	body["revision"] = comment.Revision
	s.Bus.Publish(events.Event{Type: kind, WorkspaceID: util.UUIDToString(input.WorkspaceID), ActorType: "system", Payload: map[string]any{
		"comment": body, "issue_id": util.UUIDToString(input.IssueID),
	}})
	// Separate event avoids treating receipt text as an agent answer.
	if kind == protocol.EventCommentUpdated && input.DeliveryID.Valid {
		s.Bus.Publish(events.Event{Type: "task:live_input_receipt", WorkspaceID: util.UUIDToString(input.WorkspaceID), TaskID: util.UUIDToString(input.TaskID), Payload: input})
	}
}

// Reconcile receipts after dropped WS hints or daemon crashes; never redeliver
// an input whose RPC acceptance might already have happened.
func (s *TaskService) RunIssueSteerReceipts(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		if err := s.ExpireIssueSteerReceipts(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("expire live input receipts", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *TaskService) ExpireIssueSteerReceipts(ctx context.Context) error {
	ids, err := s.Queries.ListExpiredTaskLiveInputs(ctx)
	if err != nil {
		return err
	}
	for _, expired := range ids {
		var input db.TaskLiveInput
		err := s.runInTx(ctx, func(q *db.Queries) error {
			if _, err := q.LockIssueForDelete(ctx, db.LockIssueForDeleteParams{ID: expired.IssueID, WorkspaceID: expired.WorkspaceID}); err != nil {
				return err
			}
			var err error
			input, err = q.ExpireTaskLiveInput(ctx, expired.ID)
			if err != nil {
				return err
			}
			_, err = q.UpdateComment(ctx, db.UpdateCommentParams{ID: input.ReceiptCommentID, Content: IssueSteerReceipt(input.Status)})
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		s.publishIssueSteerReceipt(ctx, input, protocol.EventCommentUpdated)
	}
	return nil
}
