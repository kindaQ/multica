package handler

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	"strings"
	"testing"
)

func TestWorkflowActionRecoveryKeepsIdentityAndUnknownFence(t *testing.T) {
	for _, status := range []string{"missing_capability", "unknown"} {
		t.Run(status, func(t *testing.T) {
			f := newWorkflowFixture(t)
			f.bundle.YAML = strings.Replace(f.bundle.YAML, "    required_artifacts: [requirement]", "    actions:\n      - {name: publish, script: actions/publish.mjs, capability: node, external: true}\n    required_artifacts: [requirement]", 1)
			f.bundle.Files["actions/publish.mjs"] = "// fixture"
			f.publish(t)
			v := f.start(t, "requirement")
			step := v.Steps[0]
			f.running(t, step)
			s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
			v, err := s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess())
			if err != nil {
				t.Fatal(err)
			}
			plan, err := s.ActionPlan(ctx, ws, step.TaskID)
			if err != nil {
				t.Fatal(err)
			}
			actionID := parseUUID(plan.Jobs[0].ID)
			if _, err = s.Act(ctx, ws, step.TaskID, actionID, nil); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Act(ctx, ws, step.TaskID, actionID, &wf.ActionReceipt{Status: status, Summary: "No success receipt"}); err != nil {
				t.Fatal(err)
			}
			f.f.Exec(t, `UPDATE agent_task_queue SET status='completed',completed_at=now() WHERE id=$1`, step.TaskID)
			v, err = s.View(ctx, ws, v.Instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			blocked := v.Steps[0]
			comment := f.f.Comment(t, util.UUIDToString(step.IssueID), "Resume", testutil.Cols{"parent_id": blocked.SourceCommentID})
			resumed, err := s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(comment), ExpectedVersion: blocked.ResultVersion, Intent: "resume"})
			if status == "unknown" {
				if err == nil {
					t.Fatal("unknown publication was blindly repeated")
				}
				revision := f.f.Comment(t, util.UUIDToString(step.IssueID), "Change the requirement after checking the publication", testutil.Cols{"parent_id": blocked.SourceCommentID})
				if _, err := s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(revision), ExpectedVersion: blocked.ResultVersion, Intent: "revise", TargetStage: "requirement"}); err == nil {
					t.Fatal("revision bypassed an unresolved publication")
				}
				if f.f.Count(t, `SELECT count(*) FROM workflow_step WHERE instance_id=$1`, v.Instance.ID) != 1 || f.f.Count(t, `SELECT count(*) FROM comment WHERE id=$1`, revision) != 1 {
					t.Fatal("rejected revision replaced the stage or lost the real user comment")
				}
				if _, err = s.Act(ctx, ws, step.TaskID, actionID, &wf.ActionReceipt{Status: "completed", Summary: "Recovered original publication receipt"}); err != nil {
					t.Fatal(err)
				}
				v, err = s.View(ctx, ws, v.Instance.ID)
				if err != nil || v.Instance.Status != "awaiting_approval" {
					t.Fatalf("late receipt did not finish original stage: %+v %v", v, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(resumed.Steps) != 1 || resumed.Steps[0].ID != step.ID || resumed.Steps[0].TaskID == step.TaskID {
				t.Fatal("recovery recreated the professional stage")
			}
			next := resumed.Steps[0]
			f.running(t, next)
			plan, err = s.ActionPlan(ctx, ws, next.TaskID)
			if err != nil || len(plan.Jobs) != 1 || plan.Jobs[0].ID != util.UUIDToString(actionID) {
				t.Fatalf("action identity lost: %+v %v", plan, err)
			}
			if _, err = s.Act(ctx, ws, next.TaskID, actionID, nil); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Act(ctx, ws, next.TaskID, actionID, &wf.ActionReceipt{Status: "completed", Summary: "Published"}); err != nil {
				t.Fatal(err)
			}
			v, err = s.View(ctx, ws, v.Instance.ID)
			if err != nil || v.Instance.Status != "awaiting_approval" {
				t.Fatalf("resume repeated blocked outcome: %+v %v", v, err)
			}
		})
	}
}

func TestWorkflowReviewFirstReworkIsAutomaticAndSecondNeedsHuman(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "    required_artifacts: [requirement]", "    rework_approval_after: 2\n    required_artifacts: [requirement]", 1)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "    transitions:\n", "    transitions:\n      - {outcome: rework, next: requirement}\n", 1)
	f.publish(t)
	v := f.start(t, "requirement")
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	for round := 1; round <= 2; round++ {
		step := v.Steps[len(v.Steps)-1]
		f.running(t, step)
		result := workflowSuccess()
		result.Outcome = wf.Rework
		result.Summary = "Concrete test-case corrections"
		var err error
		v, err = s.Submit(ctx, ws, step.TaskID, step.ID, result)
		if err != nil {
			t.Fatal(err)
		}
		f.f.Exec(t, `UPDATE agent_task_queue SET status='completed',completed_at=now() WHERE id=$1`, step.TaskID)
		if round == 1 && (v.Instance.Status != "running" || len(v.Steps) != 2) {
			t.Fatal("first internal correction demanded human approval")
		}
		if round == 2 && (v.Instance.Status != "awaiting_approval" || len(v.Steps) != 2) {
			t.Fatal("rework loop did not pause for human direction")
		}
	}
}

func TestWorkflowRevisionRoleFailureIsVisibleAndResumable(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	v := f.start(t, "requirement")
	step := v.Steps[0]
	f.running(t, step)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	var err error
	v, err = s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess())
	if err != nil {
		t.Fatal(err)
	}
	step = v.Steps[0]
	comment := f.f.Comment(t, util.UUIDToString(step.IssueID), "Revise requirement", testutil.Cols{"parent_id": step.SourceCommentID})
	v, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(comment), ExpectedVersion: step.ResultVersion, Intent: "revise"})
	if err != nil {
		t.Fatal(err)
	}
	f.f.Exec(t, `UPDATE squad_member SET role='temporarily_missing' WHERE squad_id=$1 AND role='planner'`, f.squad)
	f.f.Exec(t, `UPDATE agent_task_queue SET status='completed',completed_at=now() WHERE id=$1`, step.TaskID)
	if err = s.ReconcileTask(ctx, ws, step.TaskID); err != nil {
		t.Fatal(err)
	}
	v, err = s.View(ctx, ws, v.Instance.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Instance.Status != "blocked" || v.Steps[0].Status != "revision_blocked" || len(v.Notifications) != 2 {
		t.Fatalf("revision failure was not visible: %+v", v)
	}
	f.f.Exec(t, `UPDATE squad_member SET role='planner' WHERE squad_id=$1 AND role='temporarily_missing'`, f.squad)
	resume := f.f.Comment(t, util.UUIDToString(step.IssueID), "Role restored, resume")
	v, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(resume), ExpectedVersion: step.ResultVersion, Intent: "resume"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Instance.Status != "running" || len(v.Steps) != 2 || v.Steps[0].Status != "superseded" {
		t.Fatalf("failed revision did not recover: %+v", v)
	}
}

func TestWorkflowSiblingDeliveriesDoNotPrematurelyCloseRoot(t *testing.T) {
	f := newWorkflowFixture(t)
	f.publish(t)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	start := func(key string) service.WorkflowView {
		t.Helper()
		v, err := s.Start(ctx, ws, parseUUID(testUserID), service.WorkflowStartParams{RootIssueID: parseUUID(f.root), SquadID: parseUUID(f.squad), Title: key, RequestKey: key, Options: wf.Options{"mode": "full", "completion_target": "requirement"}})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	first, second := start("first"), start("second")
	finish := func(v service.WorkflowView) {
		t.Helper()
		step := v.Steps[0]
		f.running(t, step)
		v, err := s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess())
		if err != nil {
			t.Fatal(err)
		}
		step = v.Steps[0]
		reply := f.f.Comment(t, util.UUIDToString(step.IssueID), "Approved", testutil.Cols{"parent_id": step.SourceCommentID})
		if _, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(reply), ExpectedVersion: step.ResultVersion, Intent: "approve"}); err != nil {
			t.Fatal(err)
		}
	}
	finish(first)
	root, err := s.Queries.GetIssue(ctx, parseUUID(f.root))
	if err != nil || root.Status == "done" {
		t.Fatal("first child closed the still active root")
	}
	finish(second)
	root, err = s.Queries.GetIssue(ctx, parseUUID(f.root))
	if err != nil || root.Status != "done" {
		t.Fatal("last child failed to close the root")
	}
	start("redelivery")
	root, err = s.Queries.GetIssue(ctx, parseUUID(f.root))
	if err != nil || root.Status != "in_progress" {
		t.Fatal("new delivery left root marked done")
	}
}

func TestWorkflowOperatorReconcilesUnknownWithoutRepeatingCompletedWork(t *testing.T) {
	for _, decision := range []string{"completed", "not_performed"} {
		t.Run(decision, func(t *testing.T) {
			f := newWorkflowFixture(t)
			f.bundle.YAML = strings.Replace(f.bundle.YAML, "    required_artifacts: [requirement]", "    actions:\n      - {name: publish, script: actions/publish.mjs, capability: node, external: true}\n    required_artifacts: [requirement]", 1)
			f.bundle.Files["actions/publish.mjs"] = "// fake publication"
			f.publish(t)
			v := f.start(t, "requirement")
			step := v.Steps[0]
			f.running(t, step)
			s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
			if _, err := s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess()); err != nil {
				t.Fatal(err)
			}
			plan, err := s.ActionPlan(ctx, ws, step.TaskID)
			if err != nil {
				t.Fatal(err)
			}
			action := parseUUID(plan.Jobs[0].ID)
			if _, err = s.Act(ctx, ws, step.TaskID, action, nil); err != nil {
				t.Fatal(err)
			}
			if _, err = s.Act(ctx, ws, step.TaskID, action, &wf.ActionReceipt{Status: "unknown", Summary: "Response lost"}); err != nil {
				t.Fatal(err)
			}
			f.f.Exec(t, `UPDATE agent_task_queue SET status='completed',completed_at=now() WHERE id=$1`, step.TaskID)
			v, err = s.View(ctx, ws, v.Instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			step = v.Steps[0]
			p := service.WorkflowActionResolution{StepID: step.ID, ActionID: action, ExpectedVersion: step.ResultVersion, Decision: decision, Evidence: "Checked the exact operation key and remote resource revision."}
			if decision == "completed" {
				p.Receipt = &wf.ActionReceipt{Status: "completed", Summary: "Original publication confirmed"}
			}
			request := withURLParam(f.request("POST", p), "instanceId", util.UUIDToString(v.Instance.ID))
			request.Header.Set("X-Actor-Source", "task_token")
			testutil.Call(t, testHandler.ResolveWorkflowAction, request).Want(403)
			v, err = s.ResolveAction(ctx, ws, v.Instance.ID, parseUUID(testUserID), p)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.ResolveAction(ctx, ws, v.Instance.ID, parseUUID(testUserID), p); err != nil {
				t.Fatal("reconciliation not idempotent", err)
			}
			if decision == "not_performed" {
				if v.Instance.Status != "blocked" {
					t.Fatal("operator check started a run without resume")
				}
				reply := f.f.Comment(t, util.UUIDToString(step.IssueID), "Resume after verification", testutil.Cols{"parent_id": step.SourceCommentID})
				v, err = s.HumanResponse(ctx, ws, v.Instance.ID, pgtype.UUID{}, parseUUID(testUserID), service.WorkflowHumanResponse{StepID: step.ID, SourceCommentID: parseUUID(reply), ExpectedVersion: step.ResultVersion, Intent: "resume"})
				if err != nil {
					t.Fatal(err)
				}
				next := v.Steps[0]
				f.running(t, next)
				plan, err = s.ActionPlan(ctx, ws, next.TaskID)
				if err != nil || plan.Jobs[0].ResumeGeneration != 1 || plan.Jobs[0].ID != util.UUIDToString(action) {
					t.Fatalf("wrong retry lineage: %+v %v", plan, err)
				}
				if _, err = s.Act(ctx, ws, next.TaskID, action, nil); err != nil {
					t.Fatal(err)
				}
				if _, err = s.Act(ctx, ws, next.TaskID, action, &wf.ActionReceipt{Status: "completed", Summary: "Performed once after explicit resolution"}); err != nil {
					t.Fatal(err)
				}
				v, err = s.View(ctx, ws, v.Instance.ID)
				if err != nil {
					t.Fatal(err)
				}
			}
			if v.Instance.Status != "awaiting_approval" || len(v.Steps) != 1 {
				t.Fatal("resolution recreated the professional stage")
			}
			if f.f.Count(t, `SELECT count(*) FROM workflow_event WHERE instance_id=$1 AND event_type='operator_action_resolution'`, v.Instance.ID) != 1 {
				t.Fatal("operator audit was lost or duplicated")
			}
		})
	}
}

func TestWorkflowImagesPersistWithTheOriginalCommentForEveryOutcome(t *testing.T) {
	for _, outcome := range []wf.Outcome{wf.Completed, wf.Rework, wf.Failed, wf.Blocked, wf.Incomplete} {
		t.Run(string(outcome), func(t *testing.T) {
			f := newWorkflowFixture(t)
			f.publish(t)
			v := f.start(t, "requirement")
			step := v.Steps[0]
			f.running(t, step)
			result := workflowSuccess()
			result.Outcome = outcome
			result.NotificationImages = []wf.NotificationImage{{ImageKey: "img_v3_example", InstallationID: f.squad, Caption: "Screenshot"}}
			v, err := testHandler.WorkflowService.Submit(context.Background(), parseUUID(f.ws), step.TaskID, step.ID, result)
			if err != nil {
				t.Fatal(err)
			}
			if len(v.Notifications) != 1 || len(v.Notifications[0].Post) == 0 || v.Notifications[0].ImageInstallationID != parseUUID(f.squad) || v.Notifications[0].CommentID != v.Steps[0].SourceCommentID {
				t.Fatal("image detached from phase comment")
			}
			if f.f.Count(t, `SELECT count(*) FROM comment WHERE source_task_id=$1 AND author_type='agent'`, step.TaskID) != 1 {
				t.Fatal("image created an extra comment")
			}
		})
	}
}

func TestWorkflowPreviewWarningDoesNotBlockApprovalOrDuplicateComment(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "    required_artifacts: [requirement]", "    actions:\n      - {name: prepare_notification, script: actions/preview.mjs, capability: node}\n    required_artifacts: [requirement]", 1)
	f.bundle.Files["actions/preview.mjs"] = "// fixture"
	f.publish(t)
	v := f.start(t, "requirement")
	step, s, ctx, ws := v.Steps[0], testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	f.running(t, step)
	if _, err := s.Submit(ctx, ws, step.TaskID, step.ID, workflowSuccess()); err != nil {
		t.Fatal(err)
	}
	plan, err := s.ActionPlan(ctx, ws, step.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	actionID := parseUUID(plan.Jobs[0].ID)
	if _, err = s.Act(ctx, ws, step.TaskID, actionID, nil); err != nil {
		t.Fatal(err)
	}
	receipt := &wf.ActionReceipt{Status: "completed", Summary: "Preview unavailable", Evidence: json.RawMessage(`{"notification_images":[],"notification_warning":"请打开已发布文档查看原图。阶段结果未受影响。"}`)}
	for range 2 {
		if _, err = s.Act(ctx, ws, step.TaskID, actionID, receipt); err != nil {
			t.Fatal(err)
		}
	}
	v, err = s.View(ctx, ws, v.Instance.ID)
	if err != nil || v.Instance.Status != "awaiting_approval" || len(v.Notifications) != 1 || !strings.Contains(v.Notifications[0].Content, "阶段结果未受影响") {
		t.Fatalf("preview outage changed stage outcome or was hidden: %+v %v", v, err)
	}
	if f.f.Count(t, `SELECT count(*) FROM comment WHERE source_task_id=$1 AND author_type='agent'`, step.TaskID) != 1 {
		t.Fatal("duplicate comment")
	}
}

func TestWorkflowPublicationErrorKeepsReceiptAndBlocks(t *testing.T) {
	f := newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "    required_artifacts: [requirement]", "    notify: true\n    actions:\n      - {name: publish_documents, script: actions/publish.mjs, capability: node, external: true}\n    required_artifacts: [requirement]", 1)
	f.bundle.Files["actions/publish.mjs"] = "// fixture"
	f.publish(t)
	view := f.start(t, "requirement")
	step := view.Steps[0]
	f.running(t, step)
	s, ctx, ws := testHandler.WorkflowService, context.Background(), parseUUID(f.ws)
	input := workflowSuccess()
	input.Notification = &wf.Notification{Summary: "需求已整理。", Highlights: []string{"用例已整理。"}, Next: "进入开发。"}
	if _, err := s.Submit(ctx, ws, step.TaskID, step.ID, input); err != nil {
		t.Fatal(err)
	}
	plan, err := s.ActionPlan(ctx, ws, step.TaskID)
	if err != nil || len(plan.Jobs) != 1 {
		t.Fatalf("action plan: %v %v", plan, err)
	}
	id := parseUUID(plan.Jobs[0].ID)
	if _, err := s.Act(ctx, ws, step.TaskID, id, nil); err != nil {
		t.Fatal(err)
	}
	receipt := wf.ActionReceipt{Status: "unknown", Summary: "Document creation unconfirmed", Evidence: json.RawMessage(`{"publication_error":{"code":"authorization_required","exit_status":1}}`)}
	for i := 0; i < 2; i++ {
		action, err := s.Act(ctx, ws, step.TaskID, id, &receipt)
		if err != nil || action.Status != "unknown" || !strings.Contains(string(action.Receipt), "authorization_required") {
			t.Fatalf("receipt: %s %v", action.Receipt, err)
		}
	}
	view, err = s.View(ctx, ws, view.Instance.ID)
	if err != nil || view.Instance.Status != "blocked" || len(view.Steps) != 1 || len(view.Notifications) != 1 {
		t.Fatalf("state: %+v %v", view, err)
	}
	var result wf.Result
	if err := json.Unmarshal(view.Steps[0].Result, &result); err != nil {
		t.Fatal(err)
	}
	note := result.Notification
	if note == nil || len(note.Actions) == 0 || !strings.Contains(note.Next, "审批") || !strings.Contains(note.Actions[0], "文档目录") || strings.Contains(strings.Join(note.Highlights, " "), input.Notification.Highlights[0]) || len(result.Artifacts) != 1 {
		t.Fatalf("blocked result: %+v", result)
	}
}
