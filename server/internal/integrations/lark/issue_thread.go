package lark

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// Issue-topic threading keeps every reply about one issue inside a single Feishu
// topic (话题) instead of letting a long-running p2p conversation bury the main
// window. It is opt-in per workspace: with the setting off, every outbound path
// keeps the historical behavior of following the thread of the user's last
// inbound message (threadReplyTarget) or replying at chat level.

// issueThreadSettings is the workspace-level opt-in stored in
// workspace.settings under "feishu_issue_thread".
type issueThreadSettings struct {
	Enabled bool `json:"enabled"`
}

// issueThreadQueries is satisfied by the production ChannelStore through its
// embedded generated queries. It is deliberately separate from deliveryQueries
// so the chat-only embedders and their focused fakes keep compiling unchanged.
type issueThreadQueries interface {
	TryClaimIssueChatThread(ctx context.Context, arg db.TryClaimIssueChatThreadParams) (db.IssueChatThread, error)
	GetIssueChatThread(ctx context.Context, key db.GetIssueChatThreadParams) (db.IssueChatThread, error)
	DeleteIssueChatThread(ctx context.Context, arg db.DeleteIssueChatThreadParams) error
	GetWorkspace(ctx context.Context, id pgtype.UUID) (db.Workspace, error)
}

// issueThreadEnabled reports whether the workspace opted into one topic per
// issue. Missing, malformed, or non-object settings read as disabled, so a bad
// blob can never silently repoint every outbound reply into a topic.
func issueThreadEnabled(workspace db.Workspace) bool {
	if len(workspace.Settings) == 0 {
		return false
	}
	var raw struct {
		FeishuIssueTopic *issueThreadSettings `json:"feishu_issue_thread"`
	}
	if err := json.Unmarshal(workspace.Settings, &raw); err != nil {
		return false
	}
	return raw.FeishuIssueTopic != nil && raw.FeishuIssueTopic.Enabled
}

// issueThreadParams describes one reply that may be attributed to an issue.
type issueThreadParams struct {
	WorkspaceID    pgtype.UUID
	InstallationID pgtype.UUID
	IssueID        pgtype.UUID
	// ChatID scopes the anchor to one conversation. Two members of the same
	// workspace each talk to the bot in their own direct chat, and a reply in
	// member B's chat must never anchor to a message in member A's.
	ChatID string
	// RootMessageID is the message the caller would otherwise reply at chat
	// level to. The first caller to claim installs it as the topic anchor;
	// every later caller reads the winner's anchor back instead.
	RootMessageID string
	// ChatType scopes the feature to direct chats. An empty value means the
	// caller could not determine the conversation type, which reads as "not
	// eligible" so an unknown chat never starts collecting its own topics.
	ChatType string
}

// resolveIssueThreadTarget returns the reply target that keeps this reply inside
// its issue's topic. The zero ReplyTarget means "no topic": the conversation is
// not a direct chat, the workspace is opted out, or the reply has no issue to be
// filed under — and in every case the caller must fall back to its historical
// target.
//
// Direct chats only. A group already has a topic model of its own (users create
// topics and the router follows them per thread root), so filing every issue
// into a fresh topic there would fight the existing group behavior.
//
// Claiming is the concurrency guard. The first insert installs its own root and
// wins; a loser re-reads the committed anchor with a fresh statement.
func resolveIssueThreadTarget(ctx context.Context, q issueThreadQueries, p issueThreadParams) (ReplyTarget, error) {
	if q == nil || p.ChatType != string(ChatTypeP2P) {
		return ReplyTarget{}, nil
	}
	if !p.IssueID.Valid || p.ChatID == "" || p.RootMessageID == "" {
		return ReplyTarget{}, nil
	}
	workspace, err := q.GetWorkspace(ctx, p.WorkspaceID)
	if err != nil {
		return ReplyTarget{}, err
	}
	if !issueThreadEnabled(workspace) {
		return ReplyTarget{}, nil
	}

	row, err := q.TryClaimIssueChatThread(ctx, db.TryClaimIssueChatThreadParams{
		WorkspaceID:    p.WorkspaceID,
		InstallationID: p.InstallationID,
		IssueID:        p.IssueID,
		ChatID:         p.ChatID,
		RootMessageID:  p.RootMessageID,
	})
	switch {
	case err == nil:
		// Installed our own anchor: this reply opens the topic.
	case errors.Is(err, pgx.ErrNoRows):
		// Someone else holds the anchor. Re-read it in its own statement —
		// a data-modifying CTE would still be looking at the snapshot taken
		// before the winner committed.
		row, err = q.GetIssueChatThread(ctx, issueThreadKey(p))
		if err != nil {
			return ReplyTarget{}, err
		}
	default:
		return ReplyTarget{}, err
	}
	if row.RootMessageID == "" {
		return ReplyTarget{}, nil
	}
	return ReplyTarget{MessageID: row.RootMessageID, InThread: true}, nil
}

// issueThreadKey builds the four-column identity of one anchor row.
func issueThreadKey(p issueThreadParams) db.GetIssueChatThreadParams {
	return db.GetIssueChatThreadParams{
		WorkspaceID:    p.WorkspaceID,
		InstallationID: p.InstallationID,
		IssueID:        p.IssueID,
		ChatID:         p.ChatID,
	}
}

// issueTopicTargetFor resolves the issue-scoped topic anchor and returns it
// together with the cleanup that forgets it once Feishu rejects it. Resolving
// once and deriving both keeps them consistent: a caller cannot accidentally arm
// the cleanup against a different target than the one it sends to.
//
// The zero ReplyTarget with a nil cleanup means "not in an issue topic" — the
// workspace is opted out, the reply has no issue, or resolution failed — and the
// caller must fall back to its historical target with no cleanup armed.
func (p *Patcher) issueTopicTargetFor(ctx context.Context, params issueThreadParams) (ReplyTarget, func()) {
	q, ok := p.queries.(issueThreadQueries)
	if !ok {
		return ReplyTarget{}, nil
	}
	target, err := resolveIssueThreadTarget(ctx, q, params)
	if err != nil {
		p.cfg.Logger.Warn("lark: resolve issue topic anchor failed, replying without it",
			"issue_id", params.IssueID, "error", err)
		return ReplyTarget{}, nil
	}
	if target.MessageID == "" {
		return ReplyTarget{}, nil
	}
	return target, dropIssueTopicAnchor(p.cfg.Logger, q, ctx, target, params)
}

// issueTopicTargetFor is the replier-side twin of Patcher.issueTopicTargetFor,
// with the same "zero target, nil cleanup" contract.
func (r *LarkOutcomeReplier) issueTopicTargetFor(ctx context.Context, params issueThreadParams) (ReplyTarget, func()) {
	q, ok := r.queries.(issueThreadQueries)
	if !ok {
		return ReplyTarget{}, nil
	}
	target, err := resolveIssueThreadTarget(ctx, q, params)
	if err != nil {
		r.log.Warn("lark outcome replier: resolve issue topic anchor failed, replying without it",
			"issue_id", params.IssueID, "error", err)
		return ReplyTarget{}, nil
	}
	if target.MessageID == "" {
		return ReplyTarget{}, nil
	}
	return target, dropIssueTopicAnchor(r.log, q, ctx, target, params)
}

// dropStaleIssueTopicTarget returns a callback that forgets an anchor Feishu can
// no longer accept, so the next reply for that issue re-claims a fresh one
// instead of degrading to the main window forever.
//
// Callers must pass ONLY the target that issueTopicTarget returned, never the
// one they fell back to. A fallback target points at the user's own thread or
// trigger message; deleting an anchor because the user recalled that message
// would strand the issue's topic and re-open it under a second one on the next
// reply. Passing the zero ReplyTarget is how a caller says "this reply is not in
// an issue topic".
func dropIssueTopicAnchor(log *slog.Logger, q issueThreadQueries, ctx context.Context, target ReplyTarget, p issueThreadParams) func() {
	if q == nil || target.MessageID == "" {
		return nil
	}
	// The send has already failed by the time this runs, so the request context
	// may be cancelled; keep the cleanup alive without inheriting that.
	cleanupCtx := context.WithoutCancel(ctx)
	return func() {
		if err := q.DeleteIssueChatThread(cleanupCtx, db.DeleteIssueChatThreadParams{
			WorkspaceID:    p.WorkspaceID,
			InstallationID: p.InstallationID,
			IssueID:        p.IssueID,
			ChatID:         p.ChatID,
		}); err != nil {
			log.Warn("lark: drop stale issue topic anchor failed",
				"issue_id", p.IssueID, "anchor", target.MessageID, "error", err)
		}
	}
}
