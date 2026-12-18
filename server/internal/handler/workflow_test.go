package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type workflowFixture struct {
	f                                   *testutil.Fixture
	ws, root, squad, planner, developer string
	bundle                              wf.Bundle
}

func TestWorkflowDeletionRequiresCancellationAndCleansOnlyItsRecords(t *testing.T) {
	f, other := newWorkflowFixture(t), newWorkflowFixture(t)
	f.publish(t)
	other.publish(t)
	v := f.start(t, "requirement")
	neighbor := other.start(t, "requirement")
	ctx, ws := context.Background(), parseUUID(f.ws)
	issue, err := testHandler.Queries.GetIssue(ctx, v.Instance.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	if testHandler.allowWorkflowIssueDelete(recorder, ctx, issue) || recorder.Code != http.StatusConflict {
		t.Fatal("active workflow deletion was allowed")
	}
	if _, err = testHandler.WorkflowService.Cancel(ctx, ws, v.Instance.ID, parseUUID(testUserID)); err != nil {
		t.Fatal(err)
	}
	if !testHandler.allowWorkflowIssueDelete(httptest.NewRecorder(), ctx, issue) {
		t.Fatal("cancelled workflow cannot be deleted")
	}
	if err = testHandler.Queries.DeleteWorkflowDataForIssue(ctx, db.DeleteWorkflowDataForIssueParams{WorkspaceID: ws, IssueID: parseUUID(f.root)}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"workflow_instance", "workflow_step", "workflow_event", "workflow_notification", "workflow_action"} {
		if f.f.Count(t, `SELECT count(*) FROM `+table+` WHERE workspace_id=$1`, ws) != 0 {
			t.Fatalf("orphan records in %s", table)
		}
	}
	issue, err = testHandler.Queries.GetIssue(ctx, issue.ID)
	if err != nil || strings.Contains(string(issue.Metadata), "workflow_instance_id") {
		t.Fatalf("surviving child has stale workflow metadata: %s %v", issue.Metadata, err)
	}
	if _, err = testHandler.WorkflowService.View(ctx, parseUUID(other.ws), neighbor.Instance.ID); err != nil {
		t.Fatal("another workspace was affected", err)
	}
	if err = testHandler.Queries.DeleteWorkspaceWorkflowData(ctx, ws); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"workflow_release", "workflow_workspace"} {
		if f.f.Count(t, `SELECT count(*) FROM `+table+` WHERE workspace_id=$1`, ws) != 0 {
			t.Fatalf("workspace cleanup left %s", table)
		}
	}
}

func TestWorkflowNotificationRetryDoesNotRepeatCommentsOrStages(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "requirement")
	step := v.Steps[0]
	f.running(t, step)
	s := *testHandler.WorkflowService
	s.Bus = events.New()
	emitted := 0
	s.Bus.Subscribe("comment:created", func(event events.Event) {
		payload := event.Payload.(map[string]any)
		if payload["workflow_owned"] != true {
			t.Error("missing ownership marker")
		}
		emitted++
	})
	ctx, ws := context.Background(), parseUUID(f.ws)
	v, err := s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess())
	if err != nil {
		t.Fatal(err)
	}
	commentID := v.Steps[0].SourceCommentID
	sent := 0
	for attempt := 0; attempt < 2; attempt++ {
		f.f.Exec(t, `UPDATE workflow_notification SET available_at=now() WHERE workspace_id=$1`, ws)
		found, err := s.DeliverNotification(ctx, func(ctx context.Context, n db.WorkflowNotification) error {
			sent++
			if n.CommentID != commentID {
				t.Error("notification did not reuse phase comment")
			}
			if sent == 1 {
				return errors.New("fake transport failure")
			}
			return nil
		})
		if err != nil || !found {
			t.Fatalf("notification failed: found=%v err=%v", found, err)
		}
	}
	v, err = s.View(ctx, ws, v.Instance.ID)
	if err != nil || v.Instance.Status != "awaiting_approval" || len(v.Steps) != 1 || len(v.Notifications) != 1 || v.Notifications[0].Status != "sent" || emitted != 1 {
		t.Fatalf("notification retry changed business state: %+v events=%d err=%v", v, emitted, err)
	}
	if f.f.Count(t, `SELECT count(*) FROM comment WHERE source_task_id=$1 AND author_type='agent'`, step.TaskID) != 1 {
		t.Fatal("duplicate comment")
	}
}

func TestWorkflowEntryStartIsAnnouncedOnlyOnce(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "development")
	step := v.Steps[0]
	f.running(t, step)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	c, err := s.ContextForTask(ctx, ws, step.TaskID, false)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.MarkEntryStarted(ctx, c, step.TaskID); err != nil {
			t.Fatal(err)
		}
	}
	v, err = s.View(ctx, ws, v.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Notifications) != 1 || v.Steps[0].SourceCommentID.Valid || len(v.Steps[0].Result) > 0 {
		t.Fatal("start became a result or duplicated")
	}
}

func TestWorkflowRevisionPreservesEvidenceAndRejectsOldApproval(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "requirement")
	old := v.Steps[0]
	f.running(t, old)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	v, err := s.Submit(ctx, ws, old.TaskID, old.ID, workflowSuccess())
	if err != nil {
		t.Fatal(err)
	}
	old = v.Steps[0]
	comment := f.f.Comment(t, util.UUIDToString(old.IssueID), "Revise the scope", testutil.Cols{"parent_id": old.SourceCommentID})
	p := service.WorkflowHumanResponse{StepID: old.ID, SourceCommentID: parseUUID(comment), ExpectedVersion: old.ResultVersion, Intent: "revise"}
	v, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), p)
	if err != nil || v.Instance.Status != "revision_pending" || len(v.Steps) != 1 {
		t.Fatalf("revision must wait for the previous native run: %+v %v", v, err)
	}
	f.f.Exec(t, `UPDATE agent_task_queue SET status='completed',completed_at=now() WHERE id=$1`, old.TaskID)
	if err = s.ReconcileTask(ctx, ws, old.TaskID); err != nil {
		t.Fatal(err)
	}
	v, err = s.View(ctx, ws, v.Instance.ID)
	if err != nil || len(v.Steps) != 2 || v.Steps[0].Status != "superseded" || v.Steps[0].ResultVersion != old.ResultVersion {
		t.Fatalf("revision lost history: %+v %v", v, err)
	}
	p.Intent = "approve"
	if _, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), p); err == nil {
		t.Fatal("old approval advanced revised work")
	}
	c, err := s.ContextForTask(ctx, ws, v.Steps[1].TaskID, false)
	if err != nil || len(c.Inputs) != 1 || c.Inputs[0].Version != old.ResultVersion {
		t.Fatalf("revision lost compact handoff: %+v %v", c, err)
	}
	if c.Inputs[0].Authoritative || len(c.HumanInputs) == 0 || c.HumanInputs[0].SourceCommentID != comment {
		t.Fatal("revision context must carry the human source and invalidate the prior evidence")
	}
}

func TestWorkflowEntryProposalChangesScopeBeforeApproval(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "development")
	step := v.Steps[0]
	f.running(t, step)
	result := workflowSuccess()
	result.Options = &wf.Options{"mode": "lightweight", "completion_target": "requirement"}
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	v, err := s.Submit(ctx, ws, step.TaskID, step.ID, result)
	if err != nil {
		t.Fatal(err)
	}
	var options wf.Options
	if err := json.Unmarshal(v.Instance.Options, &options); err != nil {
		t.Fatal(err)
	}
	if options["mode"] != (*result.Options)["mode"] || options["completion_target"] != (*result.Options)["completion_target"] || v.Instance.Status != "awaiting_approval" {
		t.Fatalf("proposal did not update scope: %+v", v.Instance)
	}
	step = v.Steps[0]
	comment := f.f.Comment(t, util.UUIDToString(step.IssueID), "Approve requirement-only delivery", testutil.Cols{"parent_id": step.SourceCommentID})
	v, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(comment), ExpectedVersion: step.ResultVersion, Intent: "approve"})
	if err != nil || v.Instance.Status != "completed" || len(v.Steps) != 1 {
		t.Fatalf("approved scope was exceeded: %+v %v", v, err)
	}
}

func TestWorkflowCannotUseCrossWorkspaceResourcesOrAgentCommentApproval(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "requirement")
	step := v.Steps[0]
	f.running(t, step)
	other := newWorkflowFixture(t)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	if _, err := s.Submit(ctx, parseUUID(other.ws), step.TaskID, step.ID, workflowSuccess()); err == nil {
		t.Fatal("cross-workspace result accepted")
	}
	v, err := s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess())
	if err != nil {
		t.Fatal(err)
	}
	step = v.Steps[0]
	fake := f.f.Comment(t, util.UUIDToString(step.IssueID), "Approved", testutil.Cols{"author_type": "agent", "author_id": f.planner, "parent_id": step.SourceCommentID})
	if _, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(fake), ExpectedVersion: step.ResultVersion, Intent: "approve"}); err == nil {
		t.Fatal("agent fabricated a human approval")
	}
}

func TestWorkflowNestedApprovalAndDispatchRecovery(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "development")
	step := v.Steps[0]
	f.running(t, step)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	v, err := s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess())
	if err != nil {
		t.Fatal(err)
	}
	step = v.Steps[0]
	question := f.f.Comment(t, util.UUIDToString(step.IssueID), "Question", testutil.Cols{"parent_id": step.SourceCommentID})
	approval := f.f.Comment(t, util.UUIDToString(step.IssueID), "Approved", testutil.Cols{"parent_id": question})
	f.f.Exec(t, `DELETE FROM squad_member WHERE squad_id=$1 AND role='developer'`, f.squad)
	p := service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(approval), ExpectedVersion: step.ResultVersion, Intent: "approve"}
	v, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), p)
	if err != nil || v.Instance.Status != "blocked" || v.Steps[0].Status != "dispatch_blocked" || v.Steps[0].ApprovalCommentID != parseUUID(approval) {
		t.Fatalf("approval lost on dispatch failure: %+v %v", v, err)
	}
	f.f.SquadMember(t, f.squad, "agent", f.developer, testutil.Cols{"role": "developer"})
	resume := f.f.Comment(t, util.UUIDToString(step.IssueID), "Resume", testutil.Cols{"parent_id": step.SourceCommentID})
	p.Intent = "resume"
	p.SourceCommentID = parseUUID(resume)
	v, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), p)
	if err != nil || v.Instance.Status != "running" || len(v.Steps) != 2 || v.Steps[1].StageKey != "develop" {
		t.Fatalf("resume repeated approved stage: %+v %v", v, err)
	}
	if v.Steps[0].ResultVersion != step.ResultVersion {
		t.Fatal("dispatch recovery changed evidence")
	}
}

func newWorkflowFixture(t *testing.T) workflowFixture {
	t.Helper()
	ws := dbfx.Workspace(t, "Workflow isolation", "wf-"+uuid.NewString())
	dbfx.Member(t, ws, testUserID, "owner")
	f := testutil.New(testPool, ws, testUserID)
	runtime := f.Runtime(t, "Workflow test runtime")
	planner := f.Agent(t, "Planner", runtime)
	developer := f.Agent(t, "Developer", runtime)
	squad := f.Squad(t, "Delivery", planner)
	f.SquadMember(t, squad, "agent", planner, testutil.Cols{"role": "planner"})
	f.SquadMember(t, squad, "agent", developer, testutil.Cols{"role": "developer"})
	root := f.Issue(t, "Root requirement")
	f.Exec(t, `UPDATE workspace SET issue_counter = 1 WHERE id = $1`, ws)
	for _, table := range []string{"workflow_workspace", "workflow_release", "workflow_instance", "workflow_step", "workflow_event", "workflow_notification", "workflow_action", "skill"} {
		f.Cleanup(t, `DELETE FROM `+table+` WHERE workspace_id = $1`, ws)
	}
	f.Cleanup(t, `DELETE FROM issue WHERE workspace_id = $1`, ws)
	f.Cleanup(t, `DELETE FROM agent_task_queue WHERE agent_id IN ($1, $2)`, planner, developer)
	return workflowFixture{f: f, ws: ws, root: root, squad: squad, planner: planner, developer: developer, bundle: wf.Bundle{YAML: `api_version: multica/v1
variables: {mode: [full, lightweight], completion_target: [requirement, solution, development, verified_delivery], frontend: [none, new_pages]}
defaults: {mode: full, completion_target: verified_delivery, frontend: none}
name: handler-test
version: 1.0.0
entry: requirement
roles: [planner, developer]
stages:
  requirement:
    title: Requirements
    role: planner
    skills: [skills/plan/SKILL.md]
    required_artifacts: [requirement]
    approval_outcomes: [completed]
    transitions:
      - outcome: completed
        when: {completion_target: requirement}
        next: $done
      - outcome: completed
        when: {completion_target: solution}
        next: develop
      - outcome: completed
        when: {completion_target: development}
        next: develop
      - outcome: completed
        when: {completion_target: verified_delivery}
        next: develop
  develop:
    title: Development
    role: developer
    skills: [skills/code/SKILL.md]
    transitions:
      - outcome: completed
        next: $done
`, Files: map[string]string{"skills/plan/SKILL.md": "Plan v1", "skills/code/SKILL.md": "Code v1"}}}
}

func (f workflowFixture) request(method string, body any) *http.Request {
	return testutil.WithHeaders(testutil.JSONRequest(method, "/", body), "X-Workspace-ID", f.ws, "X-User-ID", testUserID)
}

func (f workflowFixture) publish(t *testing.T) db.WorkflowRelease {
	t.Helper()
	var row db.WorkflowRelease
	testutil.Call(t, testHandler.PublishWorkflowRelease, f.request("POST", map[string]any{"yaml": f.bundle.YAML, "files": f.bundle.Files, "enable": true})).Want(201).JSON(&row)
	return row
}

func (f workflowFixture) start(t *testing.T, target string) service.WorkflowView {
	t.Helper()
	var view service.WorkflowView
	testutil.Call(t, testHandler.StartWorkflow, f.request("POST", map[string]any{"root_issue_id": f.root, "squad_id": f.squad, "title": "Delivery", "request_key": "one", "options": wf.Options{"mode": "full", "completion_target": target}})).Want(201).JSON(&view)
	return view
}

func (f workflowFixture) running(t *testing.T, step db.WorkflowStep) {
	t.Helper()
	f.f.Exec(t, `UPDATE agent_task_queue SET status = 'running', started_at = now() WHERE id = $1`, step.TaskID)
}

func workflowSuccess() wf.Result {
	return wf.Result{Outcome: wf.Completed, Summary: "Ready for review", Artifacts: []wf.Artifact{{Kind: "requirement", Path: "docs/requirement.md"}}}
}

func TestWorkflowPublicationIsImmutableAndWorkspaceScoped(t *testing.T) {
	f := newWorkflowFixture(t)
	first := f.publish(t)
	if f.publish(t).ID != first.ID {
		t.Fatal("identical publication duplicated release")
	}
	f.bundle.Files["skills/code/SKILL.md"] = "Changed"
	testutil.Call(t, testHandler.PublishWorkflowRelease, f.request("POST", map[string]any{"yaml": f.bundle.YAML, "files": f.bundle.Files})).Want(409)
	req := f.request("POST", map[string]any{"yaml": f.bundle.YAML, "files": f.bundle.Files})
	req.Header.Set("X-Actor-Source", "task_token")
	testutil.Call(t, testHandler.PublishWorkflowRelease, req).Want(403)
	other := newWorkflowFixture(t)
	if other.publish(t).ID == first.ID {
		t.Fatal("workspaces shared release IDs")
	}
}

func TestWorkflowApprovalVersionAndIdempotentSubmission(t *testing.T) {
	f := newWorkflowFixture(t)
	release := f.publish(t)
	view := f.start(t, "verified_delivery")
	if repeated := f.start(t, "verified_delivery"); repeated.Instance.ID != view.Instance.ID || len(repeated.Steps) != 1 {
		t.Fatal("start duplicated delivery")
	}
	step := view.Steps[0]
	f.running(t, step)
	result := workflowSuccess()
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := testHandler.WorkflowService.Submit(context.Background(), parseUUID(f.ws), step.TaskID, step.ID, result)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	view, err := testHandler.WorkflowService.View(context.Background(), parseUUID(f.ws), view.Instance.ID)
	if err != nil || view.Instance.Status != "awaiting_approval" || len(view.Steps) != 1 {
		t.Fatalf("gate skipped: %+v %v", view, err)
	}
	step = view.Steps[0]
	if count := f.f.Count(t, `SELECT count(*) FROM workflow_notification WHERE workspace_id=$1`, f.ws); count != 1 {
		t.Fatalf("duplicate notification: %d", count)
	}
	comment := f.f.Comment(t, util.UUIDToString(step.IssueID), "Approved", testutil.Cols{"parent_id": step.SourceCommentID})
	p := service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(comment), ExpectedVersion: "stale", Intent: "approve"}
	if _, err = testHandler.WorkflowService.HumanResponse(context.Background(), parseUUID(f.ws), view.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), p); err == nil {
		t.Fatal("stale version approved")
	}
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "version: 1.0.0", "version: 2.0.0", 1)
	f.bundle.Files["skills/code/SKILL.md"] = "Code v2"
	f.publish(t)
	p.ExpectedVersion = step.ResultVersion
	view, err = testHandler.WorkflowService.HumanResponse(context.Background(), parseUUID(f.ws), view.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), p)
	if err != nil || len(view.Steps) != 2 || view.Instance.Status != "running" {
		t.Fatalf("approval did not dispatch: %+v %v", view, err)
	}
	if view.Instance.ReleaseID != release.ID {
		t.Fatal("active delivery upgraded implicitly")
	}
	next := view.Steps[1]
	ctx, err := testHandler.WorkflowService.ContextForTask(context.Background(), parseUUID(f.ws), next.TaskID, true)
	if err != nil || ctx.Files["skills/code/SKILL.md"] != "Code v1" {
		t.Fatalf("bundle changed: %+v %v", ctx, err)
	}
	f.running(t, next)
	view, err = testHandler.WorkflowService.Submit(context.Background(), parseUUID(f.ws), next.TaskID, next.ID, wf.Result{Outcome: wf.Completed, Summary: "Implemented"})
	if err != nil || view.Instance.Status != "completed" {
		t.Fatalf("completion failed: %+v %v", view, err)
	}
}

func TestWorkflowFailedResultAndCancellation(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	view := f.start(t, "requirement")
	step := view.Steps[0]
	f.running(t, step)
	view, err := testHandler.WorkflowService.Submit(context.Background(), parseUUID(f.ws), step.TaskID, step.ID, wf.Result{Outcome: wf.Blocked, Summary: "Repository address is unavailable"})
	if err != nil || view.Instance.Status != "blocked" {
		t.Fatalf("failure requires success evidence: %+v %v", view, err)
	}
	view, err = testHandler.WorkflowService.Cancel(context.Background(), parseUUID(f.ws), view.Instance.ID, parseUUID(testUserID))
	if err != nil || view.Instance.Status != "cancelled" {
		t.Fatal(err)
	}
	if _, err = testHandler.Queries.GetIssueInWorkspace(context.Background(), db.GetIssueInWorkspaceParams{WorkspaceID: parseUUID(f.ws), ID: view.Instance.IssueID}); err != nil {
		t.Fatal("cancel deleted delivery", err)
	}
}

func TestWorkflowMissingRoleRollsBackStart(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	f.f.Exec(t, `DELETE FROM squad_member WHERE squad_id=$1 AND role='developer'`, f.squad)
	req := f.request("POST", map[string]any{"root_issue_id": f.root, "squad_id": f.squad, "title": "Delivery", "request_key": "one", "options": wf.Options{"mode": "full", "completion_target": "requirement"}})
	testutil.Call(t, testHandler.StartWorkflow, req).Want(409)
	if f.f.Count(t, `SELECT count(*) FROM workflow_instance WHERE workspace_id=$1`, f.ws) != 0 || f.f.Count(t, `SELECT count(*) FROM issue WHERE parent_issue_id=$1`, f.root) != 0 {
		t.Fatal("failed initialization leaked delivery")
	}
}

func TestWorkflowActionReceiptsGateApproval(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "    required_artifacts: [requirement]", "    actions:\n      - {name: verify, script: actions/verify.mjs, capability: node}\n    required_artifacts: [requirement]", 1)
	f.bundle.Files["actions/verify.mjs"] = "// test action"
	f.publish(t)
	view := f.start(t, "requirement")
	step := view.Steps[0]
	f.running(t, step)
	s := testHandler.WorkflowService
	ctx := context.Background()
	ws := parseUUID(f.ws)
	view, err := s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess())
	if err != nil || view.Instance.Status != "awaiting_actions" {
		t.Fatalf("%+v %v", view, err)
	}
	plan, err := s.ActionPlan(ctx, ws, step.TaskID)
	if err != nil || len(plan.Jobs) != 1 {
		t.Fatalf("%+v %v", plan, err)
	}
	id := parseUUID(plan.Jobs[0].ID)
	receipt := &wf.ActionReceipt{Status: "completed", Summary: "Files verified"}
	if _, err = s.Act(ctx, ws, step.TaskID, id, receipt); err == nil {
		t.Fatal("unclaimed receipt accepted")
	}
	if _, err = s.Act(ctx, ws, step.TaskID, id, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Act(ctx, ws, step.TaskID, id, nil); err == nil {
		t.Fatal("running action restarted")
	}
	if _, err = s.Act(ctx, ws, step.TaskID, id, receipt); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Act(ctx, ws, step.TaskID, id, receipt); err != nil {
		t.Fatal("receipt retry failed", err)
	}
	view, err = s.View(ctx, ws, view.Instance.ID)
	if err != nil || view.Instance.Status != "awaiting_approval" {
		t.Fatalf("%+v %v", view, err)
	}
	if f.f.Count(t, `SELECT count(*) FROM workflow_notification WHERE workspace_id=$1`, f.ws) != 1 {
		t.Fatal("action produced duplicate notifications")
	}
}

func TestWorkflowMissingResultHasOneSubmitOnlyRecovery(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "requirement")
	s := testHandler.WorkflowService
	ctx, ws := context.Background(), parseUUID(f.ws)
	step := v.Steps[0]
	f.f.Exec(t, `UPDATE agent_task_queue SET status='completed', completed_at=now() WHERE id=$1`, step.TaskID)
	for range 2 {
		if err := s.ReconcileTask(ctx, ws, step.TaskID); err != nil {
			t.Fatal(err)
		}
	}
	v, err := s.View(ctx, ws, v.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	recovery := v.Steps[0]
	if recovery.TaskID == step.TaskID || recovery.RecoveryCount != 1 || v.Instance.Status != "running" {
		t.Fatalf("missing bounded recovery: %+v", recovery)
	}
	f.f.Exec(t, `UPDATE agent_task_queue SET status='completed', completed_at=now() WHERE id=$1`, recovery.TaskID)
	for range 2 {
		if err := s.ReconcileTask(ctx, ws, recovery.TaskID); err != nil {
			t.Fatal(err)
		}
	}
	v, err = s.View(ctx, ws, v.Instance.ID)
	if err != nil || v.Instance.Status != "blocked" || len(v.Notifications) != 1 {
		t.Fatalf("terminal result lost/duplicated: %+v %v", v, err)
	}
	if len(v.Steps) != 1 || v.Steps[0].RecoveryCount != 1 {
		t.Fatal("recovery created another business stage")
	}
}

func TestWorkflowNativeRetryAdoptionDoesNotConsumeRecovery(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "requirement")
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	step := v.Steps[0]
	f.f.Exec(t, `UPDATE agent_task_queue SET status='failed' WHERE id=$1`, step.TaskID)
	agent, err := testHandler.Queries.GetAgent(ctx, parseUUID(f.planner))
	if err != nil {
		t.Fatal(err)
	}
	retry := f.f.Task(t, f.planner, testutil.Cols{"issue_id": step.IssueID, "retry_of_task_id": step.TaskID, "parent_task_id": step.TaskID, "runtime_id": agent.RuntimeID, "status": "running"})
	c, err := s.ContextForTask(ctx, ws, parseUUID(retry), true)
	if err != nil || c.Step.TaskID != parseUUID(retry) || c.Step.RecoveryCount != 0 {
		t.Fatalf("retry did not rebind: %+v %v", c, err)
	}
	v, err = s.Submit(ctx, ws, parseUUID(retry), step.ID, workflowSuccess())
	if err != nil || v.Instance.Status != "awaiting_approval" {
		t.Fatalf("retry submission rejected: %+v %v", v, err)
	}
	ordinary := f.f.Task(t, f.planner, testutil.Cols{"issue_id": step.IssueID, "runtime_id": agent.RuntimeID, "status": "running"})
	c, err = s.ContextForTask(ctx, ws, parseUUID(ordinary), true)
	if err != nil || c.Step.TaskID != parseUUID(retry) {
		t.Fatal("human reply replaced primary task", err)
	}
	if _, err = s.Submit(ctx, ws, parseUUID(ordinary), step.ID, workflowSuccess()); err == nil {
		t.Fatal("non-primary task submitted result")
	}
}

func TestWorkflowPublishedDocumentIsLinkedInApprovalPost(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "    required_artifacts: [requirement]", "    notify: true\n    actions:\n      - {name: publish_documents, script: actions/publish.mjs, capability: node, external: true}\n    required_artifacts: [requirement]", 1)
	f.bundle.Files["actions/publish.mjs"] = "// test action"
	f.publish(t)
	v := f.start(t, "requirement")
	step := v.Steps[0]
	f.running(t, step)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	result := workflowSuccess()
	result.Notification = &wf.Notification{Summary: "需求方案已准备好，请审核。", Highlights: []string{"已列明默认分页规则。", "已补充边界用例。"}, Questions: []wf.NotificationQuestion{{ID: "Q1", Text: "是否按该方案开发？", Impact: "决定默认分页行为。", Recommendation: "采用配置值，缺省时使用 20。"}}, QuestionSource: &wf.NotificationQuestionSource{Title: "原始需求", URL: "https://example.com/issues/73"}, Actions: []string{"请确认分页规则和用例是否符合预期。"}, Next: "确认后进入开发。"}
	if _, err := s.Submit(ctx, ws, step.TaskID, step.ID, result); err != nil {
		t.Fatal(err)
	}
	actions, err := s.ActionPlan(ctx, ws, step.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	id := parseUUID(actions.Jobs[0].ID)
	if _, err := s.Act(ctx, ws, step.TaskID, id, nil); err != nil {
		t.Fatal(err)
	}
	receipt := &wf.ActionReceipt{Status: "completed", Summary: "Published", Evidence: json.RawMessage(`{"artifacts":[{"kind":"requirement","path":"docs/requirement.md","title":"需求方案","url":"https://example.org/docs/verified"}]}`)}
	if _, err := s.Act(ctx, ws, step.TaskID, id, receipt); err != nil {
		t.Fatal(err)
	}
	v, err = s.View(ctx, ws, v.Instance.ID)
	if err != nil || v.Instance.Status != "awaiting_approval" || len(v.Notifications) != 1 {
		t.Fatalf("unexpected workflow state: %+v %v", v, err)
	}
	post := string(v.Notifications[0].Post)
	if strings.Count(post, "https://example.org/docs/verified") != 1 || !strings.Contains(post, "需求方案") {
		t.Fatalf("missing published document: %s", post)
	}
}

func TestWorkflowPublicDaemonMissingActionsBecomesVisibleBlock(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "    required_artifacts: [requirement]", "    notify: true\n    actions:\n      - {name: publish_documents, script: actions/publish.mjs, capability: node, external: true}\n    required_artifacts: [requirement]", 1)
	f.bundle.Files["actions/publish.mjs"] = "// test action"
	f.publish(t)
	v := f.start(t, "requirement")
	step := v.Steps[0]
	f.running(t, step)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	if _, err := s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess()); err != nil {
		t.Fatal(err)
	}
	actions, err := s.ActionPlan(ctx, ws, step.TaskID)
	if err != nil || len(actions.Jobs) != 1 {
		t.Fatalf("publication plan: %+v %v", actions, err)
	}
	if _, err = s.Act(ctx, ws, step.TaskID, parseUUID(actions.Jobs[0].ID), nil); err != nil {
		t.Fatal(err)
	}
	f.f.Exec(t, `UPDATE agent_task_queue SET status='completed',completed_at=now() WHERE id=$1`, step.TaskID)
	if err := s.ReconcileTask(ctx, ws, step.TaskID); err != nil {
		t.Fatal(err)
	}
	v, err = s.View(ctx, ws, v.Instance.ID)
	if err != nil || v.Instance.Status != "blocked" || len(v.Notifications) != 1 {
		t.Fatalf("missing capability was silent: %+v %v", v, err)
	}
	post := string(v.Notifications[0].Post)
	for _, want := range []string{"文档发布未成功", "再次尝试发布", "文档发布成功后，系统会发起本阶段的成果审批"} {
		if !strings.Contains(post, want) {
			t.Fatalf("missing %s: %s", want, post)
		}
	}
	original, _ := json.Marshal(workflowSuccess())
	if !wf.EqualJSON(v.Steps[0].SubmittedResult, original) {
		t.Fatal("original result was overwritten")
	}
}

func TestWorkflowNotificationValidationFailureRecoversWithMissingFields(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "verified_delivery")
	s := testHandler.WorkflowService
	ctx, ws := context.Background(), parseUUID(f.ws)
	step := v.Steps[0]
	f.running(t, step)

	// Approval is required for this target; submit a structured notification
	// that omits the mandatory highlights. The decision prompt (actions) is
	// filled by the engine, but work facts still come from the agent.
	bad := wf.Result{
		Outcome:      wf.Completed,
		Summary:      "Ready for review",
		Artifacts:    []wf.Artifact{{Kind: "requirement", Path: "docs/requirement.md"}},
		Notification: &wf.Notification{Summary: "方案已定", Next: "进入开发"},
	}
	if _, err := s.Submit(ctx, ws, step.TaskID, step.ID, bad); err == nil {
		t.Fatal("approval notification without work highlights must be rejected")
	}

	// A failed validation must not write the accepted result.
	v, err := s.View(ctx, ws, v.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Steps[0].Result) != 0 {
		t.Fatalf("failed validation must leave step.result empty: %s", v.Steps[0].Result)
	}

	// The missing-field event must survive the rolled-back Submit transaction.
	if got := f.f.Count(t, `SELECT count(*) FROM workflow_event WHERE step_id=$1 AND event_type='notification_validation_failed'`, step.ID); got != 1 {
		t.Fatalf("want one validation failure event, got %d", got)
	}
	var payload string
	f.f.QueryRow(t, `SELECT payload::text FROM workflow_event WHERE step_id=$1 AND event_type='notification_validation_failed'`, step.ID).Scan(&payload)
	if !strings.Contains(payload, "notification.highlights is required") {
		t.Fatalf("event missing field list: %s", payload)
	}

	// Original session ends; bounded recovery should inject the exact fields.
	f.f.Exec(t, `UPDATE agent_task_queue SET status='completed', completed_at=now() WHERE id=$1`, step.TaskID)
	if err := s.ReconcileTask(ctx, ws, step.TaskID); err != nil {
		t.Fatal(err)
	}
	v, err = s.View(ctx, ws, v.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	recovered := v.Steps[0]
	if recovered.TaskID == step.TaskID || recovered.RecoveryCount != 1 {
		t.Fatalf("no bounded recovery: %+v", recovered)
	}
	var note string
	f.f.QueryRow(t, `SELECT handoff_note FROM agent_task_queue WHERE id=$1`, recovered.TaskID).Scan(&note)
	if !strings.Contains(note, "notification.highlights is required") || !strings.Contains(note, "不要重做") {
		t.Fatalf("recovery note missing injected fields: %s", note)
	}
}

func TestWorkflowApprovalGateFillsPromptInsteadOfBlocking(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "    required_artifacts: [requirement]", "    notify: true\n    required_artifacts: [requirement]", 1)
	f.publish(t)
	v := f.start(t, "verified_delivery")
	step := v.Steps[0]
	f.running(t, step)
	s := testHandler.WorkflowService
	ctx, ws := context.Background(), parseUUID(f.ws)

	// The agent did the work and wrote a completion-shaped notification with
	// real facts but no approval prompt. This must stay a human gate, not a
	// false blocker.
	done := wf.Result{
		Outcome:   wf.Completed,
		Summary:   "需求分析已完成，形成可执行的验收标准与黑盒用例。",
		Artifacts: []wf.Artifact{{Kind: "requirement", Path: "docs/requirement.md"}},
		Notification: &wf.Notification{
			Summary:    "需求分析已完成。",
			Highlights: []string{"验收标准已明确", "黑盒用例已补齐"},
			Next:       "确认后进入方案设计",
		},
	}
	v, err := s.Submit(ctx, ws, step.TaskID, step.ID, done)
	if err != nil {
		t.Fatalf("approval gate with work facts must be accepted: %v", err)
	}
	if v.Instance.Status != "awaiting_approval" {
		t.Fatalf("status = %s, want awaiting_approval", v.Instance.Status)
	}
	if len(v.Notifications) != 1 {
		t.Fatalf("notifications = %d, want 1", len(v.Notifications))
	}
	post := string(v.Notifications[0].Post)
	for _, want := range []string{"等待人工确认", "｜", "验收标准已明确", "请确认本阶段成果是否符合预期", "确认后进入方案设计"} {
		if !strings.Contains(post, want) {
			t.Fatalf("post missing %s: %s", want, post)
		}
	}
	if strings.Contains(post, "当前阶段未能完成") || strings.Contains(post, "请核对本阶段已完成的工作") {
		t.Fatalf("approval gate rendered as blocker: %s", post)
	}
}

func TestWorkflowSelfLoopReentryDoesNotNotifyStageComplete(t *testing.T) {
	f := newWorkflowFixture(t)
	// requirement: notify on, needs_review/rework re-enter the same stage,
	// completed for the requirement target finishes the delivery.
	f.bundle.YAML = strings.Replace(f.bundle.YAML,
		"    required_artifacts: [requirement]\n    approval_outcomes: [completed]\n    transitions:",
		"    notify: true\n    required_artifacts: [requirement]\n    approval_outcomes: [completed]\n    transitions:\n      - {outcome: needs_review, next: requirement}\n      - {outcome: rework, next: requirement}",
		1)
	f.publish(t)
	v := f.start(t, "verified_delivery")
	step := v.Steps[0]
	f.running(t, step)
	s := testHandler.WorkflowService
	ctx, ws := context.Background(), parseUUID(f.ws)

	// First pass needs an internal re-review: the engine re-enters requirement.
	// This is not a finished stage, so no user-facing notice may be sent.
	revisit := wf.Result{
		Outcome: wf.NeedsReview,
		Summary: "文档已有补充，需要核对后再提交。",
		Notification: &wf.Notification{
			Summary:    "需求材料需要再核对。",
			Highlights: []string{"远端文档有新版本"},
			Next:       "核对后重新提交本阶段",
		},
	}
	v, err := s.Submit(ctx, ws, step.TaskID, step.ID, revisit)
	if err != nil {
		t.Fatalf("needs_review re-entry failed: %v", err)
	}
	if len(v.Steps) != 2 || v.Steps[1].StageKey != "requirement" {
		t.Fatalf("needs_review did not re-enter requirement: %+v", v)
	}
	if count := f.f.Count(t, `SELECT count(*) FROM workflow_notification WHERE workspace_id=$1`, f.ws); count != 0 {
		t.Fatalf("self-loop re-entry sent a stage-complete notice: %d", count)
	}

	// Second pass is the real completion. The stage requires approval, so
	// exactly one user-facing notice is emitted for the whole stage.
	reentry := v.Steps[1]
	f.running(t, reentry)
	done := wf.Result{
		Outcome:   wf.Completed,
		Summary:   "需求分析完成，形成验收标准与黑盒用例。",
		Artifacts: []wf.Artifact{{Kind: "requirement", Path: "docs/requirement.md"}},
		Notification: &wf.Notification{
			Summary:    "需求分析已完成。",
			Highlights: []string{"验收标准已明确"},
			Next:       "确认后进入方案设计",
		},
	}
	v, err = s.Submit(ctx, ws, reentry.TaskID, reentry.ID, done)
	if err != nil || v.Instance.Status != "awaiting_approval" {
		t.Fatalf("completion failed: %+v %v", v, err)
	}
	if count := f.f.Count(t, `SELECT count(*) FROM workflow_notification WHERE workspace_id=$1`, f.ws); count != 1 {
		t.Fatalf("want exactly one notice for the stage, got %d", count)
	}
}

func TestWorkflowCommentCarriesStructuredNotification(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "verified_delivery")
	step := v.Steps[0]
	f.running(t, step)
	ctx, ws := context.Background(), parseUUID(f.ws)

	result := wf.Result{
		Outcome:   wf.Completed,
		Summary:   "一句话结论：需求方案已完成。",
		Artifacts: []wf.Artifact{{Kind: "requirement", Path: "docs/requirement.md"}},
		Notification: &wf.Notification{
			Summary:    "需求方案已完成，等待确认。",
			Highlights: []string{"已明确默认分页值为 20。", "已补充非法值回退用例。"},
			Actions:    []string{"请确认分页规则是否符合预期。"},
			Next:       "确认通过后进入开发阶段。",
		},
	}
	v, err := testHandler.WorkflowService.Submit(ctx, ws, step.TaskID, step.ID, result)
	if err != nil {
		t.Fatal(err)
	}
	commentID := v.Steps[0].SourceCommentID
	var content string
	f.f.QueryRow(t, `SELECT content FROM comment WHERE id=$1`, util.UUIDToString(commentID)).Scan(&content)
	for _, want := range []string{
		"需求方案已完成，等待确认。",
		"【本阶段已完成】", "• 已明确默认分页值为 20。", "• 已补充非法值回退用例。",
		"【需要你确认】", "- 请确认分页规则是否符合预期。",
		"【确认后继续】", "确认通过后进入开发阶段。",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("comment content missing %q:\n%s", want, content)
		}
	}
	if strings.Contains(content, "一句话结论：需求方案已完成。") {
		t.Fatalf("comment still uses bare one-line summary instead of structured notification:\n%s", content)
	}
}

func TestWorkflowExampleRequiresApprovalAfterRework(t *testing.T) {
	f := newWorkflowFixture(t)
	bundle, err := wf.ReadBundle("../../../examples/workflows/issue-review")
	if err != nil {
		t.Fatal(err)
	}
	f.bundle = bundle
	f.f.Exec(t, `UPDATE squad_member SET role='leader' WHERE squad_id=$1 AND member_id=$2`, f.squad, f.developer)
	f.f.Exec(t, `UPDATE squad SET leader_id=$1 WHERE id=$2`, f.developer, f.squad)
	f.publish(t)
	var v service.WorkflowView
	testutil.Call(t, testHandler.StartWorkflow, f.request("POST", map[string]any{
		"root_issue_id": f.root, "squad_id": f.squad, "title": "Review a clear button", "request_key": "review",
	})).Want(201).JSON(&v)
	ctx, ws, s := context.Background(), parseUUID(f.ws), testHandler.WorkflowService
	if v.Instance.IssueID != parseUUID(f.root) {
		t.Fatal("example should use the original issue")
	}
	submit := func(key string, result wf.Result) {
		t.Helper()
		step := v.Steps[len(v.Steps)-1]
		if step.StageKey != key || v.Instance.Status != "running" {
			t.Fatalf("expected %s, got %s (%s)", key, step.StageKey, v.Instance.Status)
		}
		f.running(t, step)
		v, err = s.Submit(ctx, ws, step.TaskID, step.ID, result)
		if err != nil {
			t.Fatal(err)
		}
		f.f.Exec(t, `UPDATE agent_task_queue SET status='completed',completed_at=now() WHERE id=$1`, step.TaskID)
	}
	submit("draft", wf.Result{Outcome: wf.Completed, Summary: "Clear the text."})
	submit("review", wf.Result{Outcome: wf.Rework, Summary: "Describe the results after clearing.", Notification: &wf.Notification{
		Summary: "Results behavior is missing.", Highlights: []string{"Clearing the text is covered."}, Next: "Revise the draft.",
	}})
	submit("draft", wf.Result{Outcome: wf.Completed, Summary: "Clear the text and show all results."})
	submit("review", wf.Result{Outcome: wf.Completed, Summary: "Criteria ready.", Notification: &wf.Notification{
		Summary: "Review the clear button.", Highlights: []string{"Clearing the text shows all results."}, Actions: []string{"Approve or request changes."}, Next: "Approval completes review.",
	}})
	if v.Instance.Status != "awaiting_approval" || len(v.Steps) != 4 {
		t.Fatalf("expected approval after revision, got %s after %d steps", v.Instance.Status, len(v.Steps))
	}
	step := v.Steps[3]
	comment := f.f.Comment(t, f.root, "Approved", testutil.Cols{"parent_id": step.SourceCommentID})
	v, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), service.WorkflowHumanResponse{
		StepID: step.ID, SourceCommentID: parseUUID(comment), ExpectedVersion: step.ResultVersion, Intent: "approve",
	})
	if err != nil || v.Instance.Status != "completed" {
		t.Fatalf("approval returned %s, %v", v.Instance.Status, err)
	}
}
