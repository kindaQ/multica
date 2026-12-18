package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// AdoptRetry follows native retry lineage only; a human reply or manual rerun
// cannot silently take ownership of a workflow step.
func (s *WorkflowService) AdoptRetry(ctx context.Context, ws, taskID pgtype.UUID) error {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	step, err := q.GetWorkflowRetryAncestorStep(ctx, db.GetWorkflowRetryAncestorStepParams{WorkspaceID: ws, ID: taskID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	i, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: ws, ID: step.InstanceID})
	if err != nil {
		return err
	}
	step, err = q.GetWorkflowRetryAncestorStep(ctx, db.GetWorkflowRetryAncestorStepParams{WorkspaceID: ws, ID: taskID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if step.TaskID == taskID {
		return nil
	}
	task, err := q.GetAgentTaskInWorkspace(ctx, db.GetAgentTaskInWorkspaceParams{WorkspaceID: ws, ID: taskID})
	if err != nil {
		return err
	}
	if i.Status != "running" || len(step.Result) > 0 || task.AgentID != step.AgentID || task.IssueID != step.IssueID {
		return workflowConflict("retry cannot replace an accepted or inactive workflow step")
	}
	previous := step.TaskID
	if _, err = q.RebindWorkflowRetryTask(ctx, db.RebindWorkflowRetryTaskParams{WorkspaceID: ws, ID: step.ID, TaskID: taskID}); err != nil {
		return err
	}
	if err = s.event(ctx, q, i, step.ID, "native_retry", previous, pgtype.UUID{}, map[string]any{"next_task_id": taskID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ReconcileTerminalSteps runs inside Multica's existing runtime sweeper. It
// observes native terminal states and never creates a second runtime watchdog.
func (s *WorkflowService) ReconcileTerminalSteps(ctx context.Context) error {
	steps, err := s.Queries.ListWorkflowTerminalSteps(ctx)
	if err != nil {
		return err
	}
	for _, step := range steps {
		if err := s.ReconcileTask(ctx, step.WorkspaceID, step.TaskID); err != nil {
			slog.Warn("workflow terminal reconciliation failed", "step_id", step.ID, "error", err)
		}
	}
	return nil
}

func (s *WorkflowService) ReconcileTask(ctx context.Context, ws, taskID pgtype.UUID) error {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	step, err := q.GetWorkflowStepByTask(ctx, db.GetWorkflowStepByTaskParams{WorkspaceID: ws, TaskID: taskID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	i, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: ws, ID: step.InstanceID})
	if err != nil {
		return err
	}
	step, err = q.GetWorkflowStep(ctx, db.GetWorkflowStepParams{WorkspaceID: ws, ID: step.ID})
	if err != nil {
		return err
	}
	if i.CurrentStepID != step.ID || step.TaskID != taskID || !slices.Contains([]string{"running", "awaiting_actions", "revision_pending"}, i.Status) {
		return nil
	}
	task, err := q.GetAgentTaskInWorkspace(ctx, db.GetAgentTaskInWorkspaceParams{WorkspaceID: ws, ID: taskID})
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"completed", "failed", "cancelled"}, task.Status) {
		return nil
	}
	row, err := q.GetWorkflowRelease(ctx, db.GetWorkflowReleaseParams{WorkspaceID: ws, ID: i.ReleaseID})
	if err != nil {
		return err
	}
	release, err := workflowRelease(row)
	if err != nil {
		return err
	}
	if i.Status == "revision_pending" {
		events, err := q.ListWorkflowEvents(ctx, db.ListWorkflowEventsParams{WorkspaceID: ws, InstanceID: i.ID})
		if err != nil {
			return err
		}
		for _, event := range events {
			if event.EventType != "revision_pending" || event.StepID != step.ID {
				continue
			}
			var response WorkflowHumanResponse
			if err := json.Unmarshal(event.Payload, &response); err != nil {
				return err
			}
			next, err := s.replaceStage(ctx, q, i, step, release, response.TargetStage, event.SourceCommentID)
			if err != nil {
				return err
			}
			if err := tx.Commit(ctx); err != nil {
				return err
			}
			s.afterCommit(ctx, ws, step.IssueID, next)
			return nil
		}
		return workflowConflict("pending revision source is unavailable")
	}
	if len(step.Result) == 0 {
		child, childErr := q.GetWorkflowRetryChild(ctx, db.GetWorkflowRetryChildParams{WorkspaceID: ws, RetryOfTaskID: taskID})
		if childErr == nil {
			if _, err = q.RebindWorkflowRetryTask(ctx, db.RebindWorkflowRetryTaskParams{WorkspaceID: ws, ID: step.ID, TaskID: child.ID}); err != nil {
				return err
			}
			if err = s.event(ctx, q, i, step.ID, "native_retry", taskID, pgtype.UUID{}, map[string]any{"next_task_id": child.ID}); err != nil {
				return err
			}
			return tx.Commit(ctx)
		}
		if !errors.Is(childErr, pgx.ErrNoRows) {
			return childErr
		}
	}
	_, _, _, _, maxRecovery := release.Definition.Stages[step.StageKey].Reliability()
	var next db.AgentTaskQueue
	if task.Status == "completed" && len(step.Result) == 0 && step.RecoveryCount < int32(maxRecovery) {
		peer, err := q.HasWorkflowRunnablePeer(ctx, db.HasWorkflowRunnablePeerParams{IssueID: step.IssueID, AgentID: step.AgentID, ID: taskID})
		if err != nil {
			return err
		}
		// Native user-message reconciliation has priority over a recovery turn.
		if peer {
			return nil
		}
		agent, err := s.resolveRole(ctx, q, ws, i.SquadID, release.Definition.Stages[step.StageKey].Role)
		if err == nil && s.CanInvoke != nil && !s.CanInvoke(ctx, agent, i.CreatedBy) {
			err = workflowConflict("the current role agent is not invocable by the delivery owner")
		}
		if err == nil {
			issue, loadErr := q.SetWorkflowIssueOwner(ctx, db.SetWorkflowIssueOwnerParams{WorkspaceID: ws, ID: step.IssueID, AssigneeID: agent.ID})
			if loadErr != nil {
				return loadErr
			}
			note := notificationRecoveryNote(ctx, q, ws, i.ID, step.ID, taskID)
			next, err = (&TaskService{Queries: q}).EnqueueTaskForIssueWithHandoff(ctx, issue, note, i.CreatedBy)
			if err != nil {
				return err
			}
			if _, err = q.RecoverWorkflowStepBounded(ctx, db.RecoverWorkflowStepBoundedParams{WorkspaceID: ws, ID: step.ID, TaskID: next.ID, AgentID: agent.ID, RecoveryCount: int32(maxRecovery)}); err != nil {
				return err
			}
			if err = s.event(ctx, q, i, step.ID, "submit_recovery", taskID, pgtype.UUID{}, map[string]any{"next_task_id": next.ID, "recovery_count": step.RecoveryCount + 1}); err != nil {
				return err
			}
		}
		if err != nil && !errors.Is(err, ErrWorkflowConflict) {
			return err
		}
	}
	if !next.ID.Valid {
		result := wf.Result{Outcome: wf.Blocked, Summary: "本阶段运行已经结束，但未提交阶段结果；补交未成功。请检查运行记录后回复恢复。"}
		if task.Status != "completed" {
			result.Summary = "本阶段运行" + task.Status + "，当前没有待执行的原生重试。请检查运行记录后回复恢复。"
		}
		if len(step.Result) > 0 {
			if err = json.Unmarshal(step.Result, &result); err != nil {
				return err
			}
			result.Outcome = wf.Blocked
			result.Summary += "\n\n阶段操作尚未收到完整回执，运行已结束。可能缺少定制 Daemon 能力或回执未送达；已保留提交结果和操作记录。请核对外部发布结果后恢复，不要盲目重复发布。"
		}
		stage := release.Definition.Stages[step.StageKey]
		var options wf.Options
		if err = json.Unmarshal(i.Options, &options); err != nil {
			return err
		}
		var outstanding db.WorkflowAction
		if len(step.Result) > 0 {
			actions, err := q.ListWorkflowActions(ctx, db.ListWorkflowActionsParams{WorkspaceID: ws, StepID: step.ID})
			if err != nil {
				return err
			}
			for _, action := range actions {
				if action.Status != "completed" {
					outstanding = action
					break
				}
			}
		}
		result = engineBlockedResult(result, "", outstanding, stage.RequiresApproval(wf.Completed, options))
		plan, err := wf.PlanResult(stage, options, result)
		if err != nil {
			return err
		}
		if _, err = s.finishResult(ctx, q, i, step, release, result, plan); err != nil {
			return err
		}
		if err = s.event(ctx, q, i, step.ID, "terminal_without_closeout", taskID, pgtype.UUID{}, map[string]any{"task_status": task.Status}); err != nil {
			return err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	s.afterCommit(ctx, ws, step.IssueID, next)
	return nil
}

// notificationRecoveryNote builds the handoff for a bounded recovery session.
// When the previous result was rejected only for missing notification fields,
// the exact fields are injected so the next agent corrects the result JSON
// without repeating the development, test or publication work.
func notificationRecoveryNote(ctx context.Context, q *db.Queries, ws, instanceID, stepID, sourceTaskID pgtype.UUID) string {
	generic := "补齐本阶段的已有工作结果。读取当前阶段要求和已有成果，直接返回结果 JSON；保留已完成的开发、测试和发布记录。无法恢复结果时，返回 blocked 并说明具体原因。"
	events, err := q.ListWorkflowEvents(ctx, db.ListWorkflowEventsParams{WorkspaceID: ws, InstanceID: instanceID})
	if err != nil {
		return generic
	}
	var fields []string
	var eventType string
	for _, e := range events {
		if e.EventType != "notification_validation_failed" || e.StepID != stepID || !e.SourceTaskID.Valid || e.SourceTaskID != sourceTaskID {
			continue
		}
		var payload struct {
			MissingFields []string `json:"missing_fields"`
			Event         string   `json:"event"`
		}
		if json.Unmarshal(e.Payload, &payload) == nil && len(payload.MissingFields) > 0 {
			fields, eventType = payload.MissingFields, payload.Event
		}
	}
	if len(fields) == 0 {
		return generic
	}
	var b strings.Builder
	b.WriteString("上次结果已通过业务校验，仅通知字段不合规而未被接受。不要重做开发、测试或发布，保留已有成果；只修正下列通知字段后重新提交完整结果 JSON。")
	b.WriteString("通知只写用户关心的成果和下一步，用中文业务语言；summary 只写一句结论，highlights 用 2 到 5 条短分点写清完成情况，next 只写一句下一步。document 只能写在 notification.document，不要放在结果 JSON 顶层。不写阶段 key、英文动作名、命令、脚本、提交 hash、分支、日志文件名、动作回执、revision、sha256、测试统计、内部变量名或流程配置。")
	if eventType == wf.NoticeApprovalNeeded || eventType == wf.NoticeBlocked {
		b.WriteString("这是卡点通知：highlights 写当前卡在哪里；actions 必须写清需要人确认、补充或处理什么；next 写人工处理后的去向。")
	}
	if eventType != "" {
		b.WriteString("\n通知事件：" + eventType + "。")
	}
	b.WriteString("\n缺失或不合规的字段：")
	for _, field := range fields {
		b.WriteString("\n- " + field)
	}
	return b.String()
}
