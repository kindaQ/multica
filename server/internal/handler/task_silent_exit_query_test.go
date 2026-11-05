package handler

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type silentExitFixture struct{ issue, runtime, agent, task string }

func newSilentExitFixture(t *testing.T) silentExitFixture {
	t.Helper()
	f := silentExitFixture{issue: dbfx.Issue(t, "silent exit", testutil.Cols{"status": "in_review"}), runtime: dbfx.Runtime(t, "watchdog")}
	f.agent = dbfx.Agent(t, "worker", f.runtime)
	f.task = dbfx.Task(t, f.agent, testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime, "status": "completed",
		"created_at": testutil.Raw("now() - interval '20 minutes'"), "completed_at": testutil.Raw("now() - interval '10 minutes'"),
		"delegated_from_task_id": testutil.Raw("gen_random_uuid()")})
	return f
}
func scanSilentExit(t *testing.T, issue string) []db.ListSilentExitCandidatesRow {
	t.Helper()
	rows, err := testHandler.Queries.ListSilentExitCandidates(context.Background(), db.ListSilentExitCandidatesParams{
		WorkspaceID: parseUUID(testWorkspaceID), IssueID: parseUUID(issue), CandidateLimit: 100,
		CompletedAfter:  pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true},
		CompletedBefore: pgtype.Timestamptz{Time: time.Now().Add(-90 * time.Second), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
func expectSilentExit(t *testing.T, issue string, count int) {
	t.Helper()
	if got := scanSilentExit(t, issue); len(got) != count {
		t.Fatalf("candidates=%d want=%d: %+v", len(got), count, got)
	}
}
func (f silentExitFixture) comment(t *testing.T, content string) string {
	return dbfx.Comment(t, f.issue, content, testutil.Cols{"author_type": "agent", "author_id": f.agent, "source_task_id": f.task})
}
func (f silentExitFixture) delivery(t *testing.T, comment, key, status string) string {
	t.Helper()
	id := dbfx.Insert(t, "channel_delivery", testutil.Cols{"workspace_id": testWorkspaceID, "installation_id": testutil.Raw("gen_random_uuid()"),
		"channel_type": "feishu", "kind": "proactive_push", "request_key": key, "route_type": "issue", "reply_policy": "issue_route",
		"issue_id": f.issue, "agent_id": f.agent, "destination_channel_user_id": "test-user", "status": status})
	cols := testutil.Cols{"delivery_id": id, "idempotency_key": id, "status": status}
	if comment != "" {
		cols["source_comment_id"] = comment
	}
	dbfx.Insert(t, "channel_delivery_message", cols)
	return id
}
func (f silentExitFixture) event(t *testing.T, delivery, event string) {
	t.Helper()
	dbfx.Insert(t, "activity_log", testutil.Cols{"id": delivery, "workspace_id": testWorkspaceID, "issue_id": f.issue,
		"actor_type": "agent", "actor_id": f.agent, "action": "channel_notification", "details": fmt.Sprintf(`{"event":%q}`, event)})
}

func TestSilentExitQueryNoActionAndCancelledIssue(t *testing.T) {
	f := newSilentExitFixture(t)
	expectSilentExit(t, f.issue, 1)
	activity := dbfx.Insert(t, "activity_log", testutil.Cols{"workspace_id": testWorkspaceID, "issue_id": f.issue, "actor_type": "agent", "actor_id": f.agent,
		"action": "squad_leader_evaluated", "details": fmt.Sprintf(`{"task_id":%q,"outcome":"no_action"}`, f.task)})
	expectSilentExit(t, f.issue, 0)
	dbfx.Exec(t, "DELETE FROM activity_log WHERE id=$1", activity)
	for _, status := range []string{"done", "cancelled"} {
		dbfx.Exec(t, "UPDATE issue SET status=$2 WHERE id=$1", f.issue, status)
		expectSilentExit(t, f.issue, 0)
	}
	for _, category := range []string{"done", "closed"} {
		key := "silent_exit_" + category
		createTestCustomStatus(t, key, category)
		dbfx.Exec(t, "UPDATE issue SET status=$2 WHERE id=$1", f.issue, key)
		expectSilentExit(t, f.issue, 0)
	}
}

func TestSilentExitQueryHandoffReceipts(t *testing.T) {
	for _, tc := range []struct {
		name, status, receipt string
		want                  int
	}{
		{"queued coalesced", "queued", "planned", 0}, {"running coalesced", "running", "planned", 0},
		{"completed delivered", "completed", "delivered", 0}, {"completed undelivered", "completed", "planned", 1},
		{"cancelled undelivered", "cancelled", "planned", 1}, {"failed receiver", "failed", "delivered", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSilentExitFixture(t)
			receiver := dbfx.Agent(t, "tester", f.runtime)
			c := f.comment(t, fmt.Sprintf("done [@tester](mention://agent/%s)", receiver))
			cols := testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime, "status": tc.status,
				"delegated_from_task_id": testutil.Raw("gen_random_uuid()"), "coalesced_comment_ids": testutil.Raw("ARRAY['" + c + "']::uuid[]")}
			if tc.receipt == "delivered" {
				cols["delivered_comment_ids"] = testutil.Raw("ARRAY['" + c + "']::uuid[]")
			}
			dbfx.Task(t, receiver, cols)
			expectSilentExit(t, f.issue, tc.want)
		})
	}
}

func TestSilentExitQueryActiveTaskDefersPartialHandoffCheck(t *testing.T) {
	f := newSilentExitFixture(t)
	a := dbfx.Agent(t, "tester", f.runtime)
	b := dbfx.Agent(t, "helper", f.runtime)
	c := f.comment(t, fmt.Sprintf("[@tester](mention://agent/%s) [@helper](mention://agent/%s)", a, b))
	dbfx.Task(t, a, testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime, "status": "running", "delegated_from_task_id": f.task, "trigger_comment_id": c})
	notice := f.comment(t, "completed")
	d := f.delivery(t, notice, "independent-key", "sent")
	f.event(t, d, "completed")
	expectSilentExit(t, f.issue, 0)
}

func TestSilentExitQuerySharedWait(t *testing.T) {
	for _, tc := range []struct {
		name, event, status string
		related, humanReply bool
		want                int
	}{
		{"related wait", "approval_required", "sent", true, false, 0},
		{"failed notification", "approval_required", "failed", true, false, 1},
		{"ordinary progress", "progress", "sent", true, false, 1},
		{"unrelated wait", "approval_required", "sent", false, false, 1},
		{"new human input", "approval_required", "sent", true, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSilentExitFixture(t)
			sender := dbfx.Agent(t, "tester", f.runtime)
			source := dbfx.Task(t, sender, testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime, "status": "completed", "completed_at": testutil.Raw("now() - interval '30 minutes'")})
			c := dbfx.Comment(t, f.issue, "please approve", testutil.Cols{"author_type": "agent", "author_id": sender, "source_task_id": source})
			d := f.delivery(t, c, "opaque-operation-id", "sent")
			if tc.status != "sent" {
				dbfx.Exec(t, "UPDATE channel_delivery_message SET status=$2 WHERE delivery_id=$1", d, tc.status)
			}
			f.event(t, d, tc.event)
			if tc.related {
				dbfx.Exec(t, "UPDATE agent_task_queue SET trigger_comment_id=$2, delivered_comment_ids=ARRAY[$2::uuid] WHERE id=$1", f.task, c)
			}
			if tc.humanReply {
				dbfx.Comment(t, f.issue, "approved")
			}
			expectSilentExit(t, f.issue, tc.want)
		})
	}
}

func TestSilentExitQueryLegacyNotificationAndRetry(t *testing.T) {
	f := newSilentExitFixture(t)
	c := f.comment(t, "please approve")
	d := f.delivery(t, c, "workflow:approval_required:key=legacy", "sent")
	expectSilentExit(t, f.issue, 0)
	// Structured progress takes precedence over words in a transport key.
	f.event(t, d, "progress")
	expectSilentExit(t, f.issue, 1)
	dbfx.Exec(t, "DELETE FROM activity_log WHERE id=$1", d)
	for _, event := range []string{"human_required", "progress"} {
		err := testHandler.Queries.RecordChannelNotification(context.Background(), db.RecordChannelNotificationParams{
			DeliveryID: parseUUID(d), WorkspaceID: parseUUID(testWorkspaceID), IssueID: parseUUID(f.issue), AgentID: parseUUID(f.agent), Details: []byte(fmt.Sprintf(`{"event":%q}`, event)),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	expectSilentExit(t, f.issue, 0)
}

func TestSilentExitQueryGroupsOutstandingTasksAndRetriesFailedAlert(t *testing.T) {
	f := newSilentExitFixture(t)
	second := dbfx.Task(t, f.agent, testutil.Cols{"issue_id": f.issue, "runtime_id": f.runtime, "status": "completed", "completed_at": testutil.Raw("now()-interval '5 minutes'"), "delegated_from_task_id": testutil.Raw("gen_random_uuid()")})
	expectSilentExit(t, f.issue, 1)
	d := f.delivery(t, "", "task-watchdog:silent-exit:"+second, "failed")
	expectSilentExit(t, f.issue, 1)
	dbfx.Exec(t, "UPDATE channel_delivery_message SET status='sent' WHERE delivery_id=$1", d)
	expectSilentExit(t, f.issue, 0)
	// After the notified obligation resolves, a different outstanding task can surface.
	dbfx.Exec(t, "UPDATE agent_task_queue SET status='cancelled' WHERE id=$1", second)
	expectSilentExit(t, f.issue, 1)
}

func TestSilentExitWatchdogCommentsDoNotDispatch(t *testing.T) {
	f := newSilentExitFixture(t)
	issue, err := testHandler.Queries.GetIssue(context.Background(), parseUUID(f.issue))
	if err != nil {
		t.Fatal(err)
	}
	for _, author := range []string{"agent", "system"} {
		body := "⚠️ 工作流可能异常停止，请关注\n> [@worker](mention://agent/" + f.agent + ")"
		triggers, _ := testHandler.computeCommentAgentTriggers(context.Background(), issue, body, nil, author, f.agent, commentTriggerComputeOptions{})
		if len(triggers) != 0 {
			t.Fatalf("%s alert dispatched %d tasks", author, len(triggers))
		}
	}
	alert := dbfx.Comment(t, f.issue, "⚠️ 工作流可能异常停止，请关注", testutil.Cols{"author_type": "agent", "author_id": f.agent})
	dbfx.Exec(t, "UPDATE agent_task_queue SET trigger_comment_id=$2 WHERE id=$1", f.task, alert)
	expectSilentExit(t, f.issue, 0)
}

func TestSilentExitUserReplyAcceptsNativeDeliveryWithoutRequestKey(t *testing.T) {
	f := newSilentExitFixture(t)
	original := dbfx.Comment(t, f.issue, "question", testutil.Cols{"author_type": "agent", "author_id": f.agent})
	f.delivery(t, original, "original-question", "sent")
	reply := dbfx.Comment(t, f.issue, "answer", testutil.Cols{"parent_id": original})
	dbfx.Exec(t, "UPDATE agent_task_queue SET delegated_from_task_id=NULL, trigger_comment_id=$2 WHERE id=$1", f.task, reply)
	expectSilentExit(t, f.issue, 1)
	response := f.comment(t, "handled")
	delivery := f.delivery(t, response, "native-response", "sent")
	dbfx.Exec(t, "UPDATE channel_delivery SET request_key=NULL, kind='conversation_reply' WHERE id=$1", delivery)
	expectSilentExit(t, f.issue, 0)
}
