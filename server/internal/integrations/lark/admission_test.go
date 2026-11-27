package lark

import (
	"context"
	"fmt"
	"testing"

	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
)

func TestFeishuIssueTopicMentionRecipients(t *testing.T) {
	inst := engine.ResolvedInstallation{WorkspaceID: binderUUID(2)}
	for _, tc := range []struct {
		name, mentions string
		accept         bool
	}{
		{"only another member", `[{"id":{"open_id":"ou_member"}}]`, false},
		{"only the bot", `[{"id":{"open_id":"ou_bot"}}]`, true},
		{"bot and member", `[{"id":{"open_id":"ou_member"}},{"id":{"open_id":"ou_bot"}}]`, true},
		{"topic follow-up without mentions", `[]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := fmt.Sprintf(`{"header":{"event_type":"im.message.receive_v1"},"event":{"message":{
				"chat_type":"group","chat_id":"oc_group","message_type":"text","content":"{\"text\":\"reply\"}",
				"thread_id":"omt_topic","root_id":"om_root","parent_id":"om_parent","mentions":%s}}}`, tc.mentions)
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
