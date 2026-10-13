package engine

import (
	"github.com/multica-ai/multica/server/internal/integrations/channel"
	"strings"
)

func commandTextForSteer(msg channel.InboundMessage) string {
	if strings.TrimSpace(msg.CommandText) != "" {
		return msg.CommandText
	}
	return msg.Text
}
