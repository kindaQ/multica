package lark

import (
	"context"
	"fmt"
	"testing"

	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
)

func TestFeishuMentionAdmission(t *testing.T) {
	inst := engine.ResolvedInstallation{WorkspaceID: binderUUID(2)}
	for _, tc := range []struct {
		name, chat, thread, mentions string
		accept                       bool
	}{
		{"topic only another member", "group", "omt_topic", `[{"id":{"open_id":"ou_member"}}]`, false},
		{"topic only the bot", "group", "omt_topic", `[{"id":{"open_id":"ou_bot"}}]`, true},
		{"topic bot and member", "group", "omt_topic", `[{"id":{"open_id":"ou_member"}},{"id":{"open_id":"ou_bot"}}]`, true},
		{"topic quoted reply without mentions", "group", "omt_topic", `[]`, false},
		{"group quoted reply without mentions", "group", "", `[]`, false},
		{"group only the bot", "group", "", `[{"id":{"open_id":"ou_bot"}}]`, true},
		{"group only another member", "group", "", `[{"id":{"open_id":"ou_member"}}]`, false},
		{"private reply without mentions", "p2p", "", `[]`, true},
		{"private topic without mentions", "p2p", "omt_private", `[]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := fmt.Sprintf(`{"header":{"event_type":"im.message.receive_v1"},"event":{"message":{
				"chat_type":%q,"chat_id":"oc_group","message_type":"text","content":"{\"text\":\"reply\"}",
				"thread_id":%q,"root_id":"om_root","parent_id":"om_parent","mentions":%s}}}`, tc.chat, tc.thread, tc.mentions)
			message, ok, err := NewLarkJSONFrameDecoder().Decode([]byte(event), Installation{BotOpenID: "ou_bot"})
			if err != nil || !ok {
				t.Fatalf("decode ok=%v err=%v", ok, err)
			}
			got, err := (&feishuAdmission{}).Accept(context.Background(), inst, channelMessageFromLark(message))
			if err != nil || got != tc.accept {
				t.Fatalf("admission=%v want=%v err=%v", got, tc.accept, err)
			}
		})
	}
}
