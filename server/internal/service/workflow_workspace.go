package service

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// enableWorkspace switches the whole workspace. Never let an already running
// legacy task keep its old instructions across the initial cutover.
func (s *WorkflowService) enableWorkspace(ctx context.Context, q *db.Queries, ws, releaseID pgtype.UUID) (db.WorkflowWorkspace, workflowConfigurationChanges, error) {
	release, err := q.GetWorkflowRelease(ctx, db.GetWorkflowReleaseParams{WorkspaceID: ws, ID: releaseID})
	if err != nil {
		return db.WorkflowWorkspace{}, workflowConfigurationChanges{}, err
	}
	_, err = q.GetEnabledWorkflowRelease(ctx, ws)
	if errors.Is(err, pgx.ErrNoRows) {
		active, checkErr := q.HasWorkflowLegacyActiveTasks(ctx, ws)
		if checkErr != nil {
			return db.WorkflowWorkspace{}, workflowConfigurationChanges{}, checkErr
		}
		if active {
			return db.WorkflowWorkspace{}, workflowConfigurationChanges{}, workflowConflict("workspace has pending or running legacy tasks; finish or cancel them before enabling YAML workflows")
		}
	} else if err != nil {
		return db.WorkflowWorkspace{}, workflowConfigurationChanges{}, err
	}
	changes, err := s.syncWorkflowConfiguration(ctx, q, release)
	if err != nil {
		return db.WorkflowWorkspace{}, changes, err
	}
	row, err := q.EnableWorkflowRelease(ctx, db.EnableWorkflowReleaseParams{WorkspaceID: ws, ReleaseID: releaseID})
	return row, changes, err
}

func (s *WorkflowService) Enable(ctx context.Context, ws, releaseID pgtype.UUID) (db.WorkflowWorkspace, error) {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return db.WorkflowWorkspace{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	if _, err = q.LockWorkflowWorkspace(ctx, ws); err != nil {
		return db.WorkflowWorkspace{}, err
	}
	row, changes, err := s.enableWorkspace(ctx, q, ws, releaseID)
	if err != nil {
		return row, err
	}
	if err = tx.Commit(ctx); err != nil {
		return row, err
	}
	s.publishWorkflowConfiguration(ws, changes)
	return row, nil
}

// ValidateAssignee gives normal create/assignment endpoints a visible error
// before persisting an assignment that cannot enter the workspace workflow.
func (s *WorkflowService) ValidateAssignee(ctx context.Context, ws pgtype.UUID, kind string, id, userID pgtype.UUID) error {
	if kind != "agent" && kind != "squad" {
		return nil
	}
	row, err := s.Queries.GetEnabledWorkflowRelease(ctx, ws)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	squadID := id
	if kind == "agent" {
		squads, queryErr := s.Queries.ListWorkflowSquadsForAgent(ctx, db.ListWorkflowSquadsForAgentParams{WorkspaceID: ws, MemberID: id})
		if queryErr != nil {
			return queryErr
		}
		if len(squads) != 1 {
			return workflowConflict("YAML delivery requires one unambiguous squad; assign the requirement to the intended squad")
		}
		squadID = squads[0].ID
	}
	release, err := workflowRelease(row)
	if err != nil {
		return err
	}
	for _, role := range release.Definition.Roles {
		agent, err := s.resolveRole(ctx, s.Queries, ws, squadID, role)
		if err != nil {
			return err
		}
		if s.CanInvoke != nil && !s.CanInvoke(ctx, agent, userID) {
			return ErrWorkflowForbidden
		}
	}
	return nil
}

// DispatchAssignment is shared by web/API issue assignment and squad dispatch.
// Returning handled=false is permitted only for an unconfigured workspace or
// an existing managed delivery's native comment/steer task.
func (s *WorkflowService) DispatchAssignment(ctx context.Context, issue db.Issue, agentID, squadID, commentID, actorID pgtype.UUID) (task db.AgentTaskQueue, handled bool, err error) {
	row, err := s.Queries.GetEnabledWorkflowRelease(ctx, issue.WorkspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return task, false, nil
	}
	if err != nil {
		return task, true, err
	}
	instances, err := s.Queries.ListWorkflowInstancesForIssue(ctx, db.ListWorkflowInstancesForIssueParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID})
	if err != nil {
		return task, true, err
	}
	if len(instances) > 0 {
		if commentID.Valid {
			return task, false, nil
		}
		if len(instances) != 1 {
			return task, true, workflowConflict("multiple deliveries exist; reply to the intended stage comment")
		}
		step, loadErr := s.Queries.GetWorkflowStep(ctx, db.GetWorkflowStepParams{WorkspaceID: issue.WorkspaceID, ID: instances[0].CurrentStepID})
		if loadErr != nil {
			return task, true, loadErr
		}
		task, err = s.Queries.GetAgentTaskInWorkspace(ctx, db.GetAgentTaskInWorkspaceParams{WorkspaceID: issue.WorkspaceID, ID: step.TaskID})
		return task, true, err
	}
	if commentID.Valid {
		return task, true, workflowConflict("this workspace uses YAML workflows; assign the requirement to a squad to start a new delivery instead of resuming a legacy run")
	}
	if !squadID.Valid && issue.AssigneeType.String == "squad" {
		squadID = issue.AssigneeID
	}
	if !squadID.Valid && agentID.Valid {
		squads, queryErr := s.Queries.ListWorkflowSquadsForAgent(ctx, db.ListWorkflowSquadsForAgentParams{WorkspaceID: issue.WorkspaceID, MemberID: agentID})
		if queryErr != nil {
			return task, true, queryErr
		}
		if len(squads) == 1 {
			squadID = squads[0].ID
		}
	}
	if !squadID.Valid {
		return task, true, workflowConflict("YAML delivery requires one unambiguous squad; assign the requirement to the intended squad")
	}
	if !actorID.Valid {
		actorID = workflowActorForIssue(ctx, s.Queries, issue)
	}
	if !actorID.Valid {
		return task, true, ErrWorkflowForbidden
	}
	release, err := workflowRelease(row)
	if err != nil {
		return task, true, err
	}
	options := release.Definition.EntryOptions()
	view, err := s.Start(ctx, issue.WorkspaceID, actorID, WorkflowStartParams{
		RootIssueID: issue.ID, SquadID: squadID, Title: workflowBoundText("任务："+issue.Title, 500),
		RequestKey: "assignment:" + util.UUIDToString(issue.ID), Options: options,
	})
	if err != nil {
		return task, true, err
	}
	step := view.Steps[0]
	task, err = s.Queries.GetAgentTaskInWorkspace(ctx, db.GetAgentTaskInWorkspaceParams{WorkspaceID: issue.WorkspaceID, ID: step.TaskID})
	return task, true, err
}

// Follow the native human attribution chain, but never interpret an agent UUID
// as a human or borrow the origin task of another workspace/creating agent.
func workflowActorForIssue(ctx context.Context, q *db.Queries, issue db.Issue) pgtype.UUID {
	if issue.CreatorType == "member" {
		return issue.CreatorID
	}
	if issue.CreatorType != "agent" || !issue.OriginID.Valid ||
		(issue.OriginType.String != "agent_create" && issue.OriginType.String != "quick_create") {
		return pgtype.UUID{}
	}
	task, err := q.GetAgentTaskInWorkspace(ctx, db.GetAgentTaskInWorkspaceParams{WorkspaceID: issue.WorkspaceID, ID: issue.OriginID})
	if err != nil || task.AgentID != issue.CreatorID {
		return pgtype.UUID{}
	}
	return (&TaskService{Queries: q}).OriginatorForIssueTask(ctx, issue, pgtype.UUID{})
}

// WorkspaceIntakeInstructions replaces legacy orchestration for non-stage
// conversations in an enabled workspace. Ordinary chat remains ordinary chat.
const WorkspaceIntakeInstructions = "普通聊天直接回复。用户要求记录任务时，使用任务接口创建并分配目标小队，避免重复启动或自行派发后续阶段。处理已有流程的用户意见时，使用 multica workflow list/get 查询当前阶段，再用 multica workflow human-response 登记真实用户消息、审阅版本和意见。缺少必要配置或工具时，说明具体问题。"

// AssignmentCommitted is used by native issue write transactions. No runtime
// wakeup or child publication occurs until their outer transaction commits.
func (s *WorkflowService) AssignmentCommitted(ctx context.Context, ws pgtype.UUID, task db.AgentTaskQueue) {
	if !task.ID.Valid {
		return
	}
	s.publishWorkflowIssue(ctx, ws, task.IssueID, "issue:created")
	s.afterCommit(ctx, ws, task.IssueID, task)
}
