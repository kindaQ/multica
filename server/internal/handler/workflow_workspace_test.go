package handler

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestWorkflowWorkspaceNormalCreateUsesOnlyYAML(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "defaults: {mode: full, completion_target: verified_delivery, frontend: none}", "defaults: {mode: lightweight, completion_target: requirement, frontend: none}", 1)
	f.publish(t)
	var root IssueResponse
	testutil.Call(t, testHandler.CreateIssue, f.request("POST", map[string]any{"title": "Page requirement", "assignee_type": "squad", "assignee_id": f.squad})).Want(201).JSON(&root)
	ctx, ws := context.Background(), parseUUID(f.ws)
	rows, err := testHandler.Queries.ListWorkflowInstancesForIssue(ctx, db.ListWorkflowInstancesForIssueParams{WorkspaceID: ws, IssueID: parseUUID(root.ID)})
	if err != nil || len(rows) != 1 {
		t.Fatalf("normal create did not enter YAML: %v %v", rows, err)
	}
	if f.f.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id=$1`, root.ID) != 0 {
		t.Fatal("legacy leader task was also created")
	}
	v, err := testHandler.WorkflowService.View(ctx, ws, rows[0].ID)
	if err != nil || len(v.Steps) != 1 || v.Steps[0].StageKey != "requirement" || !strings.Contains(string(v.Instance.Options), "lightweight") {
		t.Fatalf("wrong YAML entry/defaults: %+v %v", v, err)
	}
	issue, err := testHandler.Queries.GetIssue(ctx, parseUUID(root.ID))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = testHandler.TaskService.EnqueueTaskForSquadLeaderWithHandoff(ctx, issue, parseUUID(f.planner), parseUUID(f.squad), "", parseUUID(testUserID)); err != nil {
			t.Fatal(err)
		}
	}
	if f.f.Count(t, `SELECT count(*) FROM workflow_instance WHERE workspace_id=$1`, ws) != 1 || f.f.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id=$1`, root.ID) != 0 {
		t.Fatal("repeated assignment started another flow")
	}
}

func TestWorkflowWorkspaceWithoutYAMLPreservesLegacyCreate(t *testing.T) {
	f := newWorkflowFixture(t)
	var root IssueResponse
	testutil.Call(t, testHandler.CreateIssue, f.request("POST", map[string]any{"title": "Old workflow", "assignee_type": "squad", "assignee_id": f.squad})).Want(201).JSON(&root)
	if f.f.Count(t, `SELECT count(*) FROM workflow_instance WHERE workspace_id=$1`, f.ws) != 0 {
		t.Fatal("unconfigured workspace was migrated")
	}
	if f.f.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id=$1 AND agent_id=$2`, root.ID, f.planner) != 1 {
		t.Fatal("old leader dispatch was changed")
	}
}

func TestWorkflowWorkspaceCutoverRefusesOutstandingLegacyRuns(t *testing.T) {
	f := newWorkflowFixture(t)
	agent, loadErr := testHandler.Queries.GetAgent(context.Background(), parseUUID(f.planner))
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	taskID := f.f.Task(t, f.planner, testutil.Cols{"issue_id": f.root, "status": "running", "runtime_id": agent.RuntimeID})
	_, err := testHandler.WorkflowService.Publish(context.Background(), parseUUID(f.ws), parseUUID(testUserID), f.bundle, true)
	if err == nil || !strings.Contains(err.Error(), "legacy tasks") {
		t.Fatalf("cutover ignored running task: %v", err)
	}
	if f.f.Count(t, `SELECT count(*) FROM workflow_workspace WHERE workspace_id=$1`, f.ws) != 0 {
		t.Fatal("failed initialization enabled YAML")
	}
	row, err := testHandler.WorkflowService.Publish(context.Background(), parseUUID(f.ws), parseUUID(testUserID), f.bundle, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = testHandler.WorkflowService.Enable(context.Background(), parseUUID(f.ws), row.ID); err == nil {
		t.Fatal("separate enable API bypassed legacy-run check")
	}
	f.f.Exec(t, `UPDATE agent_task_queue SET status='completed' WHERE id=$1`, taskID)
	f.publish(t)
}

func TestWorkflowWorkspaceAssignmentStartsDraftThroughNormalEndpoint(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	var issue IssueResponse
	req := withURLParam(f.request("PATCH", map[string]any{"assignee_type": "squad", "assignee_id": f.squad}), "id", f.root)
	testutil.Call(t, testHandler.UpdateIssue, req).Want(200).JSON(&issue)
	if f.f.Count(t, `SELECT count(*) FROM workflow_instance WHERE workspace_id=$1 AND root_issue_id=$2`, f.ws, f.root) != 1 {
		t.Fatal("assignment did not start YAML delivery")
	}
	if f.f.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id=$1`, f.root) != 0 {
		t.Fatal("assignment created legacy leader run")
	}
}

func TestWorkflowWorkspaceMissingRoleRejectsCreateInsteadOfFallingBack(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	f.f.Exec(t, `DELETE FROM squad_member WHERE squad_id=$1 AND role='developer'`, f.squad)
	testutil.Call(t, testHandler.CreateIssue, f.request("POST", map[string]any{"title": "Misconfigured flow", "assignee_type": "squad", "assignee_id": f.squad})).Want(409)
	if f.f.Count(t, `SELECT count(*) FROM issue WHERE workspace_id=$1 AND title='Misconfigured flow'`, f.ws) != 0 {
		t.Fatal("unrunnable assignment was silently saved")
	}
	if f.f.Count(t, `SELECT count(*) FROM workflow_instance WHERE workspace_id=$1`, f.ws) != 0 {
		t.Fatal("partial delivery survived failed entry")
	}
}

func TestWorkflowWorkspaceClaimDoesNotLoadLegacySkills(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	ctx, ws := context.Background(), parseUUID(f.ws)
	data := TaskAgentData{Instructions: "legacy lifecycle rules", Skills: []service.AgentSkillData{{Name: "legacy-flow"}}}
	if enabled, err := testHandler.applyWorkspaceWorkflowEntry(ctx, ws, db.AgentTaskQueue{}, &data); err != nil || !enabled || data.Instructions != service.WorkspaceIntakeInstructions {
		t.Fatalf("chat kept legacy entry: %+v %v", data, err)
	}
	for _, skill := range data.Skills {
		if skill.Name == "legacy-flow" {
			t.Fatal("legacy skill survived")
		}
	}
	if _, err := testHandler.applyWorkspaceWorkflowEntry(ctx, ws, db.AgentTaskQueue{IssueID: parseUUID(f.root)}, &data); err == nil {
		t.Fatal("unmanaged old issue can still execute legacy workflow")
	}
	other := newWorkflowFixture(t)
	data.Instructions = "unchanged"
	if enabled, err := testHandler.applyWorkspaceWorkflowEntry(ctx, parseUUID(other.ws), db.AgentTaskQueue{IssueID: parseUUID(other.root)}, &data); err != nil || enabled || data.Instructions != "unchanged" {
		t.Fatal("unconfigured workspace changed", err)
	}
	_, handled, err := testHandler.WorkflowService.DispatchAssignment(ctx, db.Issue{ID: parseUUID(f.root), WorkspaceID: ws}, pgtype.UUID{}, pgtype.UUID{}, pgtype.UUID{}, parseUUID(testUserID))
	if err == nil || !handled {
		t.Fatal("invalid YAML configuration fell back to legacy")
	}
}

func TestWorkflowWorkspaceEntryFailureRollsBackNormalWrites(t *testing.T) {
	for _, operation := range []string{"create", "assign"} {
		t.Run(operation, func(t *testing.T) {
			f := newWorkflowFixture(t)
			f.publish(t)
			original := testHandler.WorkflowService.CanInvoke
			t.Cleanup(func() { testHandler.WorkflowService.CanInvoke = original })
			checks := 0
			testHandler.WorkflowService.CanInvoke = func(context.Context, db.Agent, pgtype.UUID) bool { checks++; return checks <= 2 }
			if operation == "create" {
				testutil.Call(t, testHandler.CreateIssue, f.request("POST", map[string]any{"title": "Atomic failure", "assignee_type": "squad", "assignee_id": f.squad})).Want(403)
				if f.f.Count(t, `SELECT count(*) FROM issue WHERE workspace_id=$1 AND title='Atomic failure'`, f.ws) != 0 {
					t.Fatal("failed start retained main issue")
				}
			} else {
				request := withURLParam(f.request("PATCH", map[string]any{"assignee_type": "squad", "assignee_id": f.squad}), "id", f.root)
				testutil.Call(t, testHandler.UpdateIssue, request).Want(403)
				issue, err := testHandler.Queries.GetIssue(context.Background(), parseUUID(f.root))
				if err != nil || issue.AssigneeID.Valid {
					t.Fatalf("failed start retained assignment: %+v %v", issue, err)
				}
			}
			if checks <= 2 {
				t.Fatal("did not reach post-preflight failure")
			}
			if f.f.Count(t, `SELECT count(*) FROM workflow_instance WHERE workspace_id=$1`, f.ws) != 0 {
				t.Fatal("partial child survived transaction rollback")
			}
		})
	}
}

func TestWorkflowWorkspaceIntakeKeepsPublishedTeamContext(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML += "context_file: context/team.md\n"
	f.bundle.Files["context/team.md"] = "Team knowledge repository and intake facts."
	f.publish(t)
	data := TaskAgentData{Instructions: "old lifecycle"}
	if _, err := testHandler.applyWorkspaceWorkflowEntry(context.Background(), parseUUID(f.ws), db.AgentTaskQueue{}, &data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(data.Instructions, "Team knowledge repository") || strings.Contains(data.Instructions, "old lifecycle") {
		t.Fatal("intake context was lost or legacy dispatch survived")
	}
}

func TestWorkflowAgentCreatedRequirementKeepsNativeHumanAttribution(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	agent, loadErr := testHandler.Queries.GetAgent(context.Background(), parseUUID(f.planner))
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	source := f.f.Task(t, f.planner, testutil.Cols{"originator_user_id": testUserID, "accountable_user_id": testUserID, "status": "running", "runtime_id": agent.RuntimeID})
	original := testHandler.WorkflowService.CanInvoke
	t.Cleanup(func() { testHandler.WorkflowService.CanInvoke = original })
	testHandler.WorkflowService.CanInvoke = func(_ context.Context, _ db.Agent, user pgtype.UUID) bool { return user == parseUUID(testUserID) }
	ctx, ws := context.Background(), parseUUID(f.ws)
	created, err := testHandler.IssueService.Create(ctx, service.IssueCreateParams{WorkspaceID: ws, Title: "Created by intake agent", Status: "todo", Priority: "none", CreatorType: "agent", CreatorID: parseUUID(f.planner), OriginType: pgtype.Text{String: "agent_create", Valid: true}, OriginID: parseUUID(source), AssigneeType: pgtype.Text{String: "squad", Valid: true}, AssigneeID: parseUUID(f.squad)}, service.IssueCreateOpts{})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := testHandler.Queries.ListWorkflowInstancesForIssue(ctx, db.ListWorkflowInstancesForIssueParams{WorkspaceID: ws, IssueID: created.Issue.ID})
	if err != nil || len(rows) != 1 || rows[0].CreatedBy != parseUUID(testUserID) {
		t.Fatalf("agent UUID was used as the authorizing human: %+v %v", rows, err)
	}
}

func TestWorkflowChannelMediaDefersAndPromotesTheActualEntryTask(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	ctx, ws := context.Background(), parseUUID(f.ws)
	created, err := testHandler.IssueService.Create(ctx, service.IssueCreateParams{WorkspaceID: ws, Title: "Channel with media", Status: "todo", Priority: "none", CreatorType: "member", CreatorID: parseUUID(testUserID), AssigneeType: pgtype.Text{String: "agent", Valid: true}, AssigneeID: parseUUID(f.planner)}, service.IssueCreateOpts{AssignedAgentRunFireAt: time.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	task, err := testHandler.Queries.GetAgentTask(ctx, created.AssignedTaskID)
	if err != nil || task.Status != "deferred" || task.IssueID == created.Issue.ID {
		t.Fatalf("wrong deferred task: %+v %v", task, err)
	}
	if err = testHandler.TaskService.PromoteDeferredChannelIssueTask(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	task, err = testHandler.Queries.GetAgentTask(ctx, task.ID)
	if err != nil || task.Status != "queued" || task.FireAt.Valid {
		t.Fatalf("entry not promoted: %+v %v", task, err)
	}
	if f.f.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id=$1`, created.Issue.ID) != 0 {
		t.Fatal("channel created a parallel legacy leader run")
	}
}

func TestWorkflowAuxiliaryClaimPreservesPinnedHelperRole(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "entry: requirement", "auxiliary_roles: {helper: roles/helper.md}\nentry: requirement", 1)
	f.bundle.Files["roles/helper.md"] = "Execute the delegated support task and record its result."
	f.publish(t)
	v := f.start(t, "requirement")
	planner, err := testHandler.Queries.GetAgent(context.Background(), parseUUID(f.planner))
	if err != nil {
		t.Fatal(err)
	}
	helper := f.f.Agent(t, "Helper", uuidToString(planner.RuntimeID))
	f.f.SquadMember(t, f.squad, "agent", helper, testutil.Cols{"role": "helper"})
	data := TaskAgentData{Instructions: "Old instructions"}
	enabled, err := testHandler.applyWorkspaceWorkflowEntry(context.Background(), parseUUID(f.ws), db.AgentTaskQueue{IssueID: v.Instance.IssueID, AgentID: parseUUID(helper)}, &data)
	if err != nil || !enabled || !strings.Contains(data.Instructions, "delegated support") || strings.Contains(data.Instructions, service.WorkspaceIntakeInstructions) {
		t.Fatal(data.Instructions, err)
	}
	after, err := testHandler.WorkflowService.View(context.Background(), parseUUID(f.ws), v.Instance.ID)
	if err != nil || after.Instance.CurrentStepID != v.Instance.CurrentStepID || len(after.Steps) != 1 {
		t.Fatal("auxiliary claim changed main stage", err)
	}
}

func TestWorkflowStageClaimOmitsIndependentDeliveryTools(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "requirement")
	ctx := context.Background()
	agent, err := testHandler.Queries.GetAgent(ctx, v.Steps[0].AgentID)
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := testHandler.Queries.GetAgentRuntime(ctx, agent.RuntimeID)
	if err != nil {
		t.Fatal(err)
	}
	task, err := testHandler.Queries.GetAgentTask(ctx, v.Steps[0].TaskID)
	if err != nil {
		t.Fatal(err)
	}
	response, _, _, _, _, failure := testHandler.buildClaimedTaskResponse(f.request("POST", nil), &task, runtime, uuidToString(runtime.ID), f.ws)
	if failure != nil || !response.ManagedWorkflow || response.Agent == nil {
		t.Fatalf("managed claim failed: %+v", failure)
	}
	for _, operation := range []string{"MULTICA_WORKFLOW_RESULT_FILE", "multica workflow submit", "Daemon", "Server", "legacy"} {
		if strings.Contains(response.Agent.Instructions, operation) {
			t.Errorf("stage instructions include unrelated operation %q", operation)
		}
	}
	for _, protocol := range []string{"JSON", "workflow-stage"} {
		if !strings.Contains(response.Agent.Instructions, protocol) {
			t.Errorf("stage instructions omit result protocol %q", protocol)
		}
	}
}
