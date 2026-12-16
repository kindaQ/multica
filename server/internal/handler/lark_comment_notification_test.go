package handler

import (
	"github.com/jackc/pgx/v5/pgtype"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/integrations/channel"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
	"github.com/multica-ai/multica/server/internal/integrations/lark"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util/secretbox"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

type commentNotificationClient struct {
	lark.APIClient
	sends        int
	fail         bool
	body         string
	chat         lark.ChatID
	reply        lark.ReplyTarget
	store        *notificationTestStorage
	downloads    int
	failDownload bool
	files        int
	failFile     bool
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
	c.chat, c.reply = p.ChatID, p.ReplyTarget
	return c.send(p.Text)
}
func (c *commentNotificationClient) SendMarkdownCard(_ context.Context, p lark.SendMarkdownCardParams) (string, error) {
	c.chat, c.reply = p.ChatID, p.ReplyTarget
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
	client := &commentNotificationClient{store: &notificationTestStorage{data: map[string][]byte{}}}
	h := *testHandler
	h.LarkDelivery = lark.NewDeliveryService(testHandler.Queries, lark.NewChannelStore(testHandler.Queries), install, client, testPool, client.store)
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

func TestQuotedIssueNotificationRoutesByMessageID(t *testing.T) {
	f, h, _ := commentNotificationFixture(t)
	comment := f.comment(t, "Please confirm")
	callCommentNotification(t, h, f, map[string]any{"issue_id": f.issue, "comment_id": comment, "event": "approval_required"}, 200)

	var installationID, messageID string
	dbfx.QueryRow(t, `SELECT d.installation_id::text, m.channel_message_id
FROM channel_delivery d JOIN channel_delivery_message m ON d.id = m.delivery_id
WHERE m.source_comment_id = $1 AND m.status = 'sent' AND d.destination_chat_id IS NULL`, comment).Scan(&installationID, &messageID)
	inst := engine.ResolvedInstallation{
		ID: parseUUID(installationID), WorkspaceID: parseUUID(testWorkspaceID),
		TargetType: "agent", TargetID: parseUUID(f.agent),
	}
	resolver := lark.NewRouteResolver(lark.NewChannelStore(h.Queries))
	for _, chatType := range []channel.ChatType{channel.ChatTypeP2P, channel.ChatTypeGroup} {
		msg := channel.InboundMessage{
			Source:  channel.Source{ChatID: "oc_incoming", ChatType: chatType},
			ReplyTo: &channel.ReplyCtx{MessageID: messageID},
		}
		route, err := resolver.ResolveRoute(context.Background(), inst, engine.ResolvedIdentity{UserID: parseUUID(testUserID)}, msg)
		if err != nil || route.IssueID != parseUUID(f.issue) || route.ParentCommentID != parseUUID(comment) {
			t.Fatalf("%s quote: issue=%v parent=%v err=%v", chatType, route.IssueID, route.ParentCommentID, err)
		}
	}
}

func TestCommentNotificationRejectsInternalComments(t *testing.T) {
	for _, content := range []string{
		" \t/NOTE internal progress",
		"[@developer](mention://agent/11111111-1111-4111-8111-111111111111) Please implement",
		"[@team](mention://squad/22222222-2222-4222-8222-222222222222) Please review",
	} {
		t.Run(content, func(t *testing.T) {
			f, h, client := commentNotificationFixture(t)
			comment := f.comment(t, content)
			result := callCommentNotification(t, h, f, map[string]any{
				"issue_id": f.issue, "comment_id": comment, "idempotency_key": "internal-comment",
			}, 400)
			if result["error"] != lark.ErrInternalIssueComment.Error() {
				t.Fatalf("response = %v, want explicit internal-comment rejection", result)
			}
			if client.sends != 0 || client.files != 0 || client.downloads != 0 {
				t.Fatal("internal comment or its attachments were sent")
			}
			var body string
			if err := testPool.QueryRow(context.Background(), "SELECT content FROM comment WHERE id=$1", comment).Scan(&body); err != nil || body != content {
				t.Fatalf("original comment changed: content=%q error=%v", body, err)
			}
		})
	}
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

func TestWorkflowCheckCommentNotificationUsesIssueTopic(t *testing.T) {
	for _, existingTopic := range []bool{true, false} {
		t.Run(fmt.Sprintf("existing_topic=%t", existingTopic), func(t *testing.T) {
			f, h, client := commentNotificationFixture(t)
			var settings, installationID string
			dbfx.QueryRow(t, "SELECT settings::text FROM workspace WHERE id=$1", testWorkspaceID).Scan(&settings)
			dbfx.Cleanup(t, "UPDATE workspace SET settings=$2::jsonb WHERE id=$1", testWorkspaceID, settings)
			dbfx.Exec(t, `UPDATE workspace SET settings=settings || '{"feishu_issue_thread":{"enabled":true}}'::jsonb WHERE id=$1`, testWorkspaceID)
			dbfx.QueryRow(t, "SELECT id::text FROM channel_installation WHERE agent_id=$1 AND channel_type='feishu'", f.agent).Scan(&installationID)
			session := dbfx.ChatSession(t, f.agent)
			chat := "oc_check_" + f.issue
			dbfx.Insert(t, "channel_chat_session_binding", testutil.Cols{
				"chat_session_id": session, "installation_id": installationID, "channel_type": "feishu",
				"channel_chat_id": chat, "chat_type": "p2p", "agent_id": f.agent,
			})
			dbfx.Exec(t, "UPDATE issue SET origin_type='lark_chat',origin_id=$2 WHERE id=$1", f.issue, session)
			dbfx.Cleanup(t, "DELETE FROM issue_chat_thread WHERE issue_id=$1", f.issue)
			root, wantSends := "om_existing_root", 1
			if existingTopic {
				dbfx.Insert(t, "issue_chat_thread", testutil.Cols{
					"workspace_id": testWorkspaceID, "installation_id": installationID,
					"issue_id": f.issue, "chat_id": chat, "root_message_id": root,
				})
			} else {
				root, wantSends = "comment-notification-1", 2
			}
			comment := f.comment(t, "验收完成")
			dbfx.Exec(t, "UPDATE agent_task_queue SET status='completed' WHERE id=$1", f.task)
			dbfx.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", f.issue)
			if err := workflowCheckTestService().EnqueueWorkflowCheck(context.Background(), scanSilentExit(t, f.issue)[0]); err != nil {
				t.Fatal(err)
			}
			var checkTask string
			dbfx.QueryRow(t, "SELECT id::text FROM agent_task_queue WHERE trigger_evidence_kind='workflow_check' AND trigger_evidence_ref_id=$1", f.task).Scan(&checkTask)
			dbfx.Exec(t, "UPDATE agent_task_queue SET status='running' WHERE id=$1", checkTask)
			check := f
			check.task = checkTask
			body := map[string]any{"issue_id": f.issue, "comment_id": comment, "event": "completed"}
			callCommentNotification(t, h, check, body, 200)
			result := callCommentNotification(t, h, check, body, 200)
			if result["duplicate"] != true || client.sends != wantSends || string(client.chat) != chat || client.reply.MessageID != root || !client.reply.InThread {
				t.Fatalf("supplement result=%v sends=%d chat=%s reply=%+v", result, client.sends, client.chat, client.reply)
			}
			if count := dbfx.Count(t, "SELECT count(*) FROM comment WHERE issue_id=$1", f.issue); count != 1 {
				t.Fatalf("supplement added %d comments", count-1)
			}
			var source, savedRoot string
			dbfx.QueryRow(t, "SELECT source_task_id::text FROM comment WHERE id=$1", comment).Scan(&source)
			dbfx.QueryRow(t, "SELECT root_message_id FROM issue_chat_thread WHERE issue_id=$1", f.issue).Scan(&savedRoot)
			if source != f.task || savedRoot != root {
				t.Fatalf("source=%s root=%s", source, savedRoot)
			}
		})
	}
}

func TestProactiveNotificationUsesRecipientIssueConversation(t *testing.T) {
	for _, scenario := range []string{"existing_topic", "new_topic", "new_content", "newer_foreign_user", "foreign_user", "foreign_installation", "foreign_workspace", "foreign_issue", "group", "topic_disabled"} {
		t.Run(scenario, func(t *testing.T) {
			f, h, client := commentNotificationFixture(t)
			var settings, installationID string
			dbfx.QueryRow(t, "SELECT settings::text FROM workspace WHERE id=$1", testWorkspaceID).Scan(&settings)
			dbfx.Cleanup(t, "UPDATE workspace SET settings=$2::jsonb WHERE id=$1", testWorkspaceID, settings)
			dbfx.Exec(t, `UPDATE workspace SET settings=settings || '{"feishu_issue_thread":{"enabled":true}}'::jsonb WHERE id=$1`, testWorkspaceID)
			dbfx.QueryRow(t, "SELECT id::text FROM channel_installation WHERE agent_id=$1 AND channel_type='feishu'", f.agent).Scan(&installationID)
			chat, root := "oc_owner_"+f.issue, "om_root_"+f.issue
			cols := testutil.Cols{
				"workspace_id": testWorkspaceID, "installation_id": installationID, "channel_type": "feishu",
				"kind": "conversation_reply", "route_type": "issue", "reply_policy": "issue_route",
				"issue_id": f.issue, "source_user_id": testUserID, "destination_chat_id": chat, "chat_type": "p2p",
			}
			switch scenario {
			case "foreign_user":
				cols["source_user_id"] = testutil.Raw("gen_random_uuid()")
			case "foreign_installation":
				cols["installation_id"] = testutil.Raw("gen_random_uuid()")
			case "foreign_workspace":
				cols["workspace_id"] = testutil.Raw("gen_random_uuid()")
			case "foreign_issue":
				cols["issue_id"] = testutil.Raw("gen_random_uuid()")
			case "group":
				cols["chat_type"] = "group"
			case "topic_disabled":
				dbfx.Exec(t, `UPDATE workspace SET settings=settings || '{"feishu_issue_thread":{"enabled":false}}'::jsonb WHERE id=$1`, testWorkspaceID)
			}
			dbfx.Insert(t, "channel_delivery", cols)
			if scenario == "newer_foreign_user" {
				cols["source_user_id"] = testutil.Raw("gen_random_uuid()")
				cols["destination_chat_id"] = "oc_other"
				cols["created_at"] = testutil.Raw("now()+interval '1 second'")
				dbfx.Insert(t, "channel_delivery", cols)
			}
			dbfx.Cleanup(t, "DELETE FROM issue_chat_thread WHERE issue_id=$1", f.issue)
			if scenario != "new_topic" {
				dbfx.Insert(t, "issue_chat_thread", testutil.Cols{
					"workspace_id": testWorkspaceID, "installation_id": installationID,
					"issue_id": f.issue, "chat_id": chat, "root_message_id": root,
				})
			}
			body := map[string]any{"issue_id": f.issue, "event": "completed"}
			if scenario == "new_content" {
				body["content"], body["idempotency_key"] = "验证完成", "topic-"+f.issue
			} else {
				body["comment_id"] = f.comment(t, "验证完成")
			}
			callCommentNotification(t, h, f, body, 200)
			result := callCommentNotification(t, h, f, body, 200)
			wantTopic := scenario == "existing_topic" || scenario == "new_topic" || scenario == "new_content" || scenario == "newer_foreign_user"
			wantSends := 1
			if scenario == "new_topic" {
				root, wantSends = "comment-notification-1", 2
			}
			if client.sends != wantSends || result["duplicate"] != true {
				t.Fatalf("sends=%d want=%d result=%v", client.sends, wantSends, result)
			}
			if wantTopic {
				if string(client.chat) != chat || client.reply.MessageID != root || !client.reply.InThread {
					t.Fatalf("chat=%s reply=%+v, want recipient issue topic", client.chat, client.reply)
				}
			} else if client.chat != "" || client.reply.IsSet() {
				t.Fatalf("notification entered an ineligible conversation: chat=%s reply=%+v", client.chat, client.reply)
			}
		})
	}
}

type notificationTestStorage struct{ data map[string][]byte }

func (s *notificationTestStorage) Upload(_ context.Context, key string, data []byte, _, _ string) (string, error) {
	s.data[key] = data
	return "https://storage/" + key, nil
}
func (s *notificationTestStorage) KeyFromURL(link string) string {
	return strings.TrimPrefix(link, "https://storage/")
}
func (s *notificationTestStorage) GetReader(_ context.Context, key string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(s.data[key])), nil
}
func (c *commentNotificationClient) DownloadMessageResource(_ context.Context, _ lark.InstallationCredentials, p lark.DownloadResourceParams) (lark.DownloadedResource, error) {
	if p.MessageID == "" || p.FileKey == "" || p.Type != "image" {
		return lark.DownloadedResource{}, errors.New("missing sent message resource")
	}
	c.downloads++
	if c.failDownload {
		c.failDownload = false
		return lark.DownloadedResource{}, errors.New("image download failed")
	}
	return lark.DownloadedResource{Data: []byte("\x89PNG\r\n\x1a\nimage-data"), ContentType: "image/png"}, nil
}
func (c *commentNotificationClient) UploadMessageMedia(_ context.Context, p lark.UploadMediaParams) (string, error) {
	return "key_" + p.Filename, nil
}
func (c *commentNotificationClient) SendPostMessage(_ context.Context, p lark.SendPostParams) (string, error) {
	c.chat, c.reply = p.ChatID, p.ReplyTarget
	return c.send(p.PostJSON)
}
func (c *commentNotificationClient) SendFileMessage(_ context.Context, p lark.SendFileParams) (string, error) {
	c.files++
	if c.failFile {
		c.failFile = false
		return "", errors.New("temporary file failure")
	}
	return "file-" + p.FileKey, nil
}

func TestProactivePostPersistsImagesAndRetriesWithoutNewComments(t *testing.T) {
	f, h, client := commentNotificationFixture(t)
	dbfx.Cleanup(t, "DELETE FROM attachment WHERE issue_id=$1", f.issue)
	client.failDownload = true
	body := map[string]any{"issue_id": f.issue, "idempotency_key": "post-" + f.task, "post": map[string]any{"zh_cn": map[string]any{"content": [][]map[string]string{{{"tag": "text", "text": "图片结果"}}, {{"tag": "img", "image_key": "img_one"}}, {{"tag": "img", "image_key": "img_one"}}}}}}
	callCommentNotification(t, h, f, body, 502)
	if client.sends != 1 {
		t.Fatal("image persistence must use the sent message")
	}
	var pendingComment string
	dbfx.QueryRow(t, "SELECT id::text FROM comment WHERE issue_id=$1", f.issue).Scan(&pendingComment)
	callCommentNotification(t, h, f, map[string]any{"issue_id": f.issue, "comment_id": pendingComment}, 502)
	result := callCommentNotification(t, h, f, body, 200)
	if result["duplicate"] == true {
		t.Fatal("failed attempt marked duplicate")
	}
	result = callCommentNotification(t, h, f, body, 200)
	var count, attachments int
	var content, commentID string
	dbfx.QueryRow(t, "SELECT count(*) FROM comment WHERE issue_id=$1", f.issue).Scan(&count)
	dbfx.QueryRow(t, "SELECT count(*) FROM attachment WHERE issue_id=$1", f.issue).Scan(&attachments)
	dbfx.QueryRow(t, "SELECT id::text,content FROM comment WHERE issue_id=$1", f.issue).Scan(&commentID, &content)
	if count != 1 || attachments != 1 || client.sends != 1 || client.downloads != 2 || result["duplicate"] != true || strings.Contains(content, "[Image]") {
		t.Fatalf("comments=%d attachments=%d sends=%d downloads=%d body=%q duplicate=%v", count, attachments, client.sends, client.downloads, content, result["duplicate"])
	}
	var mapped string
	dbfx.QueryRow(t, "SELECT source_comment_id::text FROM channel_delivery_message WHERE channel_message_id=$1", result["message_id"]).Scan(&mapped)
	if mapped != commentID {
		t.Fatal("notification lost comment association")
	}
}

func TestSupplementIncludesImagesFilesAndRetriesOnlyFailedParts(t *testing.T) {
	f, h, client := commentNotificationFixture(t)
	comment := f.comment(t, "附件交付")
	for _, a := range []struct{ name, ct string }{{"photo.png", "image/png"}, {"report.pdf", "application/pdf"}} {
		client.store.data[a.name] = []byte("data")
		dbfx.Insert(t, "attachment", testutil.Cols{"workspace_id": testWorkspaceID, "issue_id": f.issue, "comment_id": comment, "uploader_type": "agent", "uploader_id": f.agent, "filename": a.name, "url": "https://storage/" + a.name, "content_type": a.ct, "size_bytes": 4})
	}
	client.failFile = true
	body := map[string]any{"issue_id": f.issue, "comment_id": comment}
	callCommentNotification(t, h, f, body, 502)
	result := callCommentNotification(t, h, f, body, 200)
	if result["duplicate"] == true {
		t.Fatal("partial failure marked duplicate")
	}
	result = callCommentNotification(t, h, f, body, 200)
	if client.sends != 1 || client.files != 2 || result["duplicate"] != true {
		t.Fatalf("body=%d files=%d result=%v", client.sends, client.files, result)
	}
	var count, receipts int
	dbfx.QueryRow(t, "SELECT count(*) FROM comment WHERE issue_id=$1", f.issue).Scan(&count)
	dbfx.QueryRow(t, "SELECT count(*) FROM channel_delivery_message WHERE source_comment_id=$1 AND status='sent'", comment).Scan(&receipts)
	if count != 1 || receipts != 2 {
		t.Fatalf("comments=%d receipts=%d", count, receipts)
	}
	if !strings.Contains(client.body, "key_photo.png") {
		t.Fatal("supplement has no image")
	}
}

func TestGroupCreatedIssueRepliesAndNotifications(t *testing.T) {
	for _, origin := range []string{"agent_create", "lark_chat"} {
		t.Run(origin, func(t *testing.T) {
			f, h, client := commentNotificationFixture(t)
			ctx := context.Background()
			var settings, installation string
			dbfx.QueryRow(t, "SELECT settings::text FROM workspace WHERE id=$1", testWorkspaceID).Scan(&settings)
			dbfx.Cleanup(t, "UPDATE workspace SET settings=$2::jsonb WHERE id=$1", testWorkspaceID, settings)
			dbfx.Exec(t, `UPDATE workspace SET settings=settings || '{"feishu_issue_thread":{"enabled":true}}'::jsonb WHERE id=$1`, testWorkspaceID)
			dbfx.QueryRow(t, "SELECT id::text FROM channel_installation WHERE agent_id=$1", f.agent).Scan(&installation)
			group, root := "oc_group_"+f.issue, "om_root_"+f.issue
			session := dbfx.ChatSession(t, f.agent)
			binding := dbfx.Insert(t, "channel_chat_session_binding", testutil.Cols{
				"chat_session_id": session, "installation_id": installation, "channel_type": "feishu",
				"channel_chat_id": group + ":agent:" + f.agent, "chat_type": "group", "agent_id": f.agent,
				"config": fmt.Sprintf(`{"chat_id":%q}`, group),
			})
			originID := session
			if origin == "agent_create" {
				originID = dbfx.Task(t, f.agent, testutil.Cols{"chat_session_id": session, "runtime_id": f.runtime, "status": "completed"})
				dbfx.InsertNoID(t, "channel_task_delivery", testutil.Cols{
					"task_id": originID, "binding_id": binding, "installation_id": installation, "channel_type": "feishu",
					"channel_chat_id": group + ":agent:" + f.agent, "chat_type": "group", "route_revision": 1,
					"config": fmt.Sprintf(`{"chat_id":%q}`, group),
				}, "task_id=$1", originID)
			}
			dbfx.Exec(t, "UPDATE issue SET origin_type=$2,origin_id=$3 WHERE id=$1", f.issue, origin, originID)
			dbfx.Insert(t, "issue_chat_thread", testutil.Cols{"workspace_id": testWorkspaceID, "installation_id": installation,
				"issue_id": f.issue, "chat_id": group, "root_message_id": root})
			dbfx.Insert(t, "channel_delivery", testutil.Cols{"workspace_id": testWorkspaceID, "installation_id": installation,
				"channel_type": "feishu", "kind": "conversation_reply", "route_type": "issue", "reply_policy": "issue_route",
				"issue_id": f.issue, "source_user_id": testUserID, "destination_chat_id": "oc_private", "chat_type": "p2p"})
			comment := f.comment(t, "准备评审")
			body := map[string]any{"issue_id": f.issue, "comment_id": comment, "event": "approval_required"}
			callCommentNotification(t, h, f, body, 200)
			callCommentNotification(t, h, f, body, 200)
			if client.sends != 1 || string(client.chat) != group || client.reply.MessageID != root || !client.reply.InThread {
				t.Fatalf("notification sends=%d chat=%s target=%+v", client.sends, client.chat, client.reply)
			}
			dbfx.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", f.issue)
			dbfx.Exec(t, "UPDATE agent_task_queue SET status='completed' WHERE id=$1", f.task)
			ingester := lark.NewIssueIngester(h.Queries, testPool, h.TaskService, nil, nil, nil)
			result, err := ingester.IngestIssueMessage(ctx, engine.IssueIngressParams{
				IssueID:      parseUUID(f.issue),
				Installation: engine.ResolvedInstallation{ID: parseUUID(installation), WorkspaceID: parseUUID(testWorkspaceID), AgentID: parseUUID(f.agent)},
				Sender:       engine.ResolvedIdentity{UserID: parseUUID(testUserID)},
				Message:      channel.InboundMessage{Text: "继续处理", MessageID: "om_private", Source: channel.Source{ChatID: "oc_private", ChatType: channel.ChatTypeP2P, ThreadID: "omt_private"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			deliveries, err := h.Queries.ListChannelDeliveriesByTask(ctx, result.TaskID)
			if err != nil || len(deliveries) != 1 {
				t.Fatalf("deliveries=%v err=%v", deliveries, err)
			}
			d := deliveries[0]
			if d.DestinationChatID.String != group || d.ChatType.String != "group" || d.DestinationThreadID.Valid || d.DestinationMessageID.Valid {
				t.Fatalf("reply destination=%+v", d)
			}
			_, err = h.Queries.TryClaimIssueChatThread(ctx, db.TryClaimIssueChatThreadParams{WorkspaceID: d.WorkspaceID, InstallationID: d.InstallationID, IssueID: d.IssueID, ChatID: "oc_private"})
			if !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("another conversation claimed the same issue: %v", err)
			}
		})
	}
}

type clarificationHistoryClient struct {
	lark.APIClient
	since string
	err   error
}

func (c *clarificationHistoryClient) DecryptAppSecret(lark.Installation) (string, error) {
	return "test", nil
}
func (c *clarificationHistoryClient) ListChatMessages(_ context.Context, _ lark.InstallationCredentials, p lark.ListMessagesParams) ([]lark.LarkMessage, error) {
	c.since = p.SinceMessageID
	if c.err != nil {
		return nil, c.err
	}
	return []lark.LarkMessage{{ThreadID: "topic", MessageID: "early-answer", MessageType: "text", SenderID: "pm",
		SenderType: "user", Content: `{"text":"保留历史成绩"}`, CreateTime: "1000"}}, nil
}
func (*clarificationHistoryClient) BatchGetUsers(context.Context, lark.InstallationCredentials, []string) (map[string]string, error) {
	return map[string]string{"pm": "产品"}, nil
}

func TestFeishuClarificationReachesTaskWithoutPostingDiscussion(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want []string
	}{
		{"full topic", nil, []string{"历史成绩如何处理？", "[产品]: 保留历史成绩"}},
		{"unavailable topic", errors.New("history unavailable"), []string{"history incomplete", "最近的一条答复"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f, h, _ := commentNotificationFixture(t)
			var installation string
			dbfx.QueryRow(t, "SELECT id::text FROM channel_installation WHERE agent_id=$1", f.agent).Scan(&installation)
			dbfx.Insert(t, "issue_chat_thread", testutil.Cols{"workspace_id": testWorkspaceID, "installation_id": installation,
				"issue_id": f.issue, "chat_id": "group", "root_message_id": "root"})
			question := f.comment(t, "历史成绩如何处理？")
			delivery := f.delivery(t, question, "question-notification", "sent")
			dbfx.Exec(t, "UPDATE channel_delivery SET installation_id=$2, destination_chat_id='group' WHERE id=$1", delivery, installation)
			dbfx.Exec(t, "UPDATE channel_delivery_message SET channel_message_id='sent-question',sent_at=now() WHERE delivery_id=$1", delivery)
			f.event(t, delivery, "human_required")
			dbfx.Exec(t, "UPDATE agent_task_queue SET status='completed' WHERE id=$1", f.task)
			dbfx.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", f.issue)
			client := &clarificationHistoryClient{err: tc.err}
			lm := lark.InboundMessage{ChatType: lark.ChatTypeGroup, ChatID: "group", ThreadID: "topic", RootID: "root",
				MessageID: "mention", AddressedToBot: true, CreateTime: strconv.FormatInt(time.Now().Add(time.Second).UnixMilli(), 10),
				CommandBody: "按答复更新 PRD", SelectedDiscussion: "https://example.test/prd", RecentDiscussion: "最近的一条答复"}
			raw, err := json.Marshal(lm)
			if err != nil {
				t.Fatal(err)
			}
			result, err := lark.NewIssueIngester(h.Queries, testPool, h.TaskService, nil, client, client).IngestIssueMessage(ctx, engine.IssueIngressParams{
				IssueID: parseUUID(f.issue), Installation: engine.ResolvedInstallation{ID: parseUUID(installation),
					WorkspaceID: parseUUID(testWorkspaceID), AgentID: parseUUID(f.agent), Platform: lark.Installation{}},
				Sender: engine.ResolvedIdentity{UserID: parseUUID(testUserID)}, Message: channel.InboundMessage{
					MessageID: lm.MessageID, Raw: raw, CommandText: lm.CommandBody, Source: channel.Source{ChatID: "group", ThreadID: "topic", ChatType: channel.ChatTypeGroup}},
			})
			if err != nil || client.since != "sent-question" {
				t.Fatalf("ingest=%+v question=%q err=%v", result, client.since, err)
			}
			comment, err := h.Queries.GetComment(ctx, result.CommentID)
			if err != nil || comment.Content != lm.CommandBody || dbfx.Count(t, "SELECT count(*) FROM comment WHERE issue_id=$1 AND author_type='member'", f.issue) != 1 {
				t.Fatalf("visible comment=%q err=%v", comment.Content, err)
			}
			publicJSON, err := json.Marshal(comment)
			if err != nil || strings.Contains(string(publicJSON), lm.SelectedDiscussion) {
				t.Fatal("discussion exposed in the comment response")
			}
			claim := claimCommentDeliveryFixture(t, commentDeliveryFixture{runtimeID: f.runtime}, protocol.DaemonCapabilityCoalescedCommentsV1)
			for _, text := range append([]string{lm.CommandBody, lm.SelectedDiscussion}, tc.want...) {
				if strings.Count(claim.TriggerCommentContent, text) != 1 {
					t.Fatalf("claim missing or duplicating %q: %q", text, claim.TriggerCommentContent)
				}
			}
		})
	}
}

func TestFeishuFileOnIssueCommentReachesAgent(t *testing.T) {
	for _, downloaded := range []bool{true, false} {
		t.Run(fmt.Sprintf("downloaded=%t", downloaded), func(t *testing.T) {
			ctx := context.Background()
			f, h, _ := commentNotificationFixture(t)
			var installation string
			dbfx.QueryRow(t, "SELECT id::text FROM channel_installation WHERE agent_id=$1", f.agent).Scan(&installation)
			dbfx.Exec(t, "UPDATE agent_task_queue SET status='completed' WHERE id=$1", f.task)
			dbfx.Cleanup(t, "DELETE FROM agent_task_queue WHERE issue_id=$1", f.issue)
			inst := engine.ResolvedInstallation{ID: parseUUID(installation), WorkspaceID: parseUUID(testWorkspaceID), AgentID: parseUUID(f.agent)}
			request := "请阅读这份文档"
			result, err := lark.NewIssueIngester(h.Queries, testPool, h.TaskService, nil, nil, nil).IngestIssueMessage(ctx, engine.IssueIngressParams{
				IssueID: parseUUID(f.issue), Installation: inst, Sender: engine.ResolvedIdentity{UserID: parseUUID(testUserID)}, MediaFireAt: time.Now().Add(time.Minute),
				Message: channel.InboundMessage{MessageID: "file-reply", CommandText: request, Source: channel.Source{ChatID: "group", ThreadID: "topic", ChatType: channel.ChatTypeGroup}},
			})
			if err != nil {
				t.Fatal(err)
			}
			task, err := h.Queries.GetAgentTask(ctx, result.TaskID)
			if err != nil || task.Status != "deferred" || !task.FireAt.Valid {
				t.Fatalf("task status=%s err=%v", task.Status, err)
			}
			in := engine.BindMediaInput{MessageID: result.CommentID, CommentID: result.CommentID, IssueID: parseUUID(f.issue), WorkspaceID: inst.WorkspaceID, Sender: parseUUID(testUserID)}
			dbfx.Cleanup(t, "DELETE FROM attachment WHERE comment_id=$1", result.CommentID)
			if downloaded {
				key := "workspaces/test/lark/" + uuidToString(result.CommentID)
				ref := channel.MediaRef{StorageKey: key, StorageURL: "https://example.test/" + key, Filename: "PRD.pdf", MimeType: "application/pdf", SizeBytes: 9, Type: channel.MsgTypeFile}
				dbfx.Exec(t, "INSERT INTO channel_media_pending_object(storage_key,workspace_id,chat_message_id,storage_url) VALUES ($1,$2,$3,$4)", key, testWorkspaceID, result.CommentID, ref.StorageURL)
				in.MediaRefs = []channel.MediaRef{ref}
			}
			binder := engine.NewChatSession(h.Queries, testPool, channel.TypeFeishu, engine.SessionTitles{})
			if err := binder.BindMediaRefs(ctx, in); err != nil {
				t.Fatal(err)
			}
			if err := h.TaskService.PromoteDeferredChannelIssueTask(ctx, result.TaskID); err != nil {
				t.Fatal(err)
			}
			comment, err := h.Queries.GetComment(ctx, result.CommentID)
			if err != nil || comment.Content != request || dbfx.Count(t, "SELECT count(*) FROM comment WHERE issue_id=$1 AND author_type='member'", f.issue) != 1 {
				t.Fatalf("visible comment=%q err=%v", comment.Content, err)
			}
			attachments, err := h.Queries.ListAttachmentsByComment(ctx, db.ListAttachmentsByCommentParams{CommentID: result.CommentID, WorkspaceID: inst.WorkspaceID})
			if err != nil {
				t.Fatal(err)
			}
			claim := claimCommentDeliveryFixture(t, commentDeliveryFixture{runtimeID: f.runtime}, protocol.DaemonCapabilityCoalescedCommentsV1)
			if downloaded {
				if len(attachments) != 1 || attachments[0].IssueID != in.IssueID || attachments[0].Filename != "PRD.pdf" || !strings.Contains(claim.TriggerCommentContent, "multica attachment download "+uuidToString(attachments[0].ID)) {
					t.Fatalf("refs=%v prompt=%q", attachments, claim.TriggerCommentContent)
				}
			} else if len(attachments) != 0 || !strings.Contains(claim.TriggerCommentContent, "attachment unavailable") {
				t.Fatalf("failed download refs=%v prompt=%q", attachments, claim.TriggerCommentContent)
			}
		})
	}
}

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

func (f silentExitFixture) comment(t *testing.T, content string) string {
	return dbfx.Comment(t, f.issue, content, testutil.Cols{"author_type": "agent", "author_id": f.agent, "source_task_id": f.task})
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
