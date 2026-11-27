package handler

import (
	"context"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/integrations/lark"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

func TestFeishuCommentForwardAndSupplementOverlap(t *testing.T) {
	for _, first := range []string{"forward", "supplement"} {
		t.Run(first, func(t *testing.T) {
			f, h, client := commentNotificationFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			var inst string
			dbfx.QueryRow(t, "SELECT id FROM channel_installation WHERE agent_id=$1", f.agent).Scan(&inst)
			dbfx.Insert(t, "channel_delivery", testutil.Cols{"workspace_id": testWorkspaceID, "installation_id": inst,
				"task_id": f.task, "issue_id": f.issue, "agent_id": f.agent, "channel_type": "feishu",
				"kind": "conversation_reply", "route_type": "issue", "reply_policy": "issue_route", "destination_channel_user_id": "test-user"})
			comment := f.comment(t, "Please confirm")
			dbfx.Cleanup(t, "DELETE FROM channel_delivery_message WHERE source_comment_id=$1", comment)
			bus := events.New()
			patcher := lark.NewPatcher(lark.NewChannelStore(h.Queries), &clarificationHistoryClient{}, client, lark.PatcherConfig{CommentTransactions: testPool})
			patcher.Register(bus)
			forward := func() {
				bus.Publish(events.Event{Type: protocol.EventCommentCreated, WorkspaceID: testWorkspaceID, TaskID: f.task,
					Payload: map[string]any{"comment": map[string]any{"id": comment, "type": "comment", "author_type": "agent", "content": "Please confirm", "source_task_id": f.task}}})
			}
			done := make(chan error, 1)
			supplement := func() {
				go func() {
					_, err := h.LarkDelivery.Push(ctx, lark.ProactivePushParams{WorkspaceID: parseUUID(testWorkspaceID),
						IssueID: parseUUID(f.issue), AgentID: parseUUID(f.agent), SourceTaskID: parseUUID(f.task), CommentID: parseUUID(comment)})
					done <- err
				}()
			}

			// Hold the comment while both production entry points enter the send path.
			tx, err := testPool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			const hold = "SELECT id FROM comment WHERE id=$1 FOR UPDATE"
			if _, err = tx.Exec(ctx, hold, comment); err != nil {
				t.Fatal(err)
			}
			start, next := forward, supplement
			if first == "supplement" {
				start, next = supplement, forward
			}
			for i, launch := range []func(){start, next} {
				launch()
				for {
					var waiting int
					err = testPool.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '-- name: GetCommentForNotificationUpdate%'").Scan(&waiting)
					if err != nil {
						t.Fatalf("waiting for sender %d: %v", i+1, err)
					}
					if waiting >= i+1 {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
			if err = tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err = <-done; err != nil {
				t.Fatal(err)
			}
			// Wait behind the already queued automatic forward before checking receipts.
			if _, err = testPool.Exec(ctx, hold, comment); err != nil {
				t.Fatal(err)
			}
			if got := dbfx.Count(t, "SELECT count(*) FROM channel_delivery_message WHERE source_comment_id=$1 AND status='sent'", comment); got != 1 || client.sends != 1 {
				t.Fatalf("sent receipts=%d Feishu sends=%d", got, client.sends)
			}
		})
	}
}
