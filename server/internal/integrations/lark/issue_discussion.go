package lark

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func joinDiscussion(parts ...string) string {
	var nonempty []string
	for _, part := range parts {
		if part != "" {
			nonempty = append(nonempty, part)
		}
	}
	return strings.Join(nonempty, "\n\n")
}

// Read a longer clarification before opening the comment transaction. A
// normal mention already carries its recent messages and any explicit quote.
func (i *IssueIngester) discussionForTask(ctx context.Context, p engine.IssueIngressParams) string {
	lm, err := larkMsgFromRaw(p.Message)
	if err != nil || lm.ChatType != ChatTypeGroup || !lm.AddressedToBot {
		return ""
	}
	discussion := joinDiscussion(lm.RecentDiscussion, lm.SelectedDiscussion)
	root := lm.RootID
	if root == "" {
		root = lm.ParentID
	}
	trigger := parseLarkMillis(lm.CreateTime)
	if lm.ThreadID == "" || root == "" || trigger <= 0 || i.client == nil {
		return discussion
	}
	question, err := i.q.GetLatestFeishuTopicQuestion(ctx, db.GetLatestFeishuTopicQuestionParams{
		WorkspaceID: p.Installation.WorkspaceID, InstallationID: p.Installation.ID, IssueID: p.IssueID,
		ChatID: string(lm.ChatID), RootMessageID: root,
		TriggerTime: pgtype.Timestamptz{Time: time.UnixMilli(trigger), Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return discussion
	}
	incomplete := joinDiscussion("[Feishu clarification history incomplete]", discussion)
	if err != nil {
		slog.WarnContext(ctx, "lark: cannot look up topic question", "message_id", lm.MessageID, "err", err)
		return incomplete
	}
	inst, ok := p.Installation.Platform.(Installation)
	if !ok {
		return incomplete
	}
	creds, err := installationCredentialsFor(inst, i.creds)
	if err != nil {
		return incomplete
	}
	reader := inboundEnricher{client: i.client, recentContextSize: larkListMessagesMaxPageSize, logger: slog.Default()}
	readCtx, cancel := context.WithTimeout(ctx, defaultRequestTimeout)
	defer cancel()
	items, err := reader.fetchRecentItems(readCtx, creds, lm, question.ChannelMessageID.String)
	if err != nil {
		return incomplete
	}
	recent := ""
	if len(items) > 0 {
		recent = reader.renderRecentContextBlock(items, reader.resolveNames(readCtx, creds, senderOpenIDs(items)))
	}
	selected := lm.SelectedDiscussion
	if lm.ParentID == question.ChannelMessageID.String && lm.MessageType != larkMsgTypeMergeForward {
		selected = ""
	}
	return joinDiscussion(question.Content, recent, selected)
}
