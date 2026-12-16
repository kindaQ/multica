package handler

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/lark"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util/secretbox"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type watchdogDeliveryClient struct {
	lark.APIClient
	sends  int
	prefix string
}

func (c *watchdogDeliveryClient) SendTextMessage(context.Context, lark.SendTextParams) (string, error) {
	c.sends++
	return fmt.Sprintf("watchdog-%s-%d", c.prefix, c.sends), nil
}
func (c *watchdogDeliveryClient) SendMarkdownCard(context.Context, lark.SendMarkdownCardParams) (string, error) {
	c.sends++
	return fmt.Sprintf("watchdog-%s-%d", c.prefix, c.sends), nil
}

func TestSilentExitRealDeliveryKeepsSystemAuthorAndReplyRoute(t *testing.T) {
	ctx := context.Background()
	f := newSilentExitFixture(t)
	dbfx.Cleanup(t, "DELETE FROM comment WHERE issue_id=$1", f.issue)
	dbfx.Cleanup(t, "DELETE FROM activity_log WHERE issue_id=$1", f.issue)
	dbfx.Cleanup(t, "DELETE FROM channel_delivery WHERE issue_id=$1", f.issue)
	dbfx.Cleanup(t, "DELETE FROM channel_delivery_message WHERE delivery_id IN (SELECT id FROM channel_delivery WHERE issue_id=$1)", f.issue)
	dbfx.Exec(t, "UPDATE agent_task_queue SET status='running' WHERE id=$1", f.task)
	box, err := secretbox.New(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	install, err := lark.NewInstallationService(testHandler.Queries, box)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := install.Upsert(ctx, lark.InstallationParams{
		WorkspaceID: parseUUID(testWorkspaceID), AgentID: parseUUID(f.agent), InstallerUserID: parseUUID(testUserID),
		AppID: "watchdog-" + f.task, AppSecret: "test-only", BotOpenID: "test-bot",
	})
	if err != nil {
		t.Fatal(err)
	}
	dbfx.Cleanup(t, "DELETE FROM channel_installation WHERE id=$1", inst.ID)
	dbfx.Insert(t, "channel_user_binding", testutil.Cols{"workspace_id": testWorkspaceID, "multica_user_id": testUserID,
		"installation_id": inst.ID, "channel_type": "feishu", "channel_user_id": "test-user"})
	client := &watchdogDeliveryClient{prefix: f.task}
	delivery := lark.NewDeliveryService(testHandler.Queries, lark.NewChannelStore(testHandler.Queries), install, client, testPool, nil)
	// Agent requests reach the real service through the authenticated endpoint.
	h := *testHandler
	h.LarkDelivery = delivery
	request := func(event string) {
		t.Helper()
		r := withURLParam(newRequest("POST", "/lark/deliveries", map[string]any{
			"issue_id": f.issue, "content": "please approve", "event": event, "idempotency_key": "opaque-key-" + f.task, "reply_policy": "issue_route",
		}), "id", testWorkspaceID)
		r.Header.Set("X-Agent-ID", f.agent)
		r.Header.Set("X-Task-ID", f.task)
		w := httptest.NewRecorder()
		h.CreateLarkDelivery(w, r)
		if w.Code != 200 {
			t.Fatalf("delivery status %d: %s", w.Code, w.Body.String())
		}
	}
	request("approval_required")
	request("progress")
	if client.sends != 1 {
		t.Fatalf("retry sends=%d", client.sends)
	}
	var event, author string
	dbfx.QueryRow(t, `SELECT a.details->>'event',c.author_type FROM channel_delivery d
        JOIN activity_log a ON a.id=d.id JOIN channel_delivery_message m ON m.delivery_id=d.id
        JOIN comment c ON c.id=m.source_comment_id WHERE d.issue_id=$1`, f.issue).Scan(&event, &author)
	if event != "approval_required" || author != "agent" {
		t.Fatalf("event=%s author=%s", event, author)
	}
	visible, err := testHandler.Queries.ListActivitiesForIssue(ctx, db.ListActivitiesForIssueParams{IssueID: parseUUID(f.issue), Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range visible {
		if a.Action == "channel_notification" {
			t.Fatal("internal notification event leaked into timeline")
		}
	}

	parent := f.comment(t, "handoff")
	pushed, err := delivery.Push(ctx, lark.ProactivePushParams{
		WorkspaceID: parseUUID(testWorkspaceID), AgentID: parseUUID(f.agent), IssueID: parseUUID(f.issue), SourceTaskID: parseUUID(f.task),
		ParentCommentID: parseUUID(parent), Content: "⚠️ 工作流可能异常停止，请关注", ReplyPolicy: "issue_route",
		IdempotencyKey: "task-watchdog:silent-exit:" + f.task, SystemNotification: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	var source, parentID, agentID pgtype.UUID
	var route string
	dbfx.QueryRow(t, `SELECT c.author_type,c.source_task_id,c.parent_id,d.agent_id,d.reply_policy FROM channel_delivery d
        JOIN channel_delivery_message m ON m.delivery_id=d.id JOIN comment c ON c.id=m.source_comment_id
        WHERE d.id=$1`, pushed.DeliveryID).Scan(&author, &source, &parentID, &agentID, &route)
	if author != "system" || source != parseUUID(f.task) || parentID != parseUUID(parent) || agentID != parseUUID(f.agent) || route != "issue_route" {
		t.Fatalf("system alert lost reply provenance: author=%s route=%s source=%v parent=%v agent=%v", author, route, source, parentID, agentID)
	}
}
