package lark

import (
	"github.com/jackc/pgx/v5/pgtype"
	"context"
	"encoding/json"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"strings"
	"testing"
)

func TestPostCommentContentPreservesTextAndDeduplicatesImages(t *testing.T) {
	raw := json.RawMessage(`{"zh_cn":{"title":"结果","content":[[{"tag":"text","text":"第一张"},{"tag":"img","image_key":"one"}],[{"tag":"img","image_key":"two"},{"tag":"img","image_key":"one"}]]},"en_us":{"content":[[{"tag":"img","image_key":"one"}]]}}`)
	text, keys, err := postCommentContent(raw)
	if err != nil || !strings.Contains(text, "第一张") || strings.Contains(text, "[Image]") || len(keys) != 2 {
		t.Fatalf("text=%q keys=%v err=%v", text, keys, err)
	}
	text, keys, err = postCommentContent(json.RawMessage(`{"zh_cn":{"content":[[{"tag":"img","image_key":"only"}]]}}`))
	if err != nil || text != "" || len(keys) != 1 {
		t.Fatalf("image-only text=%q keys=%v err=%v", text, keys, err)
	}
	if _, _, err = postCommentContent(json.RawMessage(`{"zh_cn":{"content":[[{"tag":"img"}]]}}`)); err == nil {
		t.Fatal("missing key accepted")
	}
}

func TestNotificationPartsRetryKeepsBodyAndFileCommentAssociation(t *testing.T) {
	for _, key := range []string{"proactive:supplement", "comment:auto"} {
		t.Run(key, func(t *testing.T) {
			p, q, api, _, _ := attachmentFixture(t)
			delivery := q.deliveries[0]
			delivery.DestinationChatID = textOrNull("")
			delivery.DestinationChannelUserID = textOrNull("ou_owner")
			comment := deliveryComment{id: q.attachments[0].CommentID, content: "交付内容"}
			api.failFile = "key_data.csv"
			_, err := p.sendCommentParts(context.Background(), q, delivery, comment, q.attachments, key, "from tester", nil)
			if err == nil {
				t.Fatal("expected failure")
			}
			list := func() []db.ChannelDeliveryMessage {
				var m []db.ChannelDeliveryMessage
				for _, v := range q.messages {
					m = append(m, v)
				}
				return m
			}
			if notificationPartsSent(list(), key, q.attachments) {
				t.Fatal("partial delivery counted complete")
			}
			if _, err = p.sendCommentParts(context.Background(), q, delivery, comment, q.attachments, key, "from tester", nil); err != nil {
				t.Fatal(err)
			}
			if !notificationPartsSent(list(), key, q.attachments) || len(api.posts) != 1 || len(api.files) != 3 {
				t.Fatal("retry duplicated successful parts")
			}
			if api.posts[0].OpenID != "ou_owner" || api.files[0].OpenID != "ou_owner" {
				t.Fatal("owner DM lost")
			}
			for _, m := range list() {
				if quotedDeliverySourceCommentID(list(), m.ChannelMessageID.String) != comment.id {
					t.Fatal("file quote lost source comment")
				}
			}
		})
	}
}

func (q *attachmentDeliveryQueries) CommentHasProactiveDeliveryMessage(_ context.Context, _ pgtype.UUID) (bool, error) {
	return false, nil
}
