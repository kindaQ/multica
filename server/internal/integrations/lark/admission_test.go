package lark

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestFeishuIssueTopicMentionRecipients(t *testing.T) {
	inst := engine.ResolvedInstallation{WorkspaceID: binderUUID(2)}
	for _, tc := range []struct {
		name, mentions   string
		quoteBot, accept bool
	}{
		{"only another member", `[{"id":{"open_id":"ou_member"}}]`, false, false},
		{"only another member under a bot reply", `[{"id":{"open_id":"ou_member"}}]`, true, false},
		{"bot and member", `[{"id":{"open_id":"ou_member"}},{"id":{"open_id":"ou_bot"}}]`, false, true},
		{"topic follow-up without mentions", `[]`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := fmt.Sprintf(`{"header":{"event_type":"im.message.receive_v1"},"event":{"message":{
				"chat_type":"group","chat_id":"oc_group","message_type":"text","content":"{\"text\":\"reply\"}",
				"thread_id":"omt_topic","root_id":"om_root","parent_id":"om_parent","mentions":%s}}}`, tc.mentions)
			message, ok, err := NewLarkJSONFrameDecoder().Decode([]byte(event), Installation{BotOpenID: "ou_bot"})
			if err != nil || !ok {
				t.Fatalf("decode ok=%v err=%v", ok, err)
			}
			store := admissionQueries{
				deliveryErr: pgx.ErrNoRows,
				thread:      db.IssueChatThread{ChatID: "oc_group", IssueID: binderUUID(3)},
			}
			if tc.quoteBot {
				store.deliveryErr = nil
				store.delivery = db.ChannelDelivery{WorkspaceID: inst.WorkspaceID, RouteType: "issue", IssueID: binderUUID(3)}
			}
			got, err := (&feishuAdmission{q: store}).Accept(context.Background(), inst, channelMessageFromLark(message))
			if err != nil || got != tc.accept {
				t.Fatalf("admission=%v want=%v err=%v", got, tc.accept, err)
			}
		})
	}
}
