package lark

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/integrations/channel"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type admissionStore interface {
	issueTopicLookup
	IsChannelChatReply(context.Context, db.IsChannelChatReplyParams) (bool, error)
	GetChannelDeliveryRouteByMessageID(context.Context, db.GetChannelDeliveryRouteByMessageIDParams) (db.ChannelDelivery, error)
}
type feishuAdmission struct{ q admissionStore }

func (a *feishuAdmission) Accept(ctx context.Context, inst engine.ResolvedInstallation, msg channel.InboundMessage) (bool, error) {
	if msg.Source.ChatType == channel.ChatTypeP2P {
		return true, nil
	}
	if msg.Source.ChatType != channel.ChatTypeGroup {
		return false, nil
	}
	if msg.AddressedToBot || isRouteCommand(strings.TrimSpace(msg.CommandText)) {
		return true, nil
	}
	// A topic or quote supplies context; an explicit mention identifies the recipient.
	if msg.HasMentions || msg.ReplyTo == nil {
		return false, nil
	}
	if msg.ReplyTo.MessageID != "" {
		d, err := a.q.GetChannelDeliveryRouteByMessageID(ctx, db.GetChannelDeliveryRouteByMessageIDParams{InstallationID: inst.ID, ChannelMessageID: textOrNull(msg.ReplyTo.MessageID)})
		if err == nil {
			return quotedDeliveryMatches(d, inst.WorkspaceID, msg.Source.ChatID), nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
	}
	if msg.ReplyTo.MessageID != "" {
		known, err := a.q.IsChannelChatReply(ctx, db.IsChannelChatReplyParams{InstallationID: inst.ID, MessageID: msg.ReplyTo.MessageID, ChatID: msg.Source.ChatID})
		if err != nil || known {
			return known, err
		}
	}

	_, ok, err := issueForTopic(ctx, a.q, inst.WorkspaceID, inst.ID, msg)
	return ok, err
}
