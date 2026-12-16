package handler

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func workflowCheckTestService() *service.TaskService {
	tasks := service.NewTaskService(testHandler.Queries, testPool, testHandler.Hub, testHandler.Bus)
	return tasks
}

func TestWorkflowCheckConcurrentScansPreserveRoleAndComment(t *testing.T) {
	ctx := context.Background()
	tasks := workflowCheckTestService()
	f := newSilentExitFixture(t)
	comment := f.comment(t, "交付已保存")
	squad := dbfx.Squad(t, "check role", f.agent)
	dbfx.Exec(t, "UPDATE agent_task_queue SET is_leader_task=true, squad_id=$2 WHERE id=$1", f.task, squad)
	dbfx.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", f.issue)
	c := scanSilentExit(t, f.issue)[0]
	var wg sync.WaitGroup
	errors := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errors <- tasks.EnqueueWorkflowCheck(ctx, c) }()
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	var id string
	var count int
	dbfx.QueryRow(t, "SELECT count(*), min(id::text) FROM agent_task_queue WHERE trigger_evidence_kind='workflow_check' AND trigger_evidence_ref_id=$1", f.task).Scan(&count, &id)
	if count != 1 {
		t.Fatalf("check tasks=%d", count)
	}
	check, err := testHandler.Queries.GetAgentTask(ctx, parseUUID(id))
	if err != nil {
		t.Fatal(err)
	}
	if !check.IsLeaderTask || check.SquadID != parseUUID(squad) || check.AgentID != parseUUID(f.agent) || check.TriggerCommentID.Valid {
		t.Fatalf("check lost original role or replayed an input: %+v", check)
	}
	for _, want := range []string{f.task, f.issue, comment, "交付已保存", "/note", "核查"} {
		if !strings.Contains(check.HandoffNote.String, want) {
			t.Fatalf("missing %q in %s", want, check.HandoffNote.String)
		}
	}
	dbfx.Exec(t, "UPDATE agent_task_queue SET status='completed', completed_at=now()-interval '3 minutes' WHERE id=$1", id)
	dbfx.Comment(t, f.issue, "核查结束，无须补充操作", testutil.Cols{"author_type": "agent", "author_id": f.agent, "source_task_id": id})
	expectSilentExit(t, f.issue, 0)
	// A new business turn remains eligible; housekeeping does not mute an issue.
	dbfx.Task(t, f.agent, testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime, "status": "completed", "completed_at": testutil.Raw("now()-interval '2 minutes'")})
	expectSilentExit(t, f.issue, 1)
}

func TestWorkflowCheckProgressSkipsImplicitLeaderButAllowsHandoff(t *testing.T) {
	ctx := context.Background()
	f := newSilentExitFixture(t)
	leader := dbfx.Agent(t, "brain", f.runtime)
	squad := dbfx.Squad(t, "check progress", leader)
	dbfx.SquadMember(t, squad, "agent", f.agent)
	dbfx.Exec(t, "UPDATE issue SET assignee_type='squad',assignee_id=$2 WHERE id=$1", f.issue, squad)
	dbfx.Exec(t, "UPDATE agent_task_queue SET trigger_evidence_kind='workflow_check' WHERE id=$1", f.task)
	comment := f.comment(t, "已核查通知")
	issue, err := testHandler.Queries.GetIssue(ctx, parseUUID(f.issue))
	if err != nil {
		t.Fatal(err)
	}
	options := commentTriggerComputeOptions{ExcludeTriggerCommentID: parseUUID(comment), OriginatorUserID: testUserID}
	triggers, _ := testHandler.computeCommentAgentTriggers(ctx, issue, "已核查通知", nil, "agent", f.agent, options)
	if len(triggers) != 0 {
		t.Fatal("check progress woke a leader")
	}
	triggers, _ = testHandler.computeCommentAgentTriggers(ctx, issue, "请接手 [@brain](mention://agent/"+leader+")", nil, "agent", f.agent, options)
	if len(triggers) != 1 || triggers[0].Agent.ID != parseUUID(leader) {
		t.Fatalf("explicit handoff lost: %+v", triggers)
	}
	expectSilentExit(t, f.issue, 0)
}

func TestWorkflowCheckNoOutputDoesNotReuseHumanInput(t *testing.T) {
	f := newSilentExitFixture(t)
	human := dbfx.Comment(t, f.issue, "请继续")
	dbfx.Exec(t, "UPDATE agent_task_queue SET trigger_comment_id=$2 WHERE id=$1", f.task, human)
	c := scanSilentExit(t, f.issue)[0]
	if c.CommentID.Valid || c.ParentCommentID != parseUUID(human) {
		t.Fatalf("human input used as output: %+v", c)
	}
}

func TestWorkflowCheckInitialAssignmentProgressDoesNotHideMissingHandoff(t *testing.T) {
	f := newSilentExitFixture(t)
	dbfx.Exec(t, "UPDATE agent_task_queue SET delegated_from_task_id=NULL WHERE id=$1", f.task)
	started := f.comment(t, "开始处理需求")
	delivery := f.delivery(t, started, "assignment-start-"+f.task, "sent")
	f.event(t, delivery, "progress")
	expectSilentExit(t, f.issue, 1)
	output := f.comment(t, "方案已经完成")
	c := scanSilentExit(t, f.issue)[0]
	if c.CommentID != parseUUID(output) {
		t.Fatalf("check did not select the unsent result: %+v", c)
	}
}

func TestWorkflowCheckRechecksBeforeEnqueue(t *testing.T) {
	f := newSilentExitFixture(t)
	c := scanSilentExit(t, f.issue)[0]
	dbfx.Task(t, f.agent, testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime})
	if err := workflowCheckTestService().EnqueueWorkflowCheck(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	var count int
	dbfx.QueryRow(t, "SELECT count(*) FROM agent_task_queue WHERE trigger_evidence_kind='workflow_check' AND issue_id=$1", f.issue).Scan(&count)
	if count != 0 {
		t.Fatal("check competed with current work")
	}
}

func TestWorkflowCheckRetryRetainsPromptAndFailureAlertsOnce(t *testing.T) {
	ctx := context.Background()
	f := newSilentExitFixture(t)
	dbfx.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", f.issue)
	if err := workflowCheckTestService().EnqueueWorkflowCheck(ctx, scanSilentExit(t, f.issue)[0]); err != nil {
		t.Fatal(err)
	}
	var id string
	dbfx.QueryRow(t, "SELECT id::text FROM agent_task_queue WHERE trigger_evidence_kind='workflow_check' AND trigger_evidence_ref_id=$1", f.task).Scan(&id)
	dbfx.Exec(t, "UPDATE agent_task_queue SET status='failed', completed_at=now()-interval '4 minutes' WHERE id=$1", id)
	params := db.ListFailedWorkflowChecksParams{WorkspaceID: parseUUID(testWorkspaceID), CandidateLimit: 100,
		CompletedAfter: pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true}, CompletedBefore: pgtype.Timestamptz{Time: time.Now().Add(-90 * time.Second), Valid: true}}
	failed, err := testHandler.Queries.ListFailedWorkflowChecks(ctx, params)
	if err != nil || len(failed) != 1 || failed[0].TaskID != parseUUID(id) {
		t.Fatalf("failed=%+v err=%v", failed, err)
	}
	retry, err := testHandler.Queries.CreateRetryTask(ctx, db.CreateRetryTaskParams{ID: parseUUID(id)})
	if err != nil {
		t.Fatal(err)
	}
	if !service.IsWorkflowCheck(retry) || !strings.Contains(retry.HandoffNote.String, f.task) {
		t.Fatal("retry lost check identity/instruction")
	}
	failed, err = testHandler.Queries.ListFailedWorkflowChecks(ctx, params)
	if err != nil || len(failed) != 0 {
		t.Fatalf("retry was still alerted: %v %v", failed, err)
	}
	dbfx.Exec(t, "UPDATE agent_task_queue SET status='failed', completed_at=now()-interval '3 minutes' WHERE id=$1", retry.ID)
	f.delivery(t, "", "task-watchdog:silent-exit:"+uuidToString(retry.ID), "sent")
	failed, err = testHandler.Queries.ListFailedWorkflowChecks(ctx, params)
	if err != nil || len(failed) != 0 {
		t.Fatalf("sent failure alert repeated: %v %v", failed, err)
	}
	expectSilentExit(t, f.issue, 0)
}

func TestWorkflowCheckEnqueueRejectsHistoryAndClosedIssue(t *testing.T) {
	for _, state := range []string{"expired", "done", "cancelled", "custom_done"} {
		t.Run(state, func(t *testing.T) {
			f := newSilentExitFixture(t)
			candidate := scanSilentExit(t, f.issue)[0]
			tasks := workflowCheckTestService()
			if state == "expired" {
				dbfx.Exec(t, "UPDATE agent_task_queue SET completed_at=now()-interval '25 hours' WHERE id=$1", f.task)
			} else {
				if state == "custom_done" {
					createTestCustomStatus(t, state, "done")
				}
				dbfx.Exec(t, "UPDATE issue SET status=$2 WHERE id=$1", f.issue, state)
			}
			if err := tasks.EnqueueWorkflowCheck(context.Background(), candidate); err != nil {
				t.Fatal(err)
			}
			var count int
			dbfx.QueryRow(t, "SELECT count(*) FROM agent_task_queue WHERE issue_id=$1 AND trigger_evidence_kind='workflow_check'", f.issue).Scan(&count)
			if count != 0 {
				t.Fatalf("obsolete check was enqueued: %d", count)
			}
		})
	}
}

func createWorkflowCheck(t *testing.T, tasks *service.TaskService, f silentExitFixture) db.AgentTaskQueue {
	t.Helper()
	dbfx.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", f.issue)
	if err := tasks.EnqueueWorkflowCheck(context.Background(), scanSilentExit(t, f.issue)[0]); err != nil {
		t.Fatal(err)
	}
	var id string
	dbfx.QueryRow(t, "SELECT id::text FROM agent_task_queue WHERE trigger_evidence_kind='workflow_check' AND trigger_evidence_ref_id=$1", f.task).Scan(&id)
	check, err := testHandler.Queries.GetAgentTask(context.Background(), parseUUID(id))
	if err != nil {
		t.Fatal(err)
	}
	return check
}

func TestWorkflowCheckRevalidatesBeforeDeliveryAndExecution(t *testing.T) {
	for _, stage := range []string{"claim", "legacy_start", "claim_start"} {
		for _, state := range []string{"current", "after_restart", "expired", "done", "cancelled", "active_work", "newer_work"} {
			t.Run(stage+"/"+state, func(t *testing.T) {
				ctx := context.Background()
				f := newSilentExitFixture(t)
				tasks := workflowCheckTestService()
				check := createWorkflowCheck(t, tasks, f)
				dbfx.Exec(t, "UPDATE agent_task_queue SET status='dispatched', dispatched_at=now() WHERE id=$1", check.ID)
				check, err := testHandler.Queries.GetAgentTask(ctx, check.ID)
				if err != nil {
					t.Fatal(err)
				}
				if state == "expired" {
					dbfx.Exec(t, "UPDATE agent_task_queue SET completed_at=now()-interval '25 hours' WHERE id=$1", f.task)
				} else if state == "after_restart" {
					tasks = workflowCheckTestService()
					monitor := NewTaskSilentExitMonitor(testHandler.Queries, nil, tasks, "")
					monitor.queries = &fakeTaskSilentExitQueries{}
					monitor.sweep(ctx)
				} else if state == "active_work" || state == "newer_work" {
					worker := dbfx.Agent(t, "new worker", f.runtime)
					cols := testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime}
					if state == "newer_work" {
						cols["status"] = "completed"
						cols["completed_at"] = testutil.Raw("now()-interval '2 minutes'")
					}
					dbfx.Task(t, worker, cols)
				} else if state != "current" {
					dbfx.Exec(t, "UPDATE issue SET status=$2 WHERE id=$1", f.issue, state)
				}
				switch stage {
				case "claim":
					err = tasks.CheckWorkflowCheck(ctx, check)
				case "legacy_start":
					_, err = tasks.StartTask(ctx, check.ID)
				case "claim_start":
					_, err = tasks.StartTaskForClaim(ctx, db.LockAgentTaskStartClaimParams{ID: check.ID, RuntimeID: check.RuntimeID, DispatchedAt: check.DispatchedAt})
				}
				if state == "current" || state == "after_restart" {
					if err != nil {
						t.Fatalf("current silent exit cannot resume: %v", err)
					}
				} else if !errors.Is(err, service.ErrWorkflowCheckObsolete) {
					t.Fatalf("check was allowed to execute: %v", err)
				}
				var status string
				dbfx.QueryRow(t, "SELECT status FROM agent_task_queue WHERE id=$1", check.ID).Scan(&status)
				wantStatus := "cancelled"
				if state == "current" || state == "after_restart" {
					wantStatus = "running"
					if stage == "claim" {
						wantStatus = "dispatched"
					}
				}
				if status != wantStatus {
					t.Fatalf("check status=%s want=%s", status, wantStatus)
				}
			})
		}
	}
}

func TestWorkflowCheckUserStopRequiresNewHumanInvocation(t *testing.T) {
	for _, tc := range []struct {
		name, source, evidence string
		retry, wantCheck       bool
	}{
		{name: "stopped"},
		{name: "autonomous handoff", source: "delegation", evidence: "comment"},
		{name: "automatic retry", source: "direct_human", evidence: "rerun", retry: true},
		{name: "human rerun", source: "direct_human", evidence: "rerun", wantCheck: true},
		{name: "human instruction", source: "direct_human", evidence: "comment", wantCheck: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f := newSilentExitFixture(t)
			candidate := scanSilentExit(t, f.issue)[0]
			tasks := workflowCheckTestService()
			stopped := dbfx.Task(t, f.agent, testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime})
			if _, err := tasks.CancelTaskByUser(ctx, parseUUID(stopped), service.TaskCancellationActor{Type: "member", ID: parseUUID(testUserID), Name: "User"}); err != nil {
				t.Fatal(err)
			}
			dbfx.Exec(t, "UPDATE agent_task_queue SET completed_at=now()-interval '5 minutes' WHERE id=$1", stopped)
			if tc.source != "" {
				cols := testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime, "status": "completed",
					"created_at": testutil.Raw("now()-interval '4 minutes'"), "completed_at": testutil.Raw("now()-interval '2 minutes'"),
					"originator_source": tc.source, "trigger_evidence_kind": tc.evidence}
				if tc.retry {
					cols["retry_of_task_id"] = f.task
				}
				dbfx.Task(t, f.agent, cols)
			}
			candidates := scanSilentExit(t, f.issue)
			if (len(candidates) == 1) != tc.wantCheck {
				t.Fatalf("scan candidates=%d wantCheck=%v", len(candidates), tc.wantCheck)
			}
			if len(candidates) != 0 {
				candidate = candidates[0]
			}
			if err := tasks.EnqueueWorkflowCheck(ctx, candidate); err != nil {
				t.Fatal(err)
			}
			var count int
			dbfx.QueryRow(t, "SELECT count(*) FROM agent_task_queue WHERE issue_id=$1 AND trigger_evidence_kind='workflow_check'", f.issue).Scan(&count)
			if (count == 1) != tc.wantCheck {
				t.Fatalf("check count=%d wantCheck=%v", count, tc.wantCheck)
			}
		})
	}
}

func TestWorkflowCheckUserCancellationSettlesPendingChecks(t *testing.T) {
	ctx := context.Background()
	f := newSilentExitFixture(t)
	tasks := workflowCheckTestService()
	check := createWorkflowCheck(t, tasks, f)
	worker := dbfx.Agent(t, "other worker", f.runtime)
	active := dbfx.Task(t, worker, testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime, "status": "running"})
	if _, err := tasks.CancelTaskByUser(ctx, parseUUID(active), service.TaskCancellationActor{Type: "member", ID: parseUUID(testUserID)}); err != nil {
		t.Fatal(err)
	}
	var status string
	dbfx.QueryRow(t, "SELECT status FROM agent_task_queue WHERE id=$1", check.ID).Scan(&status)
	if status != "cancelled" {
		t.Fatalf("pending check survived the user stop: %s", status)
	}
	if err := tasks.CheckWorkflowCheck(ctx, check); !errors.Is(err, service.ErrWorkflowCheckObsolete) {
		t.Fatalf("stopped issue allows recovery: %v", err)
	}
}

func TestWorkflowCheckFailureAlertRejectsClosedAndExpiredSource(t *testing.T) {
	for _, state := range []string{"current", "done", "cancelled", "expired", "user_stopped"} {
		t.Run(state, func(t *testing.T) {
			ctx := context.Background()
			f := newSilentExitFixture(t)
			tasks := workflowCheckTestService()
			check := createWorkflowCheck(t, tasks, f)
			dbfx.Exec(t, "UPDATE agent_task_queue SET status='failed', completed_at=now()-interval '3 minutes' WHERE id=$1", check.ID)
			params := db.ListFailedWorkflowChecksParams{WorkspaceID: parseUUID(testWorkspaceID), CandidateLimit: 100,
				CompletedAfter:  pgtype.Timestamptz{Time: time.Now().Add(-24 * time.Hour), Valid: true},
				CompletedBefore: pgtype.Timestamptz{Time: time.Now().Add(-90 * time.Second), Valid: true}}
			switch state {
			case "expired":
				dbfx.Exec(t, "UPDATE agent_task_queue SET completed_at=now()-interval '25 hours' WHERE id=$1", f.task)
			case "done", "cancelled":
				dbfx.Exec(t, "UPDATE issue SET status=$2 WHERE id=$1", f.issue, state)
			case "user_stopped":
				stopped := dbfx.Task(t, f.agent, testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime})
				if _, err := tasks.CancelTaskByUser(ctx, parseUUID(stopped), service.TaskCancellationActor{Type: "member", ID: parseUUID(testUserID)}); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := testHandler.Queries.ListFailedWorkflowChecks(ctx, params)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, row := range rows {
				if row.TaskID == check.ID {
					found = true
				}
			}
			if found != (state == "current") {
				t.Fatalf("failure alert found=%v state=%s", found, state)
			}
		})
	}
}

func TestWorkflowCheckEnqueuesSourceCompletedBeforeServiceStart(t *testing.T) {
	ctx := context.Background()
	f := newSilentExitFixture(t)
	candidate := scanSilentExit(t, f.issue)[0]
	dbfx.Exec(t, "UPDATE agent_task_queue SET created_at=now()-interval '24 hours', completed_at=now()-interval '23 hours' WHERE id=$1", f.task)
	tasks := workflowCheckTestService()
	dbfx.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", f.issue)
	if err := tasks.EnqueueWorkflowCheck(ctx, candidate); err != nil {
		t.Fatal(err)
	}
	var count int
	dbfx.QueryRow(t, "SELECT count(*) FROM agent_task_queue WHERE trigger_evidence_kind='workflow_check' AND trigger_evidence_ref_id=$1", f.task).Scan(&count)
	if count != 1 {
		t.Fatalf("checks=%d, want one for the recent source run", count)
	}
}


func expectSilentExit(t *testing.T, issue string, count int) {
	t.Helper()
	if got := scanSilentExit(t, issue); len(got) != count {
		t.Fatalf("candidates=%d want=%d: %+v", len(got), count, got)
	}
}
