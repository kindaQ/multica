package lark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type attachmentDeliveryQueries struct {
	*fakeIssueDeliveryQueries
	attachments []db.Attachment
	lookup      db.ListAttachmentsByCommentParams
	messages    map[string]db.ChannelDeliveryMessage
}

func (q *attachmentDeliveryQueries) ListAttachmentsByComment(_ context.Context, arg db.ListAttachmentsByCommentParams) ([]db.Attachment, error) {
	q.lookup = arg
	return q.attachments, nil
}

func (q *attachmentDeliveryQueries) CreateChannelDeliveryMessage(_ context.Context, arg db.CreateChannelDeliveryMessageParams) (db.ChannelDeliveryMessage, error) {
	if m, ok := q.messages[arg.IdempotencyKey]; ok {
		return m, nil
	}
	m := db.ChannelDeliveryMessage{ID: pgtype.UUID{Bytes: [16]byte{byte(len(q.messages) + 1)}, Valid: true}, DeliveryID: arg.DeliveryID, SourceCommentID: arg.SourceCommentID, IdempotencyKey: arg.IdempotencyKey, Ordinal: arg.Ordinal, Status: "pending"}
	q.messages[arg.IdempotencyKey] = m
	return m, nil
}

func (q *attachmentDeliveryQueries) MarkChannelDeliveryMessageSent(_ context.Context, arg db.MarkChannelDeliveryMessageSentParams) (int64, error) {
	for k, m := range q.messages {
		if m.ID == arg.ID {
			m.Status = "sent"
			m.ChannelMessageID = arg.ChannelMessageID
			q.messages[k] = m
			return 1, nil
		}
	}
	return 0, errors.New("message not found")
}

func (q *attachmentDeliveryQueries) MarkChannelDeliveryMessageFailed(_ context.Context, arg db.MarkChannelDeliveryMessageFailedParams) (int64, error) {
	for k, m := range q.messages {
		if m.ID == arg.ID {
			m.Status = "failed"
			m.LastError = arg.LastError
			q.messages[k] = m
			return 1, nil
		}
	}
	return 0, errors.New("message not found")
}

type attachmentAPI struct {
	*fakeAPIClient
	uploads  []UploadMediaParams
	posts    []SendPostParams
	files    []SendFileParams
	failFile string
}

func (a *attachmentAPI) UploadMessageMedia(_ context.Context, p UploadMediaParams) (string, error) {
	a.uploads = append(a.uploads, p)
	return "key_" + p.Filename, nil
}
func (a *attachmentAPI) SendPostMessage(_ context.Context, p SendPostParams) (string, error) {
	a.posts = append(a.posts, p)
	return "om_body", nil
}
func (a *attachmentAPI) SendFileMessage(_ context.Context, p SendFileParams) (string, error) {
	a.files = append(a.files, p)
	if p.FileKey == a.failFile {
		a.failFile = ""
		return "", errors.New("temporary send failure")
	}
	return "om_" + p.FileKey, nil
}

type attachmentStorage struct {
	fail  bool
	reads []string
}

func (s *attachmentStorage) KeyFromURL(url string) string {
	return strings.TrimPrefix(url, "https://storage/")
}
func (s *attachmentStorage) GetReader(_ context.Context, key string) (io.ReadCloser, error) {
	s.reads = append(s.reads, key)
	if s.fail {
		return nil, errors.New("storage unavailable")
	}
	return io.NopCloser(strings.NewReader("data")), nil
}

func attachmentFixture(t *testing.T) (*Patcher, *attachmentDeliveryQueries, *attachmentAPI, *attachmentStorage, events.Event) {
	t.Helper()
	p, base, fake := newTestPatcher(t)
	fake.mdCardReturn = "lark_card_msg_1"
	ws := uuidFromString(t, "11111111-1111-4111-8111-111111111111")
	issue := uuidFromString(t, "22222222-2222-4222-8222-222222222222")
	comment := uuidFromString(t, "33333333-3333-4333-8333-333333333333")
	task := uuidFromString(t, "44444444-4444-4444-8444-444444444444")
	delivery := db.ChannelDelivery{ID: issue, WorkspaceID: ws, IssueID: issue, TaskID: task, InstallationID: base.installation.ID, ChannelType: channelTypeFeishu, RouteType: "issue", Status: "pending", DestinationChatID: textOrNull("oc_chat"), DestinationMessageID: textOrNull("om_original"), DestinationThreadID: textOrNull("omt_original")}
	q := &attachmentDeliveryQueries{fakeIssueDeliveryQueries: &fakeIssueDeliveryQueries{fakePatcherQueries: base, deliveries: []db.ChannelDelivery{delivery}}, messages: make(map[string]db.ChannelDeliveryMessage)}
	for i, name := range []string{"first.jpg", "second.png", "报告.pdf", "data.csv"} {
		ct := []string{"image/jpeg", "image/png", "application/pdf", "text/csv"}[i]
		q.attachments = append(q.attachments, db.Attachment{ID: pgtype.UUID{Bytes: [16]byte{byte(i + 10)}, Valid: true}, WorkspaceID: ws, IssueID: issue, CommentID: comment, Filename: name, ContentType: ct, SizeBytes: 4, Url: "https://storage/" + name})
	}
	api := &attachmentAPI{fakeAPIClient: fake}
	store := &attachmentStorage{}
	p.queries, p.client, p.cfg.AttachmentStorage = q, api, store
	event := events.Event{Payload: map[string]any{"comment": map[string]any{"id": uuidString(comment), "source_task_id": uuidString(task), "content": "**查询结果**", "author_type": "agent", "type": "comment"}}}
	return p, q, api, store, event
}

func TestCommentAttachmentsPartialRetryAndQuotedFile(t *testing.T) {
	p, q, api, store, event := attachmentFixture(t)
	api.failFile = "key_data.csv"
	if err := p.processIssueComment(context.Background(), event); err == nil {
		t.Fatal("expected partial file failure")
	}
	if len(api.posts) != 1 || len(api.files) != 2 {
		t.Fatalf("posts/files = %d/%d", len(api.posts), len(api.files))
	}
	if err := p.processIssueComment(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if err := p.processIssueComment(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if len(api.posts) != 1 || len(api.files) != 3 || len(store.reads) != 5 {
		t.Fatalf("retry resent successful parts: posts=%d files=%d reads=%v", len(api.posts), len(api.files), store.reads)
	}
	if q.lookup.WorkspaceID != q.deliveries[0].WorkspaceID || q.lookup.CommentID != q.attachments[0].CommentID {
		t.Fatal("unscoped attachment read")
	}
	var post struct {
		Chinese struct {
			Content [][]map[string]string `json:"content"`
		} `json:"zh_cn"`
	}
	if err := json.Unmarshal([]byte(api.posts[0].PostJSON), &post); err != nil {
		t.Fatal(err)
	}
	rows := post.Chinese.Content
	if len(rows) != 3 || rows[0][0]["tag"] != "md" || !strings.Contains(rows[0][0]["text"], "**查询结果**") || rows[1][0]["image_key"] != "key_first.jpg" || rows[2][0]["image_key"] != "key_second.png" {
		t.Fatalf("post = %s", api.posts[0].PostJSON)
	}
	if api.posts[0].ReplyTarget.MessageID != "om_original" || !api.posts[0].ReplyTarget.InThread {
		t.Fatal("post left the original topic")
	}
	for _, f := range api.files {
		if f.ReplyTarget.MessageID != "om_body" || !f.ReplyTarget.InThread || f.UUID == "" {
			t.Fatalf("file routing = %+v", f)
		}
	}
	if api.files[1].UUID != api.files[2].UUID || api.files[0].UUID == api.files[1].UUID {
		t.Fatal("file request identity changed on retry or collides")
	}
	var messages []db.ChannelDeliveryMessage
	for _, m := range q.messages {
		if m.Status != "sent" || m.SourceCommentID != q.attachments[0].CommentID {
			t.Fatalf("bad receipt: %+v", m)
		}
		messages = append(messages, m)
	}
	for _, id := range []string{"om_body", "om_key_报告.pdf", "om_key_data.csv"} {
		if got := quotedDeliverySourceCommentID(messages, id); got != q.attachments[0].CommentID {
			t.Fatalf("reply to %s resolves to %v", id, got)
		}
	}
}

func TestCommentAttachmentGuards(t *testing.T) {
	for _, mode := range []string{"storage failure", "wrong owner", "internal note", "agent handoff", "squad handoff", "proactive"} {
		t.Run(mode, func(t *testing.T) {
			p, q, api, store, event := attachmentFixture(t)
			switch mode {
			case "storage failure":
				store.fail = true
			case "wrong owner":
				q.attachments[0].WorkspaceID = pgtype.UUID{}
			case "internal note":
				event.Payload.(map[string]any)["comment"].(map[string]any)["content"] = "/note internal"
			case "agent handoff":
				event.Payload.(map[string]any)["comment"].(map[string]any)["content"] = "[@developer](mention://agent/11111111-1111-4111-8111-111111111111) Review these files"
			case "squad handoff":
				event.Payload.(map[string]any)["comment"].(map[string]any)["content"] = "[@team](mention://squad/22222222-2222-4222-8222-222222222222) Review these files"
			case "proactive":
				q.commentDelivered = true
			}
			err := p.processIssueComment(context.Background(), event)
			if (mode == "storage failure" || mode == "wrong owner") && err == nil {
				t.Fatal("expected error")
			}
			if len(api.posts)+len(api.files) != 0 {
				t.Fatal("unexpected send")
			}
		})
	}
}

func TestInlineCommentImageFormats(t *testing.T) {
	for _, tc := range []struct {
		mime   string
		size   int64
		inline bool
	}{
		{"image/jpeg", 1024, true}, {"image/png; charset=binary", 1024, true}, {"image/svg+xml", 1024, false}, {"image/png", maxOutboundImageBytes + 1, false}, {"application/pdf", 1024, false}, {"image/png", 0, false},
	} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			if got := inlineCommentImage(db.Attachment{ContentType: tc.mime, SizeBytes: tc.size}); got != tc.inline {
				t.Fatalf("inline=%v", got)
			}
		})
	}
}

func TestCommentWithOnlyImages(t *testing.T) {
	p, q, api, _, event := attachmentFixture(t)
	q.attachments = q.attachments[:1]
	event.Payload.(map[string]any)["comment"].(map[string]any)["content"] = ""
	if err := p.processIssueComment(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if len(api.posts) != 1 || len(api.files) != 0 {
		t.Fatal("image-only comment was not delivered as a post")
	}
}

func TestCommentDeliveryAutomaticallyRetriesFailedFile(t *testing.T) {
	p, q, api, _, event := attachmentFixture(t)
	api.failFile = "key_报告.pdf"
	p.deliverComment(event)
	if len(api.posts) != 1 || len(api.files) != 3 {
		t.Fatalf("posts=%d files=%d", len(api.posts), len(api.files))
	}
	if api.files[1].FileKey != "key_data.csv" || api.files[2].FileKey != "key_报告.pdf" {
		t.Fatal("a failed file blocked later files or the retry repeated a successful file")
	}
	for _, m := range q.messages {
		if m.Status != "sent" {
			t.Fatalf("unfinished part: %+v", m)
		}
	}
}

func TestFileOnlyCommentKeepsTextAndUnsupportedImage(t *testing.T) {
	p, q, api, _, event := attachmentFixture(t)
	q.attachments = q.attachments[:1]
	q.attachments[0].ContentType = "image/svg+xml"
	q.attachments[0].Filename = "diagram.svg"
	if err := p.processIssueComment(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if len(api.posts) != 0 || len(api.mdCardSent) != 1 || len(api.files) != 1 || api.uploads[0].Image {
		t.Fatal("unsupported inline image should be delivered as a file after the text")
	}
	if api.files[0].ReplyTarget.MessageID != "lark_card_msg_1" {
		t.Fatalf("file target=%+v", api.files[0].ReplyTarget)
	}
}

func TestPartialCommentDeliveryDoesNotSuppressRemainingAttachments(t *testing.T) {
	pool := channelScopeTestDB(t)
	f := testutil.New(pool, "", "")
	q := db.New(pool)
	commentID := uuidFromString(t, uuid.NewString())
	deliveryID := uuid.NewString()
	for i, status := range []string{"sent", "failed", "pending"} {
		f.Insert(t, "channel_delivery_message", testutil.Cols{
			"delivery_id": deliveryID, "source_comment_id": uuidString(commentID),
			"idempotency_key": fmt.Sprintf("comment:%s:part:%d", uuidString(commentID), i), "status": status,
		})
	}
	if skip, err := q.CommentHasProactiveDeliveryMessage(context.Background(), commentID); err != nil || skip {
		t.Fatalf("automatic partial delivery suppresses retry: skip=%v err=%v", skip, err)
	}
	f.Insert(t, "channel_delivery_message", testutil.Cols{
		"delivery_id": deliveryID, "source_comment_id": uuidString(commentID),
		"idempotency_key": "proactive:notification", "status": "pending",
	})
	if skip, err := q.CommentHasProactiveDeliveryMessage(context.Background(), commentID); err != nil || !skip {
		t.Fatalf("proactive notification must retain ownership: skip=%v err=%v", skip, err)
	}
}

func (q *attachmentDeliveryQueries) GetOrCreateChannelDelivery(_ context.Context, _ db.GetOrCreateChannelDeliveryParams) (db.GetOrCreateChannelDeliveryRow, error) {
	return db.GetOrCreateChannelDeliveryRow{}, nil
}
func (q *attachmentDeliveryQueries) ListChannelDeliveriesByTask(_ context.Context, _ pgtype.UUID) ([]db.ChannelDelivery, error) {
	return nil, nil
}
func (q *attachmentDeliveryQueries) SetChannelDeliveryStatus(_ context.Context, arg db.SetChannelDeliveryStatusParams) (int64, error) {
	return 1, nil
}
