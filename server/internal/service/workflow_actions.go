package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func hasNotificationDocument(n *wf.Notification) bool {
	return n != nil && n.Document != nil && strings.TrimSpace(n.Document.URL) != ""
}

func (s *WorkflowService) ActionPlan(ctx context.Context, ws, taskID pgtype.UUID) (wf.ActionPlan, error) {
	c, err := s.ContextForTask(ctx, ws, taskID, false)
	if err != nil {
		return wf.ActionPlan{}, err
	}
	if c.Step.TaskID != taskID {
		return wf.ActionPlan{Jobs: []wf.ActionJob{}}, nil
	}
	if c.Instance.CurrentStepID != c.Step.ID || c.Instance.Status != "awaiting_actions" {
		return wf.ActionPlan{Jobs: []wf.ActionJob{}}, nil
	}
	row, err := s.Queries.GetWorkflowRelease(ctx, db.GetWorkflowReleaseParams{WorkspaceID: ws, ID: c.Instance.ReleaseID})
	if err != nil {
		return wf.ActionPlan{}, err
	}
	release, err := workflowRelease(row)
	if err != nil {
		return wf.ActionPlan{}, err
	}
	var result wf.Result
	if err = json.Unmarshal(c.Step.SubmittedResult, &result); err != nil {
		return wf.ActionPlan{}, err
	}
	actions, err := s.Queries.ListWorkflowActions(ctx, db.ListWorkflowActionsParams{WorkspaceID: ws, StepID: c.Step.ID})
	if err != nil {
		return wf.ActionPlan{}, err
	}
	plan := wf.ActionPlan{StageKey: c.Step.StageKey, StepID: util.UUIDToString(c.Step.ID), Release: release, Result: result, Inputs: c.Inputs, Jobs: []wf.ActionJob{}}
	for _, a := range actions {
		var spec wf.Action
		if err = json.Unmarshal(a.Spec, &spec); err != nil {
			return plan, err
		}
		plan.Jobs = append(plan.Jobs, wf.ActionJob{ID: util.UUIDToString(a.ID), Status: a.Status, Attempts: a.Attempts, Spec: spec, ResumeGeneration: a.ResumeGeneration})
	}
	return plan, nil
}

// Act uses the native daemon task identity. Starting and acknowledging are
// separate so a crash between the external operation and its receipt is visible.
func (s *WorkflowService) Act(ctx context.Context, ws, taskID, actionID pgtype.UUID, receipt *wf.ActionReceipt) (db.WorkflowAction, error) {
	if receipt != nil && (!slices.Contains([]string{"completed", "failed", "unknown", "missing_capability"}, receipt.Status) || strings.TrimSpace(receipt.Summary) == "" || len(receipt.Summary) > 4000 || len(receipt.Evidence) > 128*1024) {
		return db.WorkflowAction{}, errors.New("invalid action receipt status, summary or evidence")
	}
	context, err := s.ContextForTask(ctx, ws, taskID, false)
	if err != nil {
		return db.WorkflowAction{}, err
	}
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return db.WorkflowAction{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	i, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: ws, ID: context.Instance.ID})
	if err != nil {
		return db.WorkflowAction{}, err
	}
	step, err := q.GetWorkflowStep(ctx, db.GetWorkflowStepParams{WorkspaceID: ws, ID: context.Step.ID})
	if err != nil {
		return db.WorkflowAction{}, err
	}
	if step.TaskID != taskID {
		return db.WorkflowAction{}, ErrWorkflowForbidden
	}
	actions, err := q.ListWorkflowActions(ctx, db.ListWorkflowActionsParams{WorkspaceID: ws, StepID: step.ID})
	if err != nil {
		return db.WorkflowAction{}, err
	}
	index := -1
	for n, a := range actions {
		if a.ID == actionID {
			index = n
			break
		}
	}
	if index < 0 {
		return db.WorkflowAction{}, ErrWorkflowForbidden
	}
	action := actions[index]
	if receipt != nil && len(action.Receipt) > 0 && wf.EqualJSON(action.Receipt, workflowJSON(receipt)) {
		return action, nil
	}
	lateReceipt := receipt != nil && receipt.Status == "completed" && (action.Status == "running" || action.Status == "unknown") && i.Status == "blocked" && len(step.SubmittedResult) > 0
	if i.CurrentStepID != step.ID || (i.Status != "awaiting_actions" && !lateReceipt) {
		return action, workflowConflict("step is not accepting actions")
	}
	task, err := q.GetAgentTask(ctx, taskID)
	if err != nil {
		return action, err
	}
	if task.Status != "running" && !lateReceipt {
		return action, workflowConflict("action source task is not running")
	}
	for _, prior := range actions[:index] {
		if prior.Status != "completed" {
			return action, workflowConflict("a preceding action is incomplete")
		}
	}
	var spec wf.Action
	if err = json.Unmarshal(action.Spec, &spec); err != nil {
		return action, err
	}
	status := "running"
	var raw json.RawMessage
	increment := int32(0)
	if receipt == nil {
		if action.Status != "pending" && !(action.Status == "failed" && !spec.External && action.Attempts < 3) {
			return action, workflowConflict("action cannot be replayed; reconcile an existing receipt")
		}
		increment = 1
	} else {
		if action.Status != "running" && !lateReceipt {
			return action, workflowConflict("action must be claimed before receipt")
		}
		status = receipt.Status
		raw = workflowJSON(receipt)
	}
	action, err = q.UpdateWorkflowAction(ctx, db.UpdateWorkflowActionParams{WorkspaceID: ws, ID: action.ID, Status: status, Receipt: raw, Attempts: increment})
	if err != nil {
		return action, err
	}
	if err = s.event(ctx, q, i, step.ID, "action_"+status, taskID, pgtype.UUID{}, map[string]any{"action_id": util.UUIDToString(action.ID), "receipt": receipt}); err != nil {
		return action, err
	}
	var next db.AgentTaskQueue
	if receipt != nil {
		var result wf.Result
		var options wf.Options
		resultBytes := step.SubmittedResult
		if err = json.Unmarshal(resultBytes, &result); err != nil {
			return action, err
		}
		if err = json.Unmarshal(i.Options, &options); err != nil {
			return action, err
		}
		row, err := q.GetWorkflowRelease(ctx, db.GetWorkflowReleaseParams{WorkspaceID: ws, ID: i.ReleaseID})
		if err != nil {
			return action, err
		}
		release, err := workflowRelease(row)
		if err != nil {
			return action, err
		}
		stage := release.Definition.Stages[step.StageKey]
		stage.Actions = nil
		terminalFailure := status != "completed" && (status != "failed" || spec.External || action.Attempts >= 3)
		allDone := status == "completed" && index == len(actions)-1
		submitted := result
		if terminalFailure || allDone {
			actions[index] = action
			verified, verifyErr := workflowVerifiedArtifacts(result, actions)
			if verifyErr == nil {
				result = verified
			}
			reason := ""
			if terminalFailure {
				// Never copy the internal action name or a raw receipt error into
				// result.Summary: issue comments render this field verbatim to a
				// reader who cannot interpret action names or English errors.
				if action.ActionName == "publish_documents" {
					reason = "文档发布未能在自动重试后完成，成果与已有文档均已保留。"
				} else {
					reason = "一个交付动作未能完成，本阶段成果已保留。"
				}
			}
			if verifyErr != nil {
				reason = strings.TrimSpace(reason + "\n动作回执中的证据不一致，请核对后恢复。")
			}
			if reason != "" {
				result = engineBlockedResult(result, reason, action, stage.RequiresApproval(wf.Completed, options))
			}
			result.Summary = workflowBoundText(result.Summary, 12000)
			plan, err := wf.PlanResult(stage, options, result)
			if err != nil {
				// A completion-shaped notification on an approval gate is a
				// missing-prompt problem, not a failed delivery. Keep the
				// submitted work and fill the human decision prompt instead of
				// downgrading the whole stage to blocked.
				if plan.Status == "awaiting_approval" {
					wf.EnsureApprovalNotification(&result, wf.NotificationEventFor(plan.Status))
					plan, err = wf.PlanResult(stage, options, result)
				}
				if err != nil {
					result = engineBlockedResult(submitted, "动作结果未通过校验："+err.Error(), db.WorkflowAction{}, false)
					plan, err = wf.PlanResult(stage, options, result)
				}
			}
			if err != nil {
				return action, err
			}
			next, err = s.finishResult(ctx, q, i, step, release, result, plan)
			if err != nil {
				return action, err
			}
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return action, err
	}
	s.afterCommit(ctx, ws, step.IssueID, next)
	return action, nil
}

// publishedDocumentDiagnostic extracts only reader-safe identifiers from a
// publish_documents receipt. It never copies URLs, folder tokens, paths or
// arbitrary CLI output into a notification.
func publishedDocumentDiagnostic(receiptJSON []byte) (string, string) {
	if len(receiptJSON) == 0 {
		return "", ""
	}
	var receipt struct {
		Summary  string `json:"summary"`
		Evidence struct {
			PublicationError struct {
				DocumentID string `json:"document_id"`
				Reason     string `json:"reason"`
				Code       string `json:"code"`
			} `json:"publication_error"`
		} `json:"evidence"`
	}
	if json.Unmarshal(receiptJSON, &receipt) != nil {
		return "", ""
	}
	doc := receipt.Evidence.PublicationError.DocumentID
	cause := receipt.Evidence.PublicationError.Reason
	if cause == "" && receipt.Summary != "" {
		// The receipt summary from publish-documents.mjs is already a curated,
		// non-sensitive line ("文档发布结果未确认（<id>）：<reason>。").
		cause = strings.TrimSpace(receipt.Summary)
	}
	if len([]rune(doc)) > 80 {
		doc = string([]rune(doc)[:80])
	}
	if len([]rune(cause)) > 160 {
		cause = string([]rune(cause)[:160])
	}
	return doc, cause
}

// Engine-generated blockers keep the submitted work and replace instructions
// meant for a successful stage with the decision needed to resume it.
func engineBlockedResult(result wf.Result, reason string, action db.WorkflowAction, approvalAfterCompletion bool) wf.Result {
	result.Outcome = wf.Blocked
	result.Summary = workflowBoundText(strings.TrimSpace(result.Summary+"\n\n"+reason), 12000)
	note := wf.Notification{
		Summary: "本阶段未通过校验，已暂停等待你处理。",
		Actions: []string{"请确认是否按现有成果继续：同意请回复确认，需要调整请说明具体问题。"},
		Next:    "确认后恢复本阶段并继续推进。",
	}
	if original := result.Notification; original != nil {
		note.Document = original.Document
		note.Highlights = original.Highlights
	}
	if len(note.Highlights) == 0 {
		note.Highlights = []string{"本阶段已暂停，已有成果保留。"}
	}
	if action.ActionName == "publish_documents" {
		// Only missing publishing capabilities require manual intervention.
		doc, cause := publishedDocumentDiagnostic(action.Receipt)
		note.Summary = "文档发布未成功，系统已重试后仍失败。"
		note.Highlights = []string{"本阶段成果已保留，文档已自动重试发布但仍未取得确认结果。"}
		if doc != "" {
			note.Highlights = append(note.Highlights, "目标文档："+doc+"。")
		}
		if cause != "" {
			note.Highlights = append(note.Highlights, "失败原因："+cause+"。")
		}
		switch action.Status {
		case "missing_capability":
			note.Actions = []string{"请配置文档发布工具、授权和目标目录，配置完成后系统会自动继续发布。"}
		default:
			note.Actions = []string{"系统将在下次对账时再次尝试发布；无需人工检查文档目录。"}
		}
		if approvalAfterCompletion {
			note.Next = "文档发布成功后，系统会发起本阶段的成果审批。"
		} else {
			note.Next = "文档发布成功后，系统会继续本阶段的交付。"
		}
	}
	result.Notification = &note
	return result
}

func workflowVerifiedArtifacts(result wf.Result, actions []db.WorkflowAction) (wf.Result, error) {
	result.Artifacts = slices.Clone(result.Artifacts)
	for _, action := range actions {
		if len(action.Receipt) == 0 {
			continue
		}
		var receipt wf.ActionReceipt
		if err := json.Unmarshal(action.Receipt, &receipt); err != nil {
			return result, err
		}
		if len(receipt.Evidence) == 0 {
			continue
		}
		var evidence struct {
			NotificationImages  []wf.NotificationImage `json:"notification_images"`
			RequiresReview      bool                   `json:"requires_review"`
			NotificationWarning string                 `json:"notification_warning"`
			DeliverySummary     string                 `json:"delivery_summary"`
			BriefURL            string                 `json:"brief_url"`
			BriefTitle          string                 `json:"brief_title"`
			Handoff             json.RawMessage        `json:"handoff"`
			Artifacts           []struct {
				wf.Artifact
				Title string `json:"title"`
			} `json:"artifacts"`
			Repositories []struct {
				ID     string `json:"id"`
				Commit string `json:"commit"`
			} `json:"repositories"`
		}
		if err := json.Unmarshal(receipt.Evidence, &evidence); err != nil {
			return result, err
		}
		if evidence.DeliverySummary != "" {
			result.Summary = workflowBoundText(evidence.DeliverySummary, 12000)
		}
		if evidence.RequiresReview {
			result.Outcome = wf.NeedsReview
		}
		if evidence.NotificationWarning != "" {
			result.Summary += "\n\n" + workflowBoundText(evidence.NotificationWarning, 1000)
		}
		if len(evidence.Handoff) > 0 {
			if len(evidence.Handoff) > 64*1024 || !json.Valid(evidence.Handoff) {
				return result, workflowConflict("invalid handoff receipt")
			}
			result.Handoff = evidence.Handoff
		}
		if len(evidence.NotificationImages) > 0 {
			if err := wf.ValidateNotificationImages(evidence.NotificationImages); err != nil {
				return result, err
			}
			result.NotificationImages = evidence.NotificationImages
		}
		// The daemon-published cumulative page is the reading entry for approval
		// notices. Its receipt URL is authoritative: fill notification.document
		// from it so a stage can never issue an approval notice without material.
		if action.ActionName == "publish_brief" && receipt.Status == "completed" && evidence.BriefURL != "" {
			if result.Notification == nil {
				result.Notification = &wf.Notification{}
			}
			title := strings.TrimSpace(evidence.BriefTitle)
			if title == "" {
				title = "交付产物网页"
			}
			if !hasNotificationDocument(result.Notification) {
				result.Notification.Document = &wf.NotificationDocument{Title: title, URL: evidence.BriefURL}
			}
			result.PublishedDocuments = append(result.PublishedDocuments, wf.NotificationDocument{Title: title, URL: evidence.BriefURL})
		}
		for _, verified := range evidence.Artifacts {
			for n, current := range result.Artifacts {
				if current.Kind != verified.Kind || current.Path != verified.Path || (current.Repository != "" && current.Repository != verified.Repository) {
					continue
				}
				if current.SHA256 != "" && verified.SHA256 != "" && current.SHA256 != verified.SHA256 {
					return result, workflowConflict("artifact changed between local actions")
				}
				if verified.SHA256 != "" {
					current.SHA256 = verified.SHA256
				}
				if current.PublicationSHA256 != "" && verified.PublicationSHA256 != "" && current.PublicationSHA256 != verified.PublicationSHA256 {
					return result, workflowConflict("publication media changed between local actions")
				}
				if verified.PublicationSHA256 != "" {
					current.PublicationSHA256 = verified.PublicationSHA256
				}
				if verified.URL != "" {
					current.URL = verified.URL
					// A stage can supply its own human-facing HTML reading copy in
					// notification.document. When present it replaces the archived
					// source document as the reading entry, so do not list both.
					if action.ActionName == "publish_documents" && receipt.Status == "completed" && !hasNotificationDocument(result.Notification) {
						title := strings.TrimSpace(verified.Title)
						if title == "" {
							title = "查看文档"
						}
						result.PublishedDocuments = append(result.PublishedDocuments, wf.NotificationDocument{Title: title, URL: verified.URL})
					}
				}
				if verified.Repository != "" {
					current.Repository = verified.Repository
				}
				if verified.Revision != "" {
					current.Revision = verified.Revision
				}
				result.Artifacts[n] = current
			}
		}
		for n, current := range result.Artifacts {
			for _, repo := range evidence.Repositories {
				if current.Repository == repo.ID {
					if current.Commit != "" && repo.Commit != "" && current.Commit != repo.Commit {
						return result, workflowConflict("repository commit changed between verification and publication")
					}
					current.Commit = repo.Commit
					result.Artifacts[n] = current
				}
			}
		}
	}
	return result, nil
}
