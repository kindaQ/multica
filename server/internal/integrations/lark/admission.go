package lark

import (
	"context"

	"github.com/multica-ai/multica/server/internal/integrations/channel"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
)

type feishuAdmission struct{}

func (feishuAdmission) Accept(_ context.Context, _ engine.ResolvedInstallation, msg channel.InboundMessage) (bool, error) {
	switch msg.Source.ChatType {
	case channel.ChatTypeP2P:
		return true, nil
	case channel.ChatTypeGroup:
		return msg.AddressedToBot, nil
	default:
		return false, nil
	}
}
