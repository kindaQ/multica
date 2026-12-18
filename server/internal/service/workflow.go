package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

var ErrWorkflowConflict = errors.New("workflow state conflict")
var ErrWorkflowForbidden = errors.New("workflow operation is not allowed")

type WorkflowService struct {
	Queries   *db.Queries
	TxStarter TxStarter
	Tasks     *TaskService
	Bus       *events.Bus
	CanInvoke func(context.Context, db.Agent, pgtype.UUID) bool
}

func NewWorkflowService(q *db.Queries, tx TxStarter, tasks *TaskService, bus *events.Bus) *WorkflowService {
	return &WorkflowService{Queries: q, TxStarter: tx, Tasks: tasks, Bus: bus}
}

type WorkflowStartParams struct {
	RootIssueID pgtype.UUID `json:"root_issue_id"`
	SquadID     pgtype.UUID `json:"squad_id"`
	Title       string      `json:"title"`
	RequestKey  string      `json:"request_key"`
	Options     wf.Options  `json:"options"`
}

type WorkflowView struct {
	Instance      db.WorkflowInstance       `json:"instance"`
	Steps         []db.WorkflowStep         `json:"steps"`
	Events        []db.WorkflowEvent        `json:"events"`
	Notifications []db.WorkflowNotification `json:"notifications"`
}

func workflowJSON(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Sprintf("workflow: non-serializable internal value: %v", err))
	}
	return data
}

func workflowRelease(row db.WorkflowRelease) (wf.Release, error) {
	var release wf.Release
	err := json.Unmarshal(row.Snapshot, &release)
	return release, err
}

func workflowConflict(message string) error {
	return fmt.Errorf("%w: %s", ErrWorkflowConflict, message)
}

func workflowBoundText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}

func (s *WorkflowService) Publish(ctx context.Context, workspaceID, userID pgtype.UUID, bundle wf.Bundle, enable bool) (db.WorkflowRelease, error) {
	release, err := wf.Compile(bundle)
	if err != nil {
		return db.WorkflowRelease{}, err
	}
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return db.WorkflowRelease{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	if _, err = q.LockWorkflowWorkspace(ctx, workspaceID); err != nil {
		return db.WorkflowRelease{}, err
	}
	row, err := q.CreateWorkflowRelease(ctx, db.CreateWorkflowReleaseParams{ID: dbid.NewV7(), WorkspaceID: workspaceID, Name: release.Definition.Name, Version: release.Definition.Version, ContentHash: release.Hash, Snapshot: workflowJSON(release), CreatedBy: userID})
	if err != nil {
		return row, err
	}
	if row.ContentHash != release.Hash {
		return row, workflowConflict("this release version already contains different files; publish a new version")
	}
	var changes workflowConfigurationChanges
	if enable {
		if _, changes, err = s.enableWorkspace(ctx, q, workspaceID, row.ID); err != nil {
			return row, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return row, err
	}
	s.publishWorkflowConfiguration(workspaceID, changes)
	return row, nil
}

func (s *WorkflowService) Start(ctx context.Context, workspaceID, userID pgtype.UUID, p WorkflowStartParams) (WorkflowView, error) {
	requestBody := workflowJSON(p)
	if err := p.Options.Validate(); err != nil {
		return WorkflowView{}, err
	}
	if len(p.RequestKey) == 0 || len(p.RequestKey) > 128 || strings.TrimSpace(p.Title) == "" || len(p.Title) > 500 {
		return WorkflowView{}, errors.New("request_key and delivery title are required")
	}
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return WorkflowView{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	if _, err = q.LockWorkflowWorkspace(ctx, workspaceID); err != nil {
		return WorkflowView{}, err
	}
	existing, err := q.GetWorkflowInstanceByRequest(ctx, db.GetWorkflowInstanceByRequestParams{WorkspaceID: workspaceID, RequestKey: p.RequestKey})
	if err == nil {
		if !wf.EqualJSON(existing.RequestBody, workflowJSON(p)) {
			return WorkflowView{}, workflowConflict("request_key was already used for another delivery")
		}
		return workflowView(ctx, q, workspaceID, existing.ID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return WorkflowView{}, err
	}
	if _, err = q.LockWorkflowRootIssue(ctx, db.LockWorkflowRootIssueParams{ID: p.RootIssueID, WorkspaceID: workspaceID}); err != nil {
		return WorkflowView{}, err
	}
	root, err := q.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{ID: p.RootIssueID, WorkspaceID: workspaceID})
	if err != nil {
		return WorkflowView{}, err
	}
	squad, err := q.GetSquadInWorkspace(ctx, db.GetSquadInWorkspaceParams{ID: p.SquadID, WorkspaceID: workspaceID})
	if err != nil {
		return WorkflowView{}, err
	}
	if squad.ArchivedAt.Valid {
		return WorkflowView{}, workflowConflict("squad is archived")
	}
	row, err := q.GetEnabledWorkflowRelease(ctx, workspaceID)
	if err != nil {
		return WorkflowView{}, err
	}
	release, err := workflowRelease(row)
	if err != nil {
		return WorkflowView{}, err
	}
	merged := release.Definition.EntryOptions()
	for key, value := range p.Options {
		merged[key] = value
	}
	p.Options = merged
	if err := release.Definition.ValidateOptions(p.Options); err != nil {
		return WorkflowView{}, err
	}

	for _, role := range release.Definition.Roles {
		agent, roleErr := s.resolveRole(ctx, q, workspaceID, p.SquadID, role)
		if roleErr != nil {
			return WorkflowView{}, roleErr
		}
		if s.CanInvoke != nil && !s.CanInvoke(ctx, agent, userID) {
			return WorkflowView{}, ErrWorkflowForbidden
		}
	}
	if root.Status == "done" {
		if _, err := q.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{WorkspaceID: workspaceID, ID: root.ID, Status: "in_progress"}); err != nil {
			return WorkflowView{}, err
		}
	}
	instanceID := dbid.NewV7()
	child := root
	if release.Definition.IssueScope != "root" {
		number, numberErr := q.IncrementIssueCounter(ctx, workspaceID)
		if numberErr != nil {
			return WorkflowView{}, numberErr
		}
		child, err = q.CreateIssue(ctx, db.CreateIssueParams{ID: dbid.NewV7(), WorkspaceID: workspaceID, Title: p.Title, Description: root.Description, Status: "todo", Priority: root.Priority, CreatorType: "member", CreatorID: userID, ParentIssueID: root.ID, ProjectID: root.ProjectID, Number: number})
		if err != nil {
			return WorkflowView{}, err
		}
	}

	if _, err = q.SetIssueMetadataKey(ctx, db.SetIssueMetadataKeyParams{ID: child.ID, WorkspaceID: workspaceID, Key: "workflow_instance_id", Value: workflowJSON(util.UUIDToString(instanceID))}); err != nil {
		return WorkflowView{}, err
	}
	instance, err := q.CreateWorkflowInstance(ctx, db.CreateWorkflowInstanceParams{ID: instanceID, WorkspaceID: workspaceID, ReleaseID: row.ID, RootIssueID: root.ID, IssueID: child.ID, SquadID: p.SquadID, RequestKey: p.RequestKey, RequestBody: requestBody, Options: workflowJSON(p.Options), Status: "running", CreatedBy: userID})
	if err != nil {
		return WorkflowView{}, err
	}
	_, task, err := s.enterStage(ctx, q, instance, release, release.Definition.Entry)
	if err != nil {
		return WorkflowView{}, err
	}
	if err = s.event(ctx, q, instance, pgtype.UUID{}, "started", pgtype.UUID{}, pgtype.UUID{}, p); err != nil {
		return WorkflowView{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return WorkflowView{}, err
	}
	s.afterCommit(ctx, workspaceID, child.ID, task)
	s.publishWorkflowIssue(ctx, workspaceID, child.ID, protocol.EventIssueCreated)
	s.publishWorkflowIssue(ctx, workspaceID, root.ID, protocol.EventIssueUpdated)
	return s.View(ctx, workspaceID, instanceID)
}

func (s *WorkflowService) View(ctx context.Context, workspaceID, id pgtype.UUID) (WorkflowView, error) {
	return workflowView(ctx, s.Queries, workspaceID, id)
}

func workflowView(ctx context.Context, q *db.Queries, workspaceID, id pgtype.UUID) (WorkflowView, error) {
	i, err := q.GetWorkflowInstance(ctx, db.GetWorkflowInstanceParams{WorkspaceID: workspaceID, ID: id})
	if err != nil {
		return WorkflowView{}, err
	}
	steps, err := q.ListWorkflowSteps(ctx, db.ListWorkflowStepsParams{WorkspaceID: workspaceID, InstanceID: id})
	if err != nil {
		return WorkflowView{}, err
	}
	log, err := q.ListWorkflowEvents(ctx, db.ListWorkflowEventsParams{WorkspaceID: workspaceID, InstanceID: id})
	if err != nil {
		return WorkflowView{}, err
	}
	notifications, err := q.ListWorkflowNotifications(ctx, db.ListWorkflowNotificationsParams{WorkspaceID: workspaceID, InstanceID: id})
	return WorkflowView{Instance: i, Steps: steps, Events: log, Notifications: notifications}, err
}

func (s *WorkflowService) resolveRole(ctx context.Context, q *db.Queries, workspaceID, squadID pgtype.UUID, role string) (db.Agent, error) {
	squad, err := q.GetSquadInWorkspace(ctx, db.GetSquadInWorkspaceParams{WorkspaceID: workspaceID, ID: squadID})
	if err != nil {
		return db.Agent{}, err
	}
	if squad.ArchivedAt.Valid {
		return db.Agent{}, workflowConflict("squad is archived")
	}
	members, err := q.ListSquadMembers(ctx, squadID)
	if err != nil {
		return db.Agent{}, err
	}
	var selected pgtype.UUID
	for _, member := range members {
		if member.Role != role || member.MemberType != "agent" {
			continue
		}
		if selected.Valid {
			return db.Agent{}, workflowConflict("squad role is ambiguous: " + role)
		}
		selected = member.MemberID
	}
	if !selected.Valid {
		return db.Agent{}, workflowConflict("squad role is missing: " + role)
	}
	if role == "leader" && selected != squad.LeaderID {
		return db.Agent{}, workflowConflict("leader role must identify the squad's actual leader")
	}
	agent, err := q.GetAgent(ctx, selected)
	if err != nil {
		return agent, err
	}
	if agent.WorkspaceID != workspaceID || agent.ArchivedAt.Valid || !agent.RuntimeID.Valid {
		return agent, workflowConflict("squad role has no available agent/runtime: " + role)
	}
	return agent, nil
}

func (s *WorkflowService) stageAgent(ctx context.Context, q *db.Queries, instance db.WorkflowInstance, release wf.Release, key string) (db.Agent, error) {
	stage, ok := release.Definition.Stages[key]
	if !ok {
		return db.Agent{}, workflowConflict("unknown stage")
	}
	visits, err := q.ListWorkflowSteps(ctx, db.ListWorkflowStepsParams{WorkspaceID: instance.WorkspaceID, InstanceID: instance.ID})
	if err != nil {
		return db.Agent{}, err
	}
	count := 0
	for _, step := range visits {
		if step.StageKey == key {
			count++
		}
	}
	limit := stage.MaxVisits
	if limit > 0 && count >= limit {
		return db.Agent{}, workflowConflict("stage visit limit reached")
	}
	agent, err := s.resolveRole(ctx, q, instance.WorkspaceID, instance.SquadID, stage.Role)
	if err != nil {
		return db.Agent{}, err
	}
	if s.CanInvoke != nil && !s.CanInvoke(ctx, agent, instance.CreatedBy) {
		return db.Agent{}, ErrWorkflowForbidden
	}
	return agent, nil
}

// enterStage participates in the caller's transaction; wakeups follow commit.
func (s *WorkflowService) enterStage(ctx context.Context, q *db.Queries, instance db.WorkflowInstance, release wf.Release, key string) (db.WorkflowStep, db.AgentTaskQueue, error) {
	agent, err := s.stageAgent(ctx, q, instance, release, key)
	if err != nil {
		return db.WorkflowStep{}, db.AgentTaskQueue{}, err
	}
	stage := release.Definition.Stages[key]
	issueID := instance.IssueID
	if stage.IssueScope == "root" {
		issueID = instance.RootIssueID
	}
	issue, err := q.SetWorkflowIssueOwner(ctx, db.SetWorkflowIssueOwnerParams{WorkspaceID: instance.WorkspaceID, ID: issueID, AssigneeID: agent.ID})
	if err != nil {
		return db.WorkflowStep{}, db.AgentTaskQueue{}, err
	}
	issue, err = q.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{WorkspaceID: instance.WorkspaceID, ID: issueID, Status: "in_progress"})
	if err != nil {
		return db.WorkflowStep{}, db.AgentTaskQueue{}, err
	}
	stepID := dbid.NewV7()
	note := fmt.Sprintf("当前阶段：%s。", stage.Title)
	history, _ := q.ListWorkflowSteps(ctx, db.ListWorkflowStepsParams{WorkspaceID: instance.WorkspaceID, InstanceID: instance.ID})
	if len(history) > 0 {
		previous := history[len(history)-1]
		var prior wf.Result
		if json.Unmarshal(previous.Result, &prior) == nil {
			if prior.Outcome == wf.NeedsReview {
				note += "\n核对上次结果中的文档差异，保留适用成果，合并新增内容并记录实际文档版本。"
			}
			// The next stage must not have to reconstruct context from scratch.
			// Name the prior stage, its conclusion and where its artifacts live,
			// so the role knows exactly what to read before starting.
			note += "\n上一阶段（" + previous.StageKey + "）结论：" + truncateForSummary(prior.Summary, 600)
			if len(prior.Artifacts) > 0 {
				note += "\n已有产物（沿用，勿重复创建）："
				for _, artifact := range prior.Artifacts {
					note += "\n- " + artifact.Kind + "：" + artifact.Path
				}
			}
			if len(prior.Handoff) > 0 {
				note += "\n完整交接信息见本 Issue 的 workflow context（handoff），包含仓库、分支、commit、校验命令与产物发布标记。"
			}
		}
	}
	note += "\n原始任务：" + util.UUIDToString(instance.RootIssueID) + "。理解需求时读取原始请求及附件。"
	txTasks := &TaskService{Queries: q}
	task, err := txTasks.EnqueueTaskForIssueWithHandoff(ctx, issue, note, instance.CreatedBy)
	if err != nil {
		return db.WorkflowStep{}, task, err
	}
	step, err := q.CreateWorkflowStep(ctx, db.CreateWorkflowStepParams{ID: stepID, WorkspaceID: instance.WorkspaceID, InstanceID: instance.ID, StageKey: key, IssueID: issueID, TaskID: task.ID, AgentID: agent.ID, Status: "running"})
	if err != nil {
		return step, task, err
	}
	if step, err = s.applyStepDeadline(ctx, q, step, stage, "running"); err != nil {
		return step, task, err
	}
	if _, err = q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: instance.WorkspaceID, ID: instance.ID, Status: "running", CurrentStepID: step.ID}); err != nil {
		return step, task, err
	}
	err = s.event(ctx, q, instance, step.ID, "stage_entered", task.ID, pgtype.UUID{}, map[string]any{"stage": key, "role": stage.Role})
	if err == nil && stage.Kind == "action" {
		result := wf.Result{Outcome: wf.Completed, Summary: stage.Title}
		var options wf.Options
		if err = json.Unmarshal(instance.Options, &options); err != nil {
			return step, task, err
		}
		plan, planErr := wf.PlanResultForStage(step.StageKey, stage, options, result)
		if planErr != nil {
			return step, task, planErr
		}
		step, err = q.UpdateWorkflowStepResult(ctx, db.UpdateWorkflowStepResultParams{WorkspaceID: instance.WorkspaceID, ID: step.ID, Status: plan.Status, Result: workflowJSON(result), ResultVersion: plan.Version})
		if err != nil {
			return step, task, err
		}
		for _, action := range stage.Actions {
			if _, err = q.CreateWorkflowAction(ctx, db.CreateWorkflowActionParams{ID: dbid.NewV7(), WorkspaceID: instance.WorkspaceID, InstanceID: instance.ID, StepID: step.ID, TaskID: task.ID, ActionName: action.Name, Spec: workflowJSON(action)}); err != nil {
				return step, task, err
			}
		}
		_, err = q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: instance.WorkspaceID, ID: instance.ID, Status: "awaiting_actions", CurrentStepID: step.ID})
	}

	return step, task, err
}

func (s *WorkflowService) Submit(ctx context.Context, workspaceID, taskID, stepID pgtype.UUID, result wf.Result) (WorkflowView, error) {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return WorkflowView{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	step, err := q.GetWorkflowStep(ctx, db.GetWorkflowStepParams{WorkspaceID: workspaceID, ID: stepID})
	if err != nil {
		return WorkflowView{}, err
	}
	instance, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: workspaceID, ID: step.InstanceID})
	if err != nil {
		return WorkflowView{}, err
	}
	// Reload after the instance lock: another submit may have committed while waiting.
	step, err = q.GetWorkflowStep(ctx, db.GetWorkflowStepParams{WorkspaceID: workspaceID, ID: stepID})
	if err != nil {
		return WorkflowView{}, err
	}
	if step.TaskID != taskID {
		return WorkflowView{}, ErrWorkflowForbidden
	}
	if len(step.SubmittedResult) > 0 {
		if !wf.EqualJSON(step.SubmittedResult, workflowJSON(result)) {
			return WorkflowView{}, workflowConflict("this step already has a different result")
		}
		return workflowView(ctx, q, workspaceID, instance.ID)
	}
	if instance.CurrentStepID != step.ID || instance.Status != "running" || step.Status != "running" {
		return WorkflowView{}, workflowConflict("step is not accepting results")
	}
	task, err := q.GetAgentTask(ctx, taskID)
	if err != nil {
		return WorkflowView{}, err
	}
	if task.Status != "running" || task.AgentID != step.AgentID || task.IssueID != step.IssueID {
		return WorkflowView{}, workflowConflict("source task is not the active step execution")
	}
	row, err := q.GetWorkflowRelease(ctx, db.GetWorkflowReleaseParams{WorkspaceID: workspaceID, ID: instance.ReleaseID})
	if err != nil {
		return WorkflowView{}, err
	}
	release, err := workflowRelease(row)
	if err != nil {
		return WorkflowView{}, err
	}
	var options wf.Options
	if err = json.Unmarshal(instance.Options, &options); err != nil {
		return WorkflowView{}, err
	}
	stage := release.Definition.Stages[step.StageKey]
	if result.Options != nil {
		stage := release.Definition.Stages[step.StageKey]
		for key, value := range *result.Options {
			if step.StageKey != release.Definition.Entry && !slices.Contains(stage.Updates, key) {
				return WorkflowView{}, workflowConflict("stage cannot update variable " + key)
			}
			options[key] = value
		}
		if err := release.Definition.ValidateOptions(options); err != nil {
			return WorkflowView{}, err
		}
		if result.Outcome != wf.Completed {
			return WorkflowView{}, workflowConflict("variable updates require a completed result")
		}
		instance, err = q.UpdateWorkflowOptions(ctx, db.UpdateWorkflowOptionsParams{WorkspaceID: workspaceID, ID: instance.ID, Options: workflowJSON(options)})
		if err != nil {
			return WorkflowView{}, err
		}
	}

	plan, err := wf.PlanResultForStage(step.StageKey, stage, options, result)
	if err != nil {
		// An approval gate reached with a completion-shaped notification is a
		// missing decision prompt, not a failed stage. Fill the human prompt and
		// keep the work so the user sees a confirmation, not a false blocker.
		if plan.Status == "awaiting_approval" {
			wf.EnsureApprovalNotification(&result, wf.NotificationEventForResult(plan.Status, result.Notification))
			plan, err = wf.PlanResultForStage(step.StageKey, stage, options, result)
		}
	}
	if err != nil {
		// A notification-only failure leaves step.result unset (so the bounded
		// recovery path stays eligible). Persist the missing fields outside this
		// rolling-back transaction so ReconcileTask can inject them into the
		// next agent session instead of replaying a generic note.
		if plan.Status != "" {
			event := wf.NotificationEventForResult(plan.Status, result.Notification)
			problems := wf.MissingNotificationFields(result.Notification, event)
			problems = append(problems, wf.MissingStageNotificationFields(step.StageKey, result)...)
			if len(problems) > 0 {
				if evErr := s.event(ctx, s.Queries, instance, step.ID, "notification_validation_failed", taskID, pgtype.UUID{}, map[string]any{
					"missing_fields": problems,
					"event":          event,
				}); evErr != nil {
					slog.Warn("workflow notification validation event failed", "step_id", util.UUIDToString(step.ID), "error", evErr)
				}
			}
		}
		return WorkflowView{}, err
	}
	step, err = q.UpdateWorkflowStepResult(ctx, db.UpdateWorkflowStepResultParams{WorkspaceID: workspaceID, ID: step.ID, Status: plan.Status, Result: workflowJSON(result), ResultVersion: plan.Version})
	if err != nil {
		return WorkflowView{}, err
	}
	if err = s.event(ctx, q, instance, step.ID, "result_submitted", taskID, pgtype.UUID{}, result); err != nil {
		return WorkflowView{}, err
	}
	var next db.AgentTaskQueue
	if plan.Status == "awaiting_actions" {
		_, actionTimeout, _, _, _ := stage.Reliability()
		for _, action := range stage.Actions {
			actionRow, createErr := q.CreateWorkflowAction(ctx, db.CreateWorkflowActionParams{ID: dbid.NewV7(), WorkspaceID: workspaceID, InstanceID: instance.ID, StepID: step.ID, TaskID: step.TaskID, ActionName: action.Name, Spec: workflowJSON(action)})
			if createErr != nil {
				return WorkflowView{}, createErr
			}
			if actionTimeout > 0 {
				if _, err = q.SetWorkflowActionDeadline(ctx, db.SetWorkflowActionDeadlineParams{WorkspaceID: workspaceID, ID: actionRow.ID, DeadlineAt: pgtype.Timestamptz{Time: time.Now().Add(actionTimeout), Valid: true}}); err != nil {
					return WorkflowView{}, err
				}
			}
		}
		if step, err = s.applyStepDeadline(ctx, q, step, stage, "awaiting_actions"); err != nil {
			return WorkflowView{}, err
		}
		_, err = q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: workspaceID, ID: instance.ID, Status: "awaiting_actions", CurrentStepID: step.ID})
	} else {
		next, err = s.finishResult(ctx, q, instance, step, release, result, plan)
	}
	if err != nil {
		return WorkflowView{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return WorkflowView{}, err
	}
	s.afterCommit(ctx, workspaceID, step.IssueID, next)
	return s.View(ctx, workspaceID, instance.ID)
}

func (s *WorkflowService) finishResult(ctx context.Context, q *db.Queries, instance db.WorkflowInstance, step db.WorkflowStep, release wf.Release, result wf.Result, plan wf.ResultPlan) (db.AgentTaskQueue, error) {
	escalated := false
	// Rework may loop across stages (development -> review -> verification ->
	// fix -> review). Count reworks across the whole loop, not just the current
	// stage, and hand the decision to a human once the loop limit is reached.
	// needs_review is a tool-only retry and never counts as a business rework.
	if result.Outcome == wf.Rework && plan.Status == "ready" {
		limit := 0
		cycleStages := map[string]bool{step.StageKey: true}
		if _, cycle, ok := release.Definition.ReworkCycleFor(step.StageKey); ok {
			limit = cycle.Limit
			cycleStages = make(map[string]bool, len(cycle.Stages))
			for _, key := range cycle.Stages {
				cycleStages[key] = true
			}
		} else if stageLimit := release.Definition.Stages[step.StageKey].ReworkApprovalAfter; stageLimit > 0 {
			limit = stageLimit
		}
		if limit > 0 {
			history, err := q.ListWorkflowSteps(ctx, db.ListWorkflowStepsParams{WorkspaceID: instance.WorkspaceID, InstanceID: instance.ID})
			if err != nil {
				return db.AgentTaskQueue{}, err
			}
			priorReworks := 0
			for _, prior := range history {
				if prior.ID == step.ID || prior.Status == "superseded" || !cycleStages[prior.StageKey] {
					continue
				}
				var previous wf.Result
				if json.Unmarshal(prior.Result, &previous) == nil && previous.Outcome == wf.Rework {
					priorReworks++
				}
			}
			if wf.ReworkEscalation(limit, priorReworks) {
				plan.Status = "awaiting_approval"
				escalated = true
			}
		}
	}
	status := "in_progress"
	if plan.Status == "awaiting_approval" {
		status = "in_review"
	}
	if plan.Status == "blocked" || plan.Status == "failed" {
		status = "blocked"
	}
	if _, err := q.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{WorkspaceID: instance.WorkspaceID, ID: step.IssueID, Status: status}); err != nil {
		return db.AgentTaskQueue{}, err
	}
	stage := release.Definition.Stages[step.StageKey]
	var post json.RawMessage
	var postErr error
	note := result.Notification
	if note == nil {
		// Results without explicit notification fields still deserve the same
		// readable card layout; fall back to the authoritative summary only when
		// it contains no internal implementation details.
		summary := workflowBoundText(result.Summary, 12000)
		if len(wf.NotificationDetailProblems("notification.summary", summary)) > 0 {
			summary = "本阶段已完成，详见交付文档。"
			if plan.Status == "blocked" || plan.Status == "failed" {
				summary = "当前阶段缺少继续条件，成果已保留。"
			}
			if plan.Status == "awaiting_approval" {
				summary = "当前阶段成果已提交，等待人工确认。"
			}
		}
		switch plan.Status {
		case "blocked", "failed":
			note = &wf.Notification{
				Summary:    "当前阶段需要人工处理，流程已暂停。",
				Highlights: []string{summary},
				Actions:    []string{"请在当前任务评论中说明卡点原因、补充缺失信息或给出处理决定。"},
				Next:       "补充信息或解除限制后继续推进。",
			}
		case "awaiting_approval":
			note = &wf.Notification{
				Summary:    "本阶段成果已提交，等待你确认。",
				Highlights: []string{summary},
				Actions:    []string{"请查看成果，并在当前任务评论中回复确认或提出修改意见。"},
				Next:       "确认后进入下一阶段",
			}
		default:
			note = &wf.Notification{Summary: "本阶段已完成。", Highlights: []string{summary}}
		}
	}
	stripSelfIssueQuestionSource(note, step.IssueID)
	event := wf.NotificationEventForResult(plan.Status, note)
	post, postErr = wf.StructuredNotificationPost(note, event, stage.Title, result.NotificationImages, result.PublishedDocuments...)
	if postErr != nil {
		return db.AgentTaskQueue{}, postErr
	}
	// The issue timeline is the durable work record. Render the same structured
	// notification into it so the comment carries the real outcome (conclusion,
	// per-fact highlights, decisions to confirm, next step) instead of only the
	// one-line summary. A nil-note legacy result falls back to the summary text.
	body := wf.NotificationCommentText(note, event, result.PublishedDocuments...)
	if strings.TrimSpace(body) == "" {
		body = workflowBoundText(result.Summary, 12000)
	}
	content := stage.Title + "\n\n" + body
	if escalated {
		content += "\n\n内部修订后仍有阻断问题，暂停自动往返；请确认修订方向后再继续。"
	}
	// Documents already listed in the 相关文档 section (n.Document plus action
	// receipts) must not be duplicated as raw artifact links below it.
	documentURLs := make(map[string]bool)
	if note != nil && note.Document != nil {
		if u := strings.TrimSpace(note.Document.URL); u != "" {
			documentURLs[u] = true
		}
	}
	for _, doc := range result.PublishedDocuments {
		if u := strings.TrimSpace(doc.URL); u != "" {
			documentURLs[u] = true
		}
	}
	for _, a := range result.Artifacts {
		if a.URL != "" {
			url := strings.TrimSpace(a.URL)
			if documentURLs[url] || (len(documentURLs) > 0 && step.StageKey == "test_case_design" && a.Kind == "test_cases") {
				continue
			}
			link := "\n\n[" + a.Kind + "](" + url + ")"
			if len(content)+len(link) > 18000 {
				content += "\n\n其余产物见工作流阶段记录。"
				break
			}
			content += link
		}
	}
	content = strings.TrimSpace(content)
	var imageInstallation pgtype.UUID
	if len(result.NotificationImages) > 0 {
		imageInstallation, _ = util.ParseUUID(result.NotificationImages[0].InstallationID)
	}
	var err error
	// A self-loop re-entry (needs_review / rework back into the same stage) is an
	// internal refinement, not a finished stage. Announcing it as "stage complete"
	// produces two notices for one stage once the agent submits again. Keep the
	// issue comment as the work record, but skip the user-facing notification.
	reentry := plan.Status == "ready" && plan.Next == step.StageKey
	notify := !reentry && (stage.Notify == nil || *stage.Notify || plan.Status == "awaiting_approval" || plan.Status == "blocked" || plan.Status == "failed")
	var prior *db.WorkflowNotification
	if notify {
		prior, err = s.findDuplicateWorkflowNotice(ctx, q, instance, step.ID, content)
		if err != nil {
			return db.AgentTaskQueue{}, err
		}
	}
	var sourceCommentID pgtype.UUID
	if prior != nil {
		// Same stage and identical notice: reuse the existing record instead of
		// posting another copy on the issue timeline and notifying again.
		sourceCommentID = prior.CommentID
	} else {
		comment, err := q.CreateComment(ctx, db.CreateCommentParams{ID: dbid.NewV7(), WorkspaceID: instance.WorkspaceID, IssueID: step.IssueID, AuthorType: "agent", AuthorID: step.AgentID, SourceTaskID: step.TaskID, Content: content, Type: "comment"})
		if err != nil {
			return db.AgentTaskQueue{}, err
		}
		sourceCommentID = comment.ID
	}
	step, err = q.UpdateWorkflowStepResult(ctx, db.UpdateWorkflowStepResultParams{WorkspaceID: instance.WorkspaceID, ID: step.ID, Status: plan.Status, Result: workflowJSON(result), ResultVersion: plan.Version, SourceCommentID: sourceCommentID})
	if err != nil {
		return db.AgentTaskQueue{}, err
	}
	if plan.Status == "awaiting_approval" {
		if step, err = s.applyStepDeadline(ctx, q, step, stage, "awaiting_approval"); err != nil {
			return db.AgentTaskQueue{}, err
		}
	}
	if notify && prior == nil {
		if _, err = q.CreateWorkflowNotification(ctx, db.CreateWorkflowNotificationParams{ID: dbid.NewV7(), WorkspaceID: instance.WorkspaceID, InstanceID: instance.ID, StepID: step.ID, IssueID: step.IssueID, AgentID: step.AgentID, TaskID: step.TaskID, CommentID: sourceCommentID, Content: content, Post: post, ImageInstallationID: imageInstallation}); err != nil {
			return db.AgentTaskQueue{}, err
		}
	}
	if plan.Status == "ready" {
		return s.advance(ctx, q, instance, step, release, plan.Next)
	}
	_, err = q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: instance.WorkspaceID, ID: instance.ID, Status: plan.Status, CurrentStepID: step.ID})
	return db.AgentTaskQueue{}, err
}

func (s *WorkflowService) findDuplicateWorkflowNotice(ctx context.Context, q *db.Queries, instance db.WorkflowInstance, stepID pgtype.UUID, content string) (*db.WorkflowNotification, error) {
	notices, err := q.ListWorkflowNotifications(ctx, db.ListWorkflowNotificationsParams{WorkspaceID: instance.WorkspaceID, InstanceID: instance.ID})
	if err != nil {
		return nil, err
	}
	return duplicateWorkflowNotice(notices, stepID, content), nil
}

func duplicateWorkflowNotice(notices []db.WorkflowNotification, stepID pgtype.UUID, content string) *db.WorkflowNotification {
	want := strings.TrimSpace(content)
	for i := range notices {
		notice := notices[i]
		if notice.StepID == stepID && strings.TrimSpace(notice.Content) == want {
			return &notice
		}
	}
	return nil
}

func (s *WorkflowService) advance(ctx context.Context, q *db.Queries, instance db.WorkflowInstance, step db.WorkflowStep, release wf.Release, next string) (db.AgentTaskQueue, error) {
	if next != "$done" {
		if _, err := s.stageAgent(ctx, q, instance, release, next); err != nil {
			if !errors.Is(err, ErrWorkflowConflict) && !errors.Is(err, ErrWorkflowForbidden) {
				return db.AgentTaskQueue{}, err
			}
			return db.AgentTaskQueue{}, s.blockTransition(ctx, q, instance, step, next, err)
		}
	}
	if _, err := q.UpdateWorkflowStepStatus(ctx, db.UpdateWorkflowStepStatusParams{WorkspaceID: instance.WorkspaceID, ID: step.ID, Status: "completed", ApprovalCommentID: step.ApprovalCommentID}); err != nil {
		return db.AgentTaskQueue{}, err
	}
	if next == "$done" {
		if _, err := q.LockWorkflowRootIssue(ctx, db.LockWorkflowRootIssueParams{WorkspaceID: instance.WorkspaceID, ID: instance.RootIssueID}); err != nil {
			return db.AgentTaskQueue{}, err
		}
		if _, err := q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: instance.WorkspaceID, ID: instance.ID, Status: "completed", CurrentStepID: step.ID}); err != nil {
			return db.AgentTaskQueue{}, err
		}
		if _, err := q.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{WorkspaceID: instance.WorkspaceID, ID: instance.IssueID, Status: "done"}); err != nil {
			return db.AgentTaskQueue{}, err
		}
		// Completing a requested partial scope also completes its parent, but
		// must not close a requirement with another unfinished delivery.
		peers, err := q.ListWorkflowInstancesForIssue(ctx, db.ListWorkflowInstancesForIssueParams{WorkspaceID: instance.WorkspaceID, IssueID: instance.RootIssueID})
		if err != nil {
			return db.AgentTaskQueue{}, err
		}
		unfinished := false
		for _, peer := range peers {
			if peer.ID != instance.ID && peer.Status != "completed" && peer.Status != "cancelled" {
				unfinished = true
			}
		}
		if !unfinished {
			if _, err := q.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{WorkspaceID: instance.WorkspaceID, ID: instance.RootIssueID, Status: "done"}); err != nil {
				return db.AgentTaskQueue{}, err
			}
		}
		return db.AgentTaskQueue{}, s.event(ctx, q, instance, step.ID, "completed", step.TaskID, step.ApprovalCommentID, map[string]any{})
	}
	if release.Definition.Stages[next].IssueScope == "root" && step.IssueID != instance.RootIssueID {
		if _, err := q.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{WorkspaceID: instance.WorkspaceID, ID: instance.IssueID, Status: "done"}); err != nil {
			return db.AgentTaskQueue{}, err
		}
	}
	_, task, err := s.enterStage(ctx, q, instance, release, next)
	return task, err
}

type WorkflowHumanResponse struct {
	StepID              pgtype.UUID `json:"step_id"`
	SourceCommentID     pgtype.UUID `json:"source_comment_id"`
	SourceChatMessageID pgtype.UUID `json:"source_chat_message_id,omitempty"`
	ExpectedVersion     string      `json:"expected_version"`
	Intent              string      `json:"intent"`
	TargetStage         string      `json:"target_stage,omitempty"`
}

// HumanResponse accepts an interpreted intent only after verifying its real member source.
func (s *WorkflowService) HumanResponse(ctx context.Context, workspaceID, instanceID, actorTaskID, actorUserID pgtype.UUID, p WorkflowHumanResponse) (WorkflowView, error) {
	if !slices.Contains([]string{"approve", "decline", "revise", "resume"}, p.Intent) {
		return WorkflowView{}, errors.New("intent must be approve, decline, revise or resume")
	}
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return WorkflowView{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	instance, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: workspaceID, ID: instanceID})
	if err != nil {
		return WorkflowView{}, err
	}
	step, err := q.GetWorkflowStep(ctx, db.GetWorkflowStepParams{WorkspaceID: workspaceID, ID: p.StepID})
	if err != nil {
		return WorkflowView{}, err
	}
	if step.InstanceID != instance.ID {
		return WorkflowView{}, ErrWorkflowForbidden
	}
	comment, err := loadWorkflowHumanSource(ctx, q, workspaceID, step.IssueID, p)
	if err != nil {
		return WorkflowView{}, err
	}
	if actorTaskID.Valid {
		task, err := q.GetAgentTaskInWorkspace(ctx, db.GetAgentTaskInWorkspaceParams{WorkspaceID: workspaceID, ID: actorTaskID})
		if err != nil || task.Status != "running" {
			return WorkflowView{}, ErrWorkflowForbidden
		}
		if p.SourceChatMessageID.Valid && task.ChatSessionID != comment.ChatSessionID {
			return WorkflowView{}, ErrWorkflowForbidden
		}
		if task.IssueID != step.IssueID || task.AgentID != step.AgentID {
			leader, err := s.resolveRole(ctx, q, workspaceID, instance.SquadID, "leader")
			if err != nil || task.AgentID != leader.ID {
				return WorkflowView{}, ErrWorkflowForbidden
			}
		}
	} else if comment.AuthorID != actorUserID {
		return WorkflowView{}, ErrWorkflowForbidden
	}
	priorEvents, err := q.ListWorkflowEvents(ctx, db.ListWorkflowEventsParams{WorkspaceID: workspaceID, InstanceID: instance.ID})
	if err != nil {
		return WorkflowView{}, err
	}
	for _, prior := range priorEvents {
		if prior.EventType == "human_response" && prior.StepID == step.ID && wf.EqualJSON(prior.Payload, workflowJSON(p)) {
			return workflowView(ctx, q, workspaceID, instance.ID)
		}
	}
	if p.SourceCommentID.Valid && step.Status == "completed" && p.Intent == "approve" && step.ApprovalCommentID == comment.ID && p.ExpectedVersion == step.ResultVersion {
		return workflowView(ctx, q, workspaceID, instance.ID)
	}
	if instance.CurrentStepID != step.ID || instance.Status == "cancelled" || instance.Status == "completed" {
		return WorkflowView{}, workflowConflict("reply targets an inactive step")
	}
	if p.ExpectedVersion != step.ResultVersion {
		return WorkflowView{}, workflowConflict("reply targets an outdated result version")
	}
	if comment.CreatedAt.Time.Before(step.CreatedAt.Time) {
		return WorkflowView{}, workflowConflict("reply predates this stage")
	}
	if p.Intent == "approve" && comment.ParentID.Valid {
		parent := comment.ParentID
		for depth := 0; parent.Valid && parent != step.SourceCommentID && depth < 100; depth++ {
			ancestor, err := q.GetCommentInWorkspace(ctx, db.GetCommentInWorkspaceParams{WorkspaceID: workspaceID, ID: parent})
			if err != nil || ancestor.IssueID != step.IssueID {
				return WorkflowView{}, workflowConflict("reply thread is unavailable")
			}
			parent = ancestor.ParentID
		}
		if parent != step.SourceCommentID {
			return WorkflowView{}, workflowConflict("reply belongs to a different approval thread")
		}
	}
	row, err := q.GetWorkflowRelease(ctx, db.GetWorkflowReleaseParams{WorkspaceID: workspaceID, ID: instance.ReleaseID})
	if err != nil {
		return WorkflowView{}, err
	}
	release, err := workflowRelease(row)
	if err != nil {
		return WorkflowView{}, err
	}
	var next db.AgentTaskQueue
	if p.Intent == "revise" {
		actions, actionErr := q.ListWorkflowActions(ctx, db.ListWorkflowActionsParams{WorkspaceID: workspaceID, StepID: step.ID})
		if actionErr != nil {
			return WorkflowView{}, actionErr
		}
		for _, action := range actions {
			var spec wf.Action
			if err := json.Unmarshal(action.Spec, &spec); err != nil {
				return WorkflowView{}, err
			}
			if action.Status == "running" || action.Status == "unknown" || (action.Status == "failed" && spec.External) {
				return WorkflowView{}, workflowConflict("publication is running or unresolved; preserve this revision request and reconcile the original action before replacing the stage")
			}
		}
	}
	if p.Intent == "resume" && step.Status == "revision_blocked" {
		events, eventErr := q.ListWorkflowEvents(ctx, db.ListWorkflowEventsParams{WorkspaceID: workspaceID, InstanceID: instance.ID})
		if eventErr != nil {
			return WorkflowView{}, eventErr
		}
		target := ""
		for _, event := range events {
			if event.StepID != step.ID || event.EventType != "revision_blocked" {
				continue
			}
			var payload struct {
				TargetStage string `json:"target_stage"`
			}
			if err := json.Unmarshal(event.Payload, &payload); err != nil {
				return WorkflowView{}, err
			}
			target = payload.TargetStage
			break
		}
		if target == "" || (p.TargetStage != "" && p.TargetStage != target) {
			return WorkflowView{}, workflowConflict("resume must preserve the pending revision target")
		}
		next, err = s.replaceStage(ctx, q, instance, step, release, target, comment.ID)
	} else if p.Intent == "resume" && step.Status == "dispatch_blocked" {
		if p.TargetStage != "" {
			return WorkflowView{}, workflowConflict("dispatch recovery cannot change the approved target")
		}
		var result wf.Result
		var options wf.Options
		if err = json.Unmarshal(step.Result, &result); err != nil {
			return WorkflowView{}, err
		}
		if err = json.Unmarshal(instance.Options, &options); err != nil {
			return WorkflowView{}, err
		}
		target, ok := release.Definition.Stages[step.StageKey].Next(result.Outcome, options)
		if !ok {
			return WorkflowView{}, workflowConflict("no valid transition")
		}
		next, err = s.advance(ctx, q, instance, step, release, target)
	} else if p.Intent == "resume" && instance.Status == "blocked" && len(step.SubmittedResult) > 0 {
		actions, actionErr := q.ListWorkflowActions(ctx, db.ListWorkflowActionsParams{WorkspaceID: workspaceID, StepID: step.ID})
		if actionErr != nil {
			return WorkflowView{}, actionErr
		}
		if len(actions) > 0 {
			if p.TargetStage != "" && p.TargetStage != step.StageKey {
				return WorkflowView{}, workflowConflict("action recovery cannot change the stage")
			}
			next, err = s.resumeActions(ctx, q, instance, step, release, actions)
		} else {
			next, err = s.replaceStage(ctx, q, instance, step, release, step.StageKey, comment.ID)
		}
	} else if p.Intent == "approve" || p.Intent == "decline" {
		if instance.Status != "awaiting_approval" || step.Status != "awaiting_approval" {
			return WorkflowView{}, workflowConflict("stage is not waiting for approval")
		}
		source, sourceErr := q.GetCommentInWorkspace(ctx, db.GetCommentInWorkspaceParams{WorkspaceID: workspaceID, ID: step.SourceCommentID})
		if sourceErr != nil {
			return WorkflowView{}, sourceErr
		}
		if !comment.CreatedAt.Time.After(source.CreatedAt.Time) {
			return WorkflowView{}, workflowConflict("approval predates the published result")
		}
		var result wf.Result
		var options wf.Options
		if err = json.Unmarshal(step.Result, &result); err != nil {
			return WorkflowView{}, err
		}
		if err = json.Unmarshal(instance.Options, &options); err != nil {
			return WorkflowView{}, err
		}
		target, ok := release.Definition.Stages[step.StageKey].Next(result.Outcome, options)
		if !ok {
			return WorkflowView{}, workflowConflict("no valid transition")
		}
		if p.Intent == "decline" {
			target = release.Definition.Stages[step.StageKey].DeclineNext
			if target == "" {
				return WorkflowView{}, workflowConflict("this approval has no decline path")
			}
		}
		step.ApprovalCommentID = comment.ID
		next, err = s.advance(ctx, q, instance, step, release, target)
	} else {
		if p.Intent == "resume" && !slices.Contains([]string{"blocked", "failed"}, instance.Status) {
			return WorkflowView{}, workflowConflict("resume does not replace a required approval")
		}
		target := p.TargetStage
		if target == "" {
			target = step.StageKey
		}
		history, hErr := q.ListWorkflowSteps(ctx, db.ListWorkflowStepsParams{WorkspaceID: workspaceID, InstanceID: instance.ID})
		if hErr != nil {
			return WorkflowView{}, hErr
		}
		visited := false
		for _, old := range history {
			if old.StageKey == target {
				visited = true
			}
		}
		if !visited {
			return WorkflowView{}, workflowConflict("a revision can return only to a previously entered stage")
		}
		if p.Intent == "revise" && step.Status == "running" && target == step.StageKey && len(step.SubmittedResult) == 0 {
			// Native comment steering already delivers the new instruction to
			// this run. Keep its task identity and record the durable source.
		} else {
			active, taskErr := q.GetAgentTask(ctx, step.TaskID)
			if taskErr != nil {
				return WorkflowView{}, taskErr
			}
			if slices.Contains([]string{"running", "dispatched"}, active.Status) {
				// Persist the request, then let native run completion release the
				// workspace before dispatching the replacement stage.
				if _, err = q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: workspaceID, ID: instance.ID, Status: "revision_pending", CurrentStepID: step.ID}); err != nil {
					return WorkflowView{}, err
				}
				p.TargetStage = target
				if err = s.event(ctx, q, instance, step.ID, "revision_pending", actorTaskID, comment.ID, p); err != nil {
					return WorkflowView{}, err
				}
			} else {
				next, err = s.replaceStage(ctx, q, instance, step, release, target, comment.ID)
			}
		}
	}
	if err != nil {
		return WorkflowView{}, err
	}
	if err = s.event(ctx, q, instance, step.ID, "human_response", actorTaskID, comment.ID, p); err != nil {
		return WorkflowView{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return WorkflowView{}, err
	}
	s.afterCommit(ctx, workspaceID, step.IssueID, next)
	return s.View(ctx, workspaceID, instance.ID)
}

func (s *WorkflowService) Cancel(ctx context.Context, workspaceID, instanceID, userID pgtype.UUID) (WorkflowView, error) {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return WorkflowView{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	instance, err := q.LockWorkflowInstance(ctx, db.LockWorkflowInstanceParams{WorkspaceID: workspaceID, ID: instanceID})
	if err != nil {
		return WorkflowView{}, err
	}
	if instance.Status == "cancelled" {
		if err = tx.Rollback(ctx); err != nil {
			return WorkflowView{}, err
		}
		if err = s.stopCurrentTask(ctx, workspaceID, instance.CurrentStepID, userID); err != nil {
			return WorkflowView{}, err
		}
		return s.View(ctx, workspaceID, instance.ID)
	}
	if instance.Status == "completed" {
		return WorkflowView{}, workflowConflict("delivery is already completed")
	}
	if _, err = q.UpdateWorkflowInstance(ctx, db.UpdateWorkflowInstanceParams{WorkspaceID: workspaceID, ID: instance.ID, Status: "cancelled", CurrentStepID: instance.CurrentStepID}); err != nil {
		return WorkflowView{}, err
	}
	if _, err = q.UpdateIssueStatus(ctx, db.UpdateIssueStatusParams{WorkspaceID: workspaceID, ID: instance.IssueID, Status: "cancelled"}); err != nil {
		return WorkflowView{}, err
	}
	if err = s.event(ctx, q, instance, instance.CurrentStepID, "cancelled", pgtype.UUID{}, pgtype.UUID{}, map[string]any{"user_id": util.UUIDToString(userID)}); err != nil {
		return WorkflowView{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return WorkflowView{}, err
	}
	s.afterCommit(ctx, workspaceID, instance.IssueID, db.AgentTaskQueue{})
	if err = s.stopCurrentTask(ctx, workspaceID, instance.CurrentStepID, userID); err != nil {
		return WorkflowView{}, err
	}
	return s.View(ctx, workspaceID, instance.ID)
}

func (s *WorkflowService) event(ctx context.Context, q *db.Queries, instance db.WorkflowInstance, stepID pgtype.UUID, kind string, taskID, commentID pgtype.UUID, payload any) error {
	_, err := q.CreateWorkflowEvent(ctx, db.CreateWorkflowEventParams{ID: dbid.NewV7(), WorkspaceID: instance.WorkspaceID, InstanceID: instance.ID, StepID: stepID, EventType: kind, SourceTaskID: taskID, SourceCommentID: commentID, Payload: workflowJSON(payload)})
	return err
}

func (s *WorkflowService) afterCommit(ctx context.Context, workspaceID, issueID pgtype.UUID, task db.AgentTaskQueue) {
	s.publishWorkflowIssue(ctx, workspaceID, issueID, protocol.EventIssueUpdated)
	if task.IssueID.Valid && task.IssueID != issueID {
		s.publishWorkflowIssue(ctx, workspaceID, task.IssueID, protocol.EventIssueUpdated)
	}
	if task.ID.Valid && s.Tasks != nil {
		s.Tasks.broadcastTaskEvent(ctx, protocol.EventTaskQueued, task)
		s.Tasks.NotifyTaskEnqueued(ctx, task)
	}
}

func (s *WorkflowService) publishWorkflowIssue(ctx context.Context, ws, id pgtype.UUID, event string) {
	if s.Bus == nil {
		return
	}
	issue, err := s.Queries.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{WorkspaceID: ws, ID: id})
	if err != nil {
		return
	}
	workspace, err := s.Queries.GetWorkspace(ctx, ws)
	if err != nil {
		return
	}
	s.Bus.Publish(events.Event{Type: event, WorkspaceID: util.UUIDToString(ws), ActorType: "system", Payload: map[string]any{"issue": IssueToMapResolved(ctx, s.Queries, issue, workspace.IssuePrefix)}})
}

// stripSelfIssueQuestionSource removes a question source that only points back
// to the issue carrying the notification. That adds no information for the
// reader and makes every confirmation notice carry a redundant "问题来源" line.
func stripSelfIssueQuestionSource(note *wf.Notification, issueID pgtype.UUID) {
	if note == nil || note.QuestionSource == nil || !issueID.Valid {
		return
	}
	if strings.Contains(strings.TrimSpace(note.QuestionSource.URL), util.UUIDToString(issueID)) {
		note.QuestionSource = nil
	}
}
