package handler

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/multica-ai/multica/server/internal/integrations/lark"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util/secretbox"
)

type commentNotificationClient struct {
	lark.APIClient
	sends int
	fail  bool
	body  string
}

func (c *commentNotificationClient) send(body string) (string, error) {
	c.sends++
	c.body = body
	if c.fail {
		return "", errors.New("test send unavailable")
	}
	return fmt.Sprintf("comment-notification-%d", c.sends), nil
}
func (c *commentNotificationClient) SendTextMessage(_ context.Context, p lark.SendTextParams) (string, error) {
	return c.send(p.Text)
}
func (c *commentNotificationClient) SendMarkdownCard(_ context.Context, p lark.SendMarkdownCardParams) (string, error) {
	return c.send(p.Markdown)
}

func commentNotificationFixture(t *testing.T) (silentExitFixture, *Handler, *commentNotificationClient) {
	t.Helper()
	f := newSilentExitFixture(t)
	dbfx.Exec(t, "UPDATE agent_task_queue SET status='running' WHERE id=$1", f.task)
	dbfx.Cleanup(t, "DELETE FROM comment WHERE issue_id=$1", f.issue)
	dbfx.Cleanup(t, "DELETE FROM activity_log WHERE issue_id=$1", f.issue)
	dbfx.Cleanup(t, "DELETE FROM channel_delivery WHERE issue_id=$1", f.issue)
	dbfx.Cleanup(t, "DELETE FROM channel_delivery_message WHERE delivery_id IN (SELECT id FROM channel_delivery WHERE issue_id=$1)", f.issue)
	box, err := secretbox.New(make([]byte, secretbox.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	install, err := lark.NewInstallationService(testHandler.Queries, box)
	if err != nil {
		t.Fatal(err)
	}
	inst, err := install.Upsert(context.Background(), lark.InstallationParams{WorkspaceID: parseUUID(testWorkspaceID), AgentID: parseUUID(f.agent), InstallerUserID: parseUUID(testUserID), AppID: "comment-" + f.task, AppSecret: "test-only", BotOpenID: "test-bot"})
	if err != nil {
		t.Fatal(err)
	}
	dbfx.Cleanup(t, "DELETE FROM channel_installation WHERE id=$1", inst.ID)
	dbfx.Insert(t, "channel_user_binding", testutil.Cols{"workspace_id": testWorkspaceID, "multica_user_id": testUserID, "installation_id": inst.ID, "channel_type": "feishu", "channel_user_id": "test-user"})
	client := &commentNotificationClient{}
	h := *testHandler
	h.LarkDelivery = lark.NewDeliveryService(testHandler.Queries, lark.NewChannelStore(testHandler.Queries), install, client, testPool)
	return f, &h, client
}

func callCommentNotification(t *testing.T, h *Handler, f silentExitFixture, body map[string]any, status int) map[string]any {
	t.Helper()
	r := withURLParam(newRequest("POST", "/lark/deliveries", body), "id", testWorkspaceID)
	r.Header.Set("X-Agent-ID", f.agent)
	r.Header.Set("X-Task-ID", f.task)
	var result map[string]any
	testutil.Call(t, h.CreateLarkDelivery, r).Want(status).JSON(&result)
	return result
}

func TestCommentNotificationSupplementAndConcurrentDedup(t *testing.T) {
	f, h, client := commentNotificationFixture(t)
	comment := f.comment(t, "验收通过，交付版本 abc123")
	p := lark.ProactivePushParams{WorkspaceID: parseUUID(testWorkspaceID), AgentID: parseUUID(f.agent), IssueID: parseUUID(f.issue), SourceTaskID: parseUUID(f.task), CommentID: parseUUID(comment), Event: "completed"}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := h.LarkDelivery.Push(context.Background(), p); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if client.sends != 1 {
		t.Fatalf("sends=%d", client.sends)
	}
	result := callCommentNotification(t, h, f, map[string]any{"issue_id": f.issue, "comment_id": comment, "event": "completed", "idempotency_key": "a-different-key"}, 200)
	if result["duplicate"] != true || client.sends != 1 {
		t.Fatalf("duplicate supplement=%v sends=%d", result, client.sends)
	}
	var count int
	var body, author, source, parent, route, reply string
	dbfx.QueryRow(t, "SELECT count(*) FROM comment WHERE issue_id=$1", f.issue).Scan(&count)
	if count != 1 {
		t.Fatalf("supplement added %d comments", count-1)
	}
	dbfx.QueryRow(t, `SELECT c.content,c.author_id::text,c.source_task_id::text,m.source_comment_id::text,d.route_type,d.reply_policy
 FROM comment c JOIN channel_delivery_message m ON m.source_comment_id=c.id JOIN channel_delivery d ON d.id=m.delivery_id WHERE c.id=$1`, comment).Scan(&body, &author, &source, &parent, &route, &reply)
	if body != "验收通过，交付版本 abc123" || author != f.agent || source != f.task || parent != comment || route != "issue" || reply != "issue_route" {
		t.Fatalf("comment/route changed: %s %s %s %s %s %s", body, author, source, parent, route, reply)
	}
}

func TestCommentNotificationRetriesFailedOriginalWithoutAnotherComment(t *testing.T) {
	f, h, client := commentNotificationFixture(t)
	client.fail = true
	callCommentNotification(t, h, f, map[string]any{"issue_id": f.issue, "content": "请确认归档内容", "event": "approval_required", "idempotency_key": "original-" + f.task}, 502)
	var comment string
	dbfx.QueryRow(t, "SELECT id::text FROM comment WHERE issue_id=$1", f.issue).Scan(&comment)
	client.fail = false
	callCommentNotification(t, h, f, map[string]any{"issue_id": f.issue, "comment_id": comment, "event": "approval_required"}, 200)
	callCommentNotification(t, h, f, map[string]any{"issue_id": f.issue, "comment_id": comment, "event": "approval_required"}, 200)
	var comments, deliveries int
	dbfx.QueryRow(t, "SELECT count(*) FROM comment WHERE issue_id=$1", f.issue).Scan(&comments)
	dbfx.QueryRow(t, "SELECT count(*) FROM channel_delivery WHERE issue_id=$1", f.issue).Scan(&deliveries)
	if comments != 1 || deliveries != 1 || client.sends != 2 {
		t.Fatalf("comments=%d deliveries=%d sends=%d", comments, deliveries, client.sends)
	}
}

func TestCommentNotificationRejectsWrongSourceWithoutSending(t *testing.T) {
	f, h, client := commentNotificationFixture(t)
	member := dbfx.Comment(t, f.issue, "human input")
	otherIssue := dbfx.Issue(t, "unrelated")
	other := dbfx.Comment(t, otherIssue, "other output", testutil.Cols{"author_type": "agent", "author_id": f.agent})
	valid := f.comment(t, "saved result")
	for _, body := range []map[string]any{
		{"issue_id": f.issue, "comment_id": member},
		{"issue_id": f.issue, "comment_id": other},
		{"issue_id": otherIssue, "comment_id": other},
		{"issue_id": f.issue, "comment_id": "bad-id"},
		{"issue_id": f.issue, "comment_id": valid, "content": "replacement"},
		{"issue_id": f.issue, "comment_id": valid, "parent_id": member},
	} {
		callCommentNotification(t, h, f, body, 400)
	}
	if client.sends != 0 {
		t.Fatal("invalid source was sent")
	}
}
