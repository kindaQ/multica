package lark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// Issue-topic threading keeps every reply about one issue inside a single Feishu
// topic (话题) instead of letting a long-running p2p conversation bury the main
// window. It is opt-in per workspace: with the setting off, every outbound path
// keeps the historical behavior of following the thread of the user's last
// inbound message (threadReplyTarget) or replying at chat level.
//
// The topic is rooted on a message the BOT sends. Lark has no "create an empty
// topic" call: a topic exists only once something is replied to with
// reply_in_thread, and the message being replied to becomes its root. So the
// bot posts one entry message at chat level and hangs every later reply of
// that issue under it. The main window then holds exactly one entry per issue.
//
// Rooting on the bot's own message — rather than on the user's trigger — is
// what makes the topic self-contained. The entry message cannot be recalled by
// the user, so the topic survives the whole life of the issue, and the bot
// never has to look up which inbound message started the work.

// nonAlphaLetters matches everything that cannot be part of an issue prefix.
var nonAlphaLetters = regexp.MustCompile(`[^a-zA-Z]`)

// issueOriginTypeAgentCreate is the issue.origin_type an agent run stamps
// when it opens an issue through the issue API. Its origin_id is the TASK
// that opened it, not a conversation.
//
// A channel command stamps a different label (originFeishuChat) and records
// the CONVERSATION it ran in. The two meanings of origin_id have to be told
// apart wherever an issue's origin is followed back to a conversation.
const issueOriginTypeAgentCreate = "agent_create"

// IssueLookup is the query an issue attribution needs. The production
// ChannelStore and the generated queries both satisfy it.
type IssueLookup interface {
	GetEarliestIssueByOrigin(ctx context.Context, arg db.GetEarliestIssueByOriginParams) (db.Issue, error)
}

// IssueForPush finds the issue a proactive push belongs to.
//
// The agent's push command takes the issue as an OPTIONAL argument, so an
// agent that pushes about the issue it just worked on can leave it out. The
// task it ran under still knows which issue that was: an issue task carries
// the issue directly, and a chat task that opened an issue is recorded as
// that issue's origin.
//
// Without this fallback the push has no issue to file under, and it lands in
// the owner's main window — exactly where the issue's messages are supposed
// NOT to go.
func IssueForPush(ctx context.Context, q IssueLookup, workspaceID pgtype.UUID, task db.AgentTaskQueue) pgtype.UUID {
	if q == nil {
		return pgtype.UUID{}
	}
	if task.IssueID.Valid {
		return task.IssueID
	}
	if !task.ID.Valid {
		return pgtype.UUID{}
	}
	issue, err := q.GetEarliestIssueByOrigin(ctx, db.GetEarliestIssueByOriginParams{
		WorkspaceID: workspaceID,
		OriginType:  pgtype.Text{String: issueOriginTypeAgentCreate, Valid: true},
		OriginID:    task.ID,
	})
	if err != nil {
		return pgtype.UUID{}
	}
	return issue.ID
}

// issueOriginConversation returns the conversation an issue records, when its
// origin IS a conversation.
//
// A channel-opened issue records the conversation it ran in. An agent-opened
// issue records the task instead, and its conversation is one lookup further
// away — so it is deliberately not returned here.
func issueOriginConversation(issue db.Issue) (pgtype.UUID, bool) {
	if issue.OriginType.String == issueOriginTypeAgentCreate || !issue.OriginID.Valid {
		return pgtype.UUID{}, false
	}
	return issue.OriginID, true
}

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
	GetIssueChatThreadByRootMessage(ctx context.Context, arg db.GetIssueChatThreadByRootMessageParams) (db.IssueChatThread, error)
	DeleteIssueChatThread(ctx context.Context, arg db.DeleteIssueChatThreadParams) error
	UpdateIssueChatThreadRoot(ctx context.Context, arg db.UpdateIssueChatThreadRootParams) error
	GetWorkspace(ctx context.Context, id pgtype.UUID) (db.Workspace, error)
	GetIssue(ctx context.Context, id pgtype.UUID) (db.Issue, error)
	GetEarliestIssueByOrigin(ctx context.Context, arg db.GetEarliestIssueByOriginParams) (db.Issue, error)
}

// issueForTask resolves which issue a finished task's replies belong to.
//
// Two links exist, and they cover the two ways an issue comes into being:
//   - task.issue_id, set when the task was created for an existing issue. The
//     /issue command path sets it.
//   - issue.origin_type='agent_create' with origin_id=task_id, stamped by the
//     issue API from the server-trusted X-Task-ID header when the agent itself
//     created the issue from what the user said. That is the "user asked in
//     plain words" case, which carries no command and no task.issue_id.
//
// An invalid UUID means "not attributable", which is the normal answer for a
// task that produced no issue at all.
func issueForTask(ctx context.Context, q issueThreadQueries, workspaceID pgtype.UUID, task db.AgentTaskQueue) pgtype.UUID {
	if task.IssueID.Valid {
		return task.IssueID
	}
	if q == nil || !task.ID.Valid {
		return pgtype.UUID{}
	}
	// The EARLIEST issue this task opened: a task that creates several issues
	// leaves several rows with the same origin, and picking by insertion order
	// keeps the answer stable across runs.
	issue, err := q.GetEarliestIssueByOrigin(ctx, db.GetEarliestIssueByOriginParams{
		WorkspaceID: workspaceID,
		OriginType:  pgtype.Text{String: issueOriginTypeAgentCreate, Valid: true},
		OriginID:    task.ID,
	})
	if err != nil {
		return pgtype.UUID{}
	}
	return issue.ID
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
	// ChatID scopes the topic to one conversation. Two members of the same
	// workspace each talk to the bot in their own direct chat, and a reply in
	// member B's chat must never file under member A's topic.
	ChatID string
	// ChatType scopes the feature to the conversations that can hold a topic.
	// An empty value means the caller could not determine the conversation
	// type, which reads as "not eligible" so an unknown chat never starts
	// collecting its own topics.
	ChatType string
}

// issueTopicEligibleChat reports whether a conversation can hold an issue
// topic.
//
// Direct chats and groups both can: Lark creates the topic when a message is
// replied to with reply_in_thread, and both carry the conversation id the
// topic belongs to. A group already has topics of its own (users open them and
// the router follows them per thread root), but an ISSUE topic is a separate
// thing: it is the thread that collects everything said about one issue, and
// the router's per-thread sessions live inside it rather than beside it.
func issueTopicEligibleChat(chatType string) bool {
	return chatType == string(ChatTypeP2P) || chatType == string(ChatTypeGroup)
}

// issueTopicPlan describes where one outbound reply belongs.
type issueTopicPlan struct {
	// root is the topic root message id. Empty when the topic does not exist
	// yet, or when the caller lost the claim race to a writer that has not
	// installed its root yet.
	root string
	// buildRoot marks the caller that won the claim: it owns posting the entry
	// message that becomes the topic root.
	buildRoot bool
	// issue is the issue this topic belongs to. It supplies the entry text.
	issue db.Issue
	// workspace carries the issue prefix, so the entry message names the issue
	// the way the product does.
	workspace db.Workspace
	params    issueThreadParams
}

// issueTopicSender posts the topic's entry message and returns its id.
type issueTopicSender func(ctx context.Context, text string) (string, error)

// resolveIssueTopic decides which topic a reply belongs to.
//
// Direct chats only. A group already has a topic model of its own (users create
// topics and the router follows them per thread root), so filing every issue
// into a fresh topic there would fight the existing group behavior.
//
// Claiming is the concurrency guard. The first insert wins and owns posting
// the entry message; a loser re-reads the committed claim with a fresh
// statement — a data-modifying CTE would still be looking at the snapshot taken
// before the winner committed.
func resolveIssueTopic(ctx context.Context, q issueThreadQueries, p issueThreadParams) (issueTopicPlan, error) {
	if q == nil || !issueTopicEligibleChat(p.ChatType) {
		return issueTopicPlan{}, nil
	}
	if !p.IssueID.Valid || p.ChatID == "" {
		return issueTopicPlan{}, nil
	}
	workspace, err := q.GetWorkspace(ctx, p.WorkspaceID)
	if err != nil {
		return issueTopicPlan{}, err
	}
	if !issueThreadEnabled(workspace) {
		return issueTopicPlan{}, nil
	}

	row, err := q.TryClaimIssueChatThread(ctx, db.TryClaimIssueChatThreadParams{
		WorkspaceID:    p.WorkspaceID,
		InstallationID: p.InstallationID,
		IssueID:        p.IssueID,
		ChatID:         p.ChatID,
	})
	switch {
	case err == nil:
		// We won the claim: this reply opens the topic. The issue supplies the
		// entry text, and it is only needed on this path.
		issue, issueErr := q.GetIssue(ctx, p.IssueID)
		if issueErr != nil {
			return issueTopicPlan{}, issueErr
		}
		return issueTopicPlan{buildRoot: true, issue: issue, workspace: workspace, params: p}, nil
	case errors.Is(err, pgx.ErrNoRows):
		// Someone else holds the claim. Re-read it in its own statement.
		row, err = q.GetIssueChatThread(ctx, issueThreadKey(p))
		if err != nil {
			return issueTopicPlan{}, err
		}
	default:
		return issueTopicPlan{}, err
	}
	if row.RootMessageID == "" {
		// The claim winner has not installed its root yet. That window is one
		// message round-trip wide, so re-read once before giving up on it.
		row, err = q.GetIssueChatThread(ctx, issueThreadKey(p))
		if err != nil {
			return issueTopicPlan{}, err
		}
	}
	if row.RootMessageID == "" {
		return issueTopicPlan{}, nil
	}
	// One issue has one topic, and it lives in the conversation that opened
	// it. This reply is going somewhere else, so it cannot hang under that
	// topic — and opening a second topic for the same issue would scatter its
	// messages across conversations. It replies flat.
	if row.ChatID != p.ChatID {
		return issueTopicPlan{}, nil
	}
	return issueTopicPlan{root: row.RootMessageID, params: p}, nil
}

// openIssueTopic returns the target a reply must go to.
//
// When the caller won the claim, it posts the entry message first: that
// message becomes the topic root and the reply hangs under it. The root is
// installed in the database afterwards, so a later reply for the same issue
// finds it and skips the entry message.
//
// A caller that lost the claim race never posts an entry message: it replies
// under the root the winner installed, or falls back to a chat-level send
// while that root is still being installed.
func openIssueTopic(ctx context.Context, log *slog.Logger, q issueThreadQueries, plan issueTopicPlan, entryText string, sendEntry issueTopicSender) (ReplyTarget, error) {
	if !plan.buildRoot {
		if plan.root == "" {
			return ReplyTarget{}, nil
		}
		return ReplyTarget{MessageID: plan.root, InThread: true}, nil
	}
	if q == nil || sendEntry == nil {
		return ReplyTarget{}, errors.New("lark: issue topic entry cannot be sent")
	}
	id, err := sendEntry(ctx, entryText)
	if err != nil {
		// The claim is spent: nothing was sent, so the next reply must be able
		// to claim the topic again instead of waiting on a root that will never
		// arrive.
		releaseIssueTopicClaim(log, q, ctx, plan.params)
		return ReplyTarget{}, fmt.Errorf("send issue topic entry: %w", err)
	}
	if id == "" {
		releaseIssueTopicClaim(log, q, ctx, plan.params)
		return ReplyTarget{}, errors.New("lark: issue topic entry returned an empty message id")
	}
	// Best-effort: without the root the next reply for this issue would open a
	// second topic, so the failure is worth a warning but must not sink the
	// reply that is about to go out. The claim is released with it: a claim
	// whose root was never installed would block every later reply from
	// claiming the topic again.
	if err := q.UpdateIssueChatThreadRoot(ctx, db.UpdateIssueChatThreadRootParams{
		RootMessageID:  id,
		WorkspaceID:    plan.params.WorkspaceID,
		InstallationID: plan.params.InstallationID,
		IssueID:        plan.params.IssueID,
		ChatID:         plan.params.ChatID,
	}); err != nil {
		log.Warn("lark: install issue topic root failed",
			"issue_id", plan.params.IssueID, "error", err)
		releaseIssueTopicClaim(log, q, ctx, plan.params)
	}
	return ReplyTarget{MessageID: id, InThread: true}, nil
}

// releaseIssueTopicClaim drops a claim whose entry message never went out, so
// the next reply for that issue can claim the topic from scratch.
func releaseIssueTopicClaim(log *slog.Logger, q issueThreadQueries, ctx context.Context, p issueThreadParams) {
	if q == nil {
		return
	}
	if err := q.DeleteIssueChatThread(context.WithoutCancel(ctx), db.DeleteIssueChatThreadParams{
		WorkspaceID:    p.WorkspaceID,
		InstallationID: p.InstallationID,
		IssueID:        p.IssueID,
	}); err != nil {
		log.Warn("lark: release issue topic claim failed",
			"issue_id", p.IssueID, "error", err)
	}
}

// existingIssueTopicRoot reads the topic root an issue already has in one
// chat.
//
// The topic root is the bot's own entry message, so the id it returns is what
// a later reply hangs under. A missing row means the issue has no topic in
// that chat yet, and the caller keeps its own delivery path.
func existingIssueTopicRoot(ctx context.Context, q issueThreadQueries, workspaceID, installationID, issueID pgtype.UUID, chatID string) (string, bool) {
	if q == nil || chatID == "" || !issueID.Valid {
		return "", false
	}
	row, err := q.GetIssueChatThread(ctx, db.GetIssueChatThreadParams{
		WorkspaceID:    workspaceID,
		InstallationID: installationID,
		IssueID:        issueID,
	})
	if err != nil || row.RootMessageID == "" {
		return "", false
	}
	// One issue has one topic. A reply into a different conversation cannot
	// hang under it.
	if row.ChatID != chatID {
		return "", false
	}
	return row.RootMessageID, true
}

// issueTopicEntryText is the entry message that roots an issue's topic. It
// names the issue so the main window entry is recognizable on its own.
func issueTopicEntryText(identifier, title string) string {
	identifier = strings.TrimSpace(identifier)
	title = strings.TrimSpace(title)
	switch {
	case identifier == "":
		return title
	case title == "":
		return identifier
	default:
		return identifier + " — " + title
	}
}

// issueThreadKey builds the identity of one topic row: an issue has one
// topic, and the chat that opened it is a property of the row rather than
// part of its key.
func issueThreadKey(p issueThreadParams) db.GetIssueChatThreadParams {
	return db.GetIssueChatThreadParams{
		WorkspaceID:    p.WorkspaceID,
		InstallationID: p.InstallationID,
		IssueID:        p.IssueID,
	}
}

// issueIDForTask is the Patcher-side wrapper around issueForTask.
func (p *Patcher) issueIDForTask(ctx context.Context, workspaceID pgtype.UUID, task db.AgentTaskQueue) pgtype.UUID {
	q, ok := p.queries.(issueThreadQueries)
	if !ok {
		return task.IssueID
	}
	return issueForTask(ctx, q, workspaceID, task)
}

// resolveIssueThreadContext is the Patcher-side wrapper around
// resolveIssueThreadContext.
func (p *Patcher) resolveIssueThreadContext(ctx context.Context, workspaceID pgtype.UUID, task db.AgentTaskQueue) issueThreadContext {
	q, ok := p.queries.(issueThreadQueries)
	if !ok {
		return issueThreadContext{}
	}
	return resolveIssueThreadContext(ctx, q, workspaceID, task)
}

// issueThreadContext carries the issue attribution the outbound paths need to
// file a reply into its issue's topic.
//
// The issue id is resolved ONLY when the workspace opted in. Computing it
// unconditionally would make every Feishu event pay an extra query and would
// stamp an issue id onto chat delivery rows even with the feature switched off
// — and that id is what DeleteChannelRoutingData uses to prune deliveries, so a
// switched-off workspace would lose the delivery history of its chat replies
// when an issue was deleted.
type issueThreadContext struct {
	issueID pgtype.UUID
}

// resolveIssueThreadContext gathers the issue attribution for one task, but
// only when the workspace opted in.
func resolveIssueThreadContext(ctx context.Context, q issueThreadQueries, workspaceID pgtype.UUID, task db.AgentTaskQueue) issueThreadContext {
	if q == nil {
		return issueThreadContext{}
	}
	workspace, err := q.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return issueThreadContext{}
	}
	if !issueThreadEnabled(workspace) {
		return issueThreadContext{}
	}
	return issueThreadContext{
		issueID: issueForTask(ctx, q, workspaceID, task),
	}
}

// issueTopicTarget resolves the topic a reply belongs to and returns the target
// the reply goes to, together with the cleanup that forgets a topic Feishu can
// no longer accept.
//
// A zero ReplyTarget with a nil cleanup means "not in an issue topic" — the
// workspace is opted out, the reply has no issue, or resolution failed — and the
// caller must fall back to its historical target with no cleanup armed.
func (p *Patcher) issueTopicTarget(ctx context.Context, params issueThreadParams, chatID ChatID, creds InstallationCredentials) (ReplyTarget, func()) {
	q, ok := p.queries.(issueThreadQueries)
	if !ok {
		return ReplyTarget{}, nil
	}
	plan, err := resolveIssueTopic(ctx, q, params)
	if err != nil {
		p.cfg.Logger.Warn("lark: resolve issue topic failed, replying without it",
			"issue_id", params.IssueID, "error", err)
		return ReplyTarget{}, nil
	}
	target := ReplyTarget{}
	if plan.buildRoot {
		target, err = openIssueTopic(ctx, p.cfg.Logger, q, plan, issueTopicEntryText(issueIdentifier(plan.workspace, plan.issue), plan.issue.Title), func(ctx context.Context, text string) (string, error) {
			return p.client.SendTextMessage(ctx, SendTextParams{
				InstallationID: creds,
				ChatID:         chatID,
				Text:           text,
			})
		})
		if err != nil {
			p.cfg.Logger.Warn("lark: open issue topic failed, replying without it",
				"issue_id", params.IssueID, "error", err)
			return ReplyTarget{}, nil
		}
	} else if plan.root != "" {
		target = ReplyTarget{MessageID: plan.root, InThread: true}
	}
	if target.MessageID == "" {
		return ReplyTarget{}, nil
	}
	return target, dropIssueTopicAnchor(p.cfg.Logger, q, ctx, target, params)
}

// issueTopicTarget is the replier-side twin of Patcher.issueTopicTarget, with
// the same "zero target, nil cleanup" contract.
func (r *LarkOutcomeReplier) issueTopicTarget(ctx context.Context, params issueThreadParams, chatID ChatID, creds InstallationCredentials, entryText string) (ReplyTarget, func()) {
	q, ok := r.queries.(issueThreadQueries)
	if !ok {
		return ReplyTarget{}, nil
	}
	plan, err := resolveIssueTopic(ctx, q, params)
	if err != nil {
		r.log.Warn("lark outcome replier: resolve issue topic failed, replying without it",
			"issue_id", params.IssueID, "error", err)
		return ReplyTarget{}, nil
	}
	target := ReplyTarget{}
	if plan.buildRoot {
		target, err = openIssueTopic(ctx, r.log, q, plan, entryText, func(ctx context.Context, text string) (string, error) {
			return r.client.SendTextMessage(ctx, SendTextParams{
				InstallationID: creds,
				ChatID:         chatID,
				Text:           text,
			})
		})
		if err != nil {
			r.log.Warn("lark outcome replier: open issue topic failed, replying without it",
				"issue_id", params.IssueID, "error", err)
			return ReplyTarget{}, nil
		}
	} else if plan.root != "" {
		target = ReplyTarget{MessageID: plan.root, InThread: true}
	}
	if target.MessageID == "" {
		return ReplyTarget{}, nil
	}
	return target, dropIssueTopicAnchor(r.log, q, ctx, target, params)
}

// issueIdentifier renders the workspace-scoped key of an issue, in the form the
// product shows ("MUL-42"), so the topic entry in Feishu names the same issue
// the user sees in Multica.
func issueIdentifier(workspace db.Workspace, issue db.Issue) string {
	if issue.Number <= 0 {
		return ""
	}
	prefix := strings.TrimSpace(workspace.IssuePrefix)
	if prefix == "" {
		prefix = legacyIssuePrefix(workspace.Name)
	}
	if prefix == "" {
		return fmt.Sprintf("#%d", issue.Number)
	}
	return fmt.Sprintf("%s-%d", prefix, issue.Number)
}

// legacyIssuePrefix derives the default prefix from the workspace name, the
// way the product does for workspaces that never set one.
func legacyIssuePrefix(name string) string {
	letters := nonAlphaLetters.ReplaceAllString(name, "")
	if letters == "" {
		return "WS"
	}
	letters = strings.ToUpper(letters)
	if len(letters) > 3 {
		letters = letters[:3]
	}
	return letters
}

// dropStaleIssueTopicTarget returns a callback that forgets a topic Feishu can
// no longer accept, so the next reply for that issue opens a fresh one instead
// of degrading to the main window forever.
//
// Callers must pass ONLY the target the issue topic resolved to, never the one
// they fell back to. A fallback target points at the user's own thread or
// trigger message; deleting the anchor because that message went away would
// strand the issue's topic and re-open it under a second one on the next reply.
// Passing the zero ReplyTarget is how a caller says "this reply is not in an
// issue topic".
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
		}); err != nil {
			log.Warn("lark: drop stale issue topic anchor failed",
				"issue_id", p.IssueID, "anchor", target.MessageID, "error", err)
		}
	}
}
