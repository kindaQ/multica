package lark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type ProactivePushParams struct {
	// SystemNotification is set by platform callers only, never by the HTTP API.
	SystemNotification bool
	Event              string
	WorkspaceID        pgtype.UUID
	InstallationID     pgtype.UUID
	AgentID            pgtype.UUID
	IssueID            pgtype.UUID
	SourceTaskID       pgtype.UUID
	ParentCommentID    pgtype.UUID
	CommentID          pgtype.UUID
	Content            string
	Post               json.RawMessage
	IdempotencyKey     string
	ReplyPolicy        string
}

type ProactivePushResult struct {
	InstallationID pgtype.UUID
	DeliveryID     pgtype.UUID
	MessageID      string
	Duplicate      bool
}

var (
	ErrNoAccessibleInstallation   = errors.New("no active Feishu Bot is available to this agent")
	ErrAmbiguousInstallations     = errors.New("multiple active Feishu Bots are available")
	ErrNotificationDeliveryFailed = errors.New("Feishu notification delivery failed")
)

type deliveryTxStarter interface {
	Begin(context.Context) (pgx.Tx, error)
}

// DeliveryService is the single guarded entry point for agent-initiated
// Feishu messages. The recipient is derived from the installation owner; a
// caller can never supply an arbitrary open_id.
type DeliveryService struct {
	q         *db.Queries
	store     *ChannelStore
	install   *InstallationService
	client    APIClient
	txStarter deliveryTxStarter
}

func NewDeliveryService(q *db.Queries, store *ChannelStore, install *InstallationService, client APIClient, txStarter deliveryTxStarter) *DeliveryService {
	return &DeliveryService{q: q, store: store, install: install, client: client, txStarter: txStarter}
}

func (s *DeliveryService) Push(ctx context.Context, p ProactivePushParams) (ProactivePushResult, error) {
	if !p.CommentID.Valid {
		return s.push(ctx, p)
	}
	if s == nil || s.txStarter == nil {
		return ProactivePushResult{}, errors.New("notification transaction service is unavailable")
	}
	if !p.IssueID.Valid || p.Content != "" || len(p.Post) != 0 || p.ParentCommentID.Valid {
		return ProactivePushResult{}, errors.New("comment_id requires issue_id and excludes content, post and parent_id")
	}
	tx, err := s.txStarter.Begin(ctx)
	if err != nil {
		return ProactivePushResult{}, fmt.Errorf("%w: begin supplement: %v", ErrNotificationDeliveryFailed, err)
	}
	defer tx.Rollback(ctx)
	copy := *s
	copy.q = s.q.WithTx(tx)
	comment, err := copy.q.GetCommentForNotificationUpdate(ctx, db.GetCommentForNotificationUpdateParams{ID: p.CommentID, WorkspaceID: p.WorkspaceID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ProactivePushResult{}, fmt.Errorf("%w: load comment: %v", ErrNotificationDeliveryFailed, err)
	}
	if err != nil || comment.IssueID != p.IssueID || comment.AuthorType != "agent" || comment.Type != "comment" {
		return ProactivePushResult{}, errors.New("comment_id must reference an agent comment in this issue")
	}
	p.Content = comment.Content
	p.IdempotencyKey = "workflow:comment:" + uuidString(p.CommentID)
	result, sendErr := copy.push(ctx, p)
	// Persist failed attempts as well so a retry can reuse the delivery. The
	// comment lock serializes supplements across server instances.
	if err := tx.Commit(ctx); err != nil {
		return ProactivePushResult{}, fmt.Errorf("%w: commit supplement: %v", ErrNotificationDeliveryFailed, err)
	}
	return result, sendErr
}

func (s *DeliveryService) push(ctx context.Context, p ProactivePushParams) (ProactivePushResult, error) {
	if s == nil || s.q == nil || s.store == nil || s.install == nil || s.client == nil {
		return ProactivePushResult{}, errors.New("feishu delivery service is not configured")
	}
	p.Content = strings.TrimSpace(p.Content)
	p.IdempotencyKey = strings.TrimSpace(p.IdempotencyKey)
	hasContent := p.Content != ""
	hasPost := len(p.Post) > 0
	if hasContent == hasPost {
		return ProactivePushResult{}, errors.New("exactly one of content or post is required")
	}
	if p.IdempotencyKey == "" || !p.WorkspaceID.Valid || !p.AgentID.Valid {
		return ProactivePushResult{}, errors.New("workspace, agent, message, and idempotency key are required")
	}
	if hasPost {
		if len(p.Post) > 20*1024 {
			return ProactivePushResult{}, errors.New("Feishu post exceeds 20KB")
		}
		var err error
		p.Content, err = flattenOutboundPost(p.Post)
		if err != nil {
			return ProactivePushResult{}, err
		}
	}
	if p.ReplyPolicy == "" {
		if p.IssueID.Valid {
			p.ReplyPolicy = "issue_route"
		} else {
			p.ReplyPolicy = "chat_route"
		}
	}
	if p.ReplyPolicy != "disabled" && p.ReplyPolicy != "chat_route" && p.ReplyPolicy != "issue_route" {
		return ProactivePushResult{}, errors.New("invalid reply policy")
	}
	if p.ReplyPolicy == "issue_route" && !p.IssueID.Valid {
		return ProactivePushResult{}, errors.New("issue_route requires an issue")
	}

	var inst Installation
	var err error
	if p.InstallationID.Valid {
		inst, err = s.store.GetLarkInstallationInWorkspace(ctx, GetInstallationInWorkspaceParams{ID: p.InstallationID, WorkspaceID: p.WorkspaceID})
		if err != nil {
			return ProactivePushResult{}, fmt.Errorf("load installation: %w", err)
		}
	} else {
		installations, listErr := s.store.ListActiveLarkInstallationsAccessibleToAgent(ctx, p.WorkspaceID, p.AgentID)
		if listErr != nil {
			return ProactivePushResult{}, fmt.Errorf("discover Feishu installation: %w", listErr)
		}
		inst, err = selectSingleAccessibleInstallation(installations)
		if err != nil {
			return ProactivePushResult{}, err
		}
		p.InstallationID = inst.ID
	}
	if InstallationStatus(inst.Status) != InstallationActive {
		return ProactivePushResult{}, errors.New("feishu installation is not active")
	}
	agent, err := s.q.GetAgent(ctx, p.AgentID)
	if err != nil || agent.WorkspaceID != p.WorkspaceID || agent.ArchivedAt.Valid {
		return ProactivePushResult{}, errors.New("calling agent is unavailable in this workspace")
	}
	allowed := inst.TargetType == string(InstallationTargetAgent) && inst.TargetID == p.AgentID
	if inst.TargetType == string(InstallationTargetSquad) {
		squad, squadErr := s.q.GetSquadInWorkspace(ctx, db.GetSquadInWorkspaceParams{ID: inst.TargetID, WorkspaceID: p.WorkspaceID})
		if squadErr == nil && !squad.ArchivedAt.Valid {
			allowed = squad.LeaderID == p.AgentID
			if !allowed {
				allowed, err = s.q.IsSquadMember(ctx, db.IsSquadMemberParams{SquadID: squad.ID, MemberType: "agent", MemberID: p.AgentID})
				if err != nil {
					return ProactivePushResult{}, fmt.Errorf("check squad membership: %w", err)
				}
			}
		}
	}
	if !allowed {
		return ProactivePushResult{}, errors.New("calling agent is outside the installation squad")
	}
	issueIdentifier := ""
	if p.IssueID.Valid {
		issue, issueErr := s.q.GetIssue(ctx, p.IssueID)
		if issueErr != nil || issue.WorkspaceID != p.WorkspaceID {
			return ProactivePushResult{}, errors.New("issue is unavailable in this workspace")
		}
		issueIdentifier = "#" + strconv.Itoa(int(issue.Number))
		workspace, workspaceErr := s.q.GetWorkspace(ctx, p.WorkspaceID)
		if workspaceErr != nil {
			return ProactivePushResult{}, fmt.Errorf("load workspace for issue footer: %w", workspaceErr)
		}
		if prefix := strings.TrimSpace(workspace.IssuePrefix); prefix != "" {
			issueIdentifier = prefix + "-" + strconv.Itoa(int(issue.Number))
		}
	}
	footer := proactiveMessageFooter(agent.Name, issueIdentifier)
	outboundContent := p.Content
	outboundPost := p.Post
	if hasPost {
		outboundPost, err = appendFooterToPost(p.Post, footer)
		if err != nil {
			return ProactivePushResult{}, err
		}
		if len(outboundPost) > 20*1024 {
			return ProactivePushResult{}, errors.New("Feishu post exceeds 20KB")
		}
	} else {
		outboundContent = appendMessageFooter(p.Content, footer)
	}
	binding, err := s.q.GetChannelUserBindingForMulticaUser(ctx, db.GetChannelUserBindingForMulticaUserParams{
		InstallationID: inst.ID, MulticaUserID: inst.InstallerUserID,
	})
	if err != nil {
		return ProactivePushResult{}, fmt.Errorf("installation owner has no Feishu identity binding: %w", err)
	}
	routeType := "chat"
	if p.IssueID.Valid {
		routeType = "issue"
	}
	// The push is part of the work that produced it, so it follows that work
	// into the issue's topic when there is one.
	target := s.resolveProactiveTopic(ctx, inst, p)
	delivery, err := s.q.GetProactiveDeliveryByKey(ctx, db.GetProactiveDeliveryByKeyParams{
		InstallationID: inst.ID, RequestKey: textOrNull(p.IdempotencyKey),
	})
	if p.CommentID.Valid {
		existing, lookupErr := s.q.GetNotificationForComment(ctx, db.GetNotificationForCommentParams{
			WorkspaceID: p.WorkspaceID, IssueID: p.IssueID, InstallationID: inst.ID, CommentID: p.CommentID,
		})
		if lookupErr == nil {
			delivery, err = existing, nil
			p.IdempotencyKey = existing.RequestKey.String
		} else if !errors.Is(lookupErr, pgx.ErrNoRows) {
			return ProactivePushResult{}, fmt.Errorf("load comment notification: %w", lookupErr)
		}
	}
	sourceCommentID := p.CommentID
	if errors.Is(err, pgx.ErrNoRows) {
		var chatSessionID pgtype.UUID
		if p.IssueID.Valid && !p.CommentID.Valid {
			authorType := "agent"
			if p.SystemNotification {
				authorType = "system"
			}
			comment, commentErr := s.q.CreateComment(ctx, db.CreateCommentParams{
				IssueID: p.IssueID, WorkspaceID: p.WorkspaceID, AuthorType: authorType,
				AuthorID: p.AgentID, Content: p.Content, Type: "comment",
				ParentID: p.ParentCommentID, SourceTaskID: p.SourceTaskID,
			})
			if commentErr != nil {
				return ProactivePushResult{}, fmt.Errorf("persist proactive issue comment: %w", commentErr)
			}
			sourceCommentID = comment.ID
		} else if !p.IssueID.Valid {
			previous, previousErr := s.q.GetLatestProactiveChatDelivery(ctx, db.GetLatestProactiveChatDeliveryParams{
				InstallationID: inst.ID, AgentID: p.AgentID,
			})
			if previousErr == nil {
				chatSessionID = previous.ChatSessionID
			} else if errors.Is(previousErr, pgx.ErrNoRows) {
				session, sessionErr := s.q.CreateChatSession(ctx, db.CreateChatSessionParams{
					WorkspaceID: p.WorkspaceID, AgentID: p.AgentID, CreatorID: inst.InstallerUserID,
					Title: proactiveChatTitle(agent.Name),
				})
				if sessionErr != nil {
					return ProactivePushResult{}, fmt.Errorf("create proactive chat session: %w", sessionErr)
				}
				chatSessionID = session.ID
			} else {
				return ProactivePushResult{}, fmt.Errorf("load proactive chat session: %w", previousErr)
			}
			if _, messageErr := s.q.CreateChatMessage(ctx, db.CreateChatMessageParams{
				ChatSessionID: chatSessionID, Role: "assistant", Content: p.Content,
			}); messageErr != nil {
				return ProactivePushResult{}, fmt.Errorf("persist proactive chat message: %w", messageErr)
			}
			_ = s.q.TouchChatSession(ctx, chatSessionID)
		}
		created, createErr := s.q.GetOrCreateProactiveDelivery(ctx, db.GetOrCreateProactiveDeliveryParams{
			WorkspaceID: p.WorkspaceID, InstallationID: inst.ID, ChannelType: channelTypeFeishu,
			RequestKey: textOrNull(p.IdempotencyKey), RouteType: routeType, ReplyPolicy: p.ReplyPolicy,
			ChatSessionID: chatSessionID, IssueID: p.IssueID, AgentID: p.AgentID, SourceUserID: inst.InstallerUserID,
			DestinationChannelUserID: textOrNull(binding.ChannelUserID),
			DestinationChatID:        textOrNull(string(target.chatID)),
			ChatType:                 textOrNull(target.chatType),
		})
		if createErr != nil {
			return ProactivePushResult{}, fmt.Errorf("create proactive delivery: %w", createErr)
		}
		delivery = proactiveDeliveryRow(created)
	} else if err != nil {
		return ProactivePushResult{}, fmt.Errorf("load proactive delivery: %w", err)
	}
	if p.CommentID.Valid && (delivery.WorkspaceID != p.WorkspaceID || delivery.IssueID != p.IssueID) {
		return ProactivePushResult{}, errors.New("notification key belongs to another issue")
	}
	messages, err := s.q.ListChannelDeliveryMessages(ctx, delivery.ID)
	if err != nil {
		return ProactivePushResult{}, fmt.Errorf("list proactive messages: %w", err)
	}
	for _, message := range messages {
		if message.Status == "sent" && message.ChannelMessageID.Valid && (!p.CommentID.Valid || message.SourceCommentID == p.CommentID) {
			return ProactivePushResult{InstallationID: inst.ID, DeliveryID: delivery.ID, MessageID: message.ChannelMessageID.String, Duplicate: true}, nil
		}
	}
	message, err := s.q.CreateChannelDeliveryMessage(ctx, db.CreateChannelDeliveryMessageParams{
		DeliveryID: delivery.ID, SourceCommentID: sourceCommentID, IdempotencyKey: "proactive:" + p.IdempotencyKey,
	})
	if err != nil {
		return ProactivePushResult{}, fmt.Errorf("create proactive message: %w", err)
	}
	if p.CommentID.Valid && message.SourceCommentID != p.CommentID {
		return ProactivePushResult{}, errors.New("notification key belongs to another comment")
	}
	if p.IssueID.Valid && p.Event != "" && !p.SystemNotification {
		details, _ := json.Marshal(map[string]string{"event": p.Event, "source_task_id": uuidString(p.SourceTaskID)})
		if err := s.q.RecordChannelNotification(ctx, db.RecordChannelNotificationParams{
			DeliveryID: delivery.ID, WorkspaceID: p.WorkspaceID, IssueID: p.IssueID, AgentID: p.AgentID, Details: details,
		}); err != nil {
			return ProactivePushResult{}, fmt.Errorf("record notification event: %w", err)
		}
	}
	secret, err := s.install.DecryptAppSecret(inst)
	if err != nil {
		return ProactivePushResult{}, err
	}
	creds := InstallationCredentials{AppID: inst.AppID, AppSecret: secret, Region: RegionOrDefault(inst.Region)}
	if inst.TenantKey.Valid {
		creds.TenantKey = inst.TenantKey.String
	}
	var messageID string
	if hasPost {
		sender, ok := s.client.(PostMessageSender)
		if !ok {
			return ProactivePushResult{}, errors.New("feishu client does not support rich-text posts")
		}
		messageID, err = sender.SendPostMessage(ctx, SendPostParams{
			InstallationID: creds, OpenID: OpenID(binding.ChannelUserID),
			ChatID: target.chatID, PostJSON: string(outboundPost), ReplyTarget: target.replyTarget(),
		})
	} else if containsMarkdown(outboundContent) {
		messageID, err = s.client.SendMarkdownCard(ctx, SendMarkdownCardParams{
			InstallationID: creds, OpenID: OpenID(binding.ChannelUserID),
			ChatID: target.chatID, Markdown: outboundContent, ReplyTarget: target.replyTarget(),
		})
	} else {
		messageID, err = s.client.SendTextMessage(ctx, SendTextParams{
			InstallationID: creds, OpenID: OpenID(binding.ChannelUserID),
			ChatID: target.chatID, Text: outboundContent, ReplyTarget: target.replyTarget(),
		})
	}
	if err != nil {
		_, _ = s.q.MarkChannelDeliveryMessageFailed(ctx, db.MarkChannelDeliveryMessageFailedParams{ID: message.ID, LastError: textOrNull("send_failed")})
		_, _ = s.q.SetChannelDeliveryStatus(ctx, db.SetChannelDeliveryStatusParams{ID: delivery.ID, Status: "failed", TerminalReason: textOrNull("send_failed")})
		return ProactivePushResult{}, fmt.Errorf("%w: %v", ErrNotificationDeliveryFailed, err)
	}
	if _, err := s.q.MarkChannelDeliveryMessageSent(ctx, db.MarkChannelDeliveryMessageSentParams{ID: message.ID, ChannelMessageID: textOrNull(messageID)}); err != nil {
		return ProactivePushResult{}, fmt.Errorf("%w: persist message id: %v", ErrNotificationDeliveryFailed, err)
	}
	_, _ = s.q.SetChannelDeliveryStatus(ctx, db.SetChannelDeliveryStatusParams{ID: delivery.ID, Status: "sent", TerminalReason: textOrNull("sent")})
	return ProactivePushResult{InstallationID: inst.ID, DeliveryID: delivery.ID, MessageID: messageID}, nil
}

// proactiveTopicTarget is where a proactive push lands.
type proactiveTopicTarget struct {
	// chatID is the conversation the push goes to. Empty means the push keeps
	// its historical path: a flat message to the bot owner.
	chatID ChatID
	// root is the topic root the push hangs under. Empty means there is no
	// topic to join.
	root string
	// chatType records the conversation kind on the delivery row.
	chatType string
}

// replyTarget is the thread the push replies into, if any.
func (t proactiveTopicTarget) replyTarget() ReplyTarget {
	if t.root == "" {
		return ReplyTarget{}
	}
	return ReplyTarget{MessageID: t.root, InThread: true}
}

// resolveProactiveTopic finds the issue topic a proactive push belongs in.
//
// A push is part of the work that produced it, so it follows that work into
// the conversation it ran in: the task knows its chat session, and that
// session's binding knows the Lark conversation and its kind. The topic is
// recorded per issue, so the conversation selects it.
//
// The recipient stays the bot owner, and so does the conversation: the chat
// must be the owner's own, because a push must never land in another
// member's direct chat.
func (s *DeliveryService) resolveProactiveTopic(ctx context.Context, inst Installation, p ProactivePushParams) proactiveTopicTarget {
	if !p.IssueID.Valid {
		slog.Warn("lark proactive push: the push names no issue", "task_id", p.SourceTaskID)
		return proactiveTopicTarget{}
	}
	workspace, err := s.q.GetWorkspace(ctx, p.WorkspaceID)
	if err != nil {
		slog.Warn("lark proactive push: load workspace failed", "workspace_id", p.WorkspaceID, "error", err)
		return proactiveTopicTarget{}
	}
	if !issueThreadEnabled(workspace) {
		return proactiveTopicTarget{}
	}
	chatSessionID, reason := s.chatSessionForPush(ctx, p)
	if !chatSessionID.Valid {
		slog.Warn("lark proactive push: no conversation for the topic",
			"issue_id", p.IssueID, "task_id", p.SourceTaskID, "reason", reason)
		return proactiveTopicTarget{}
	}
	binding, err := s.store.GetLarkChatSessionBindingBySession(ctx, chatSessionID)
	if err != nil {
		slog.Warn("lark proactive push: load conversation binding failed",
			"issue_id", p.IssueID, "chat_session_id", chatSessionID, "error", err)
		return proactiveTopicTarget{}
	}
	if binding.ChatType != string(ChatTypeP2P) {
		// A push reaches the bot OWNER, so it stays in the owner's own direct
		// chat. Opening a topic in a group would put the owner's message in
		// front of the whole group, which is a different thing from what a push
		// is for. Group topics are opened by the command and comment paths.
		slog.Warn("lark proactive push: only a direct chat can hold the topic",
			"issue_id", p.IssueID, "chat_type", binding.ChatType)
		return proactiveTopicTarget{}
	}
	session, err := s.q.GetChatSession(ctx, chatSessionID)
	if err != nil {
		slog.Warn("lark proactive push: load conversation failed",
			"issue_id", p.IssueID, "chat_session_id", chatSessionID, "error", err)
		return proactiveTopicTarget{}
	}
	if session.CreatorID != inst.InstallerUserID {
		slog.Warn("lark proactive push: conversation belongs to another member",
			"issue_id", p.IssueID, "chat_session_id", chatSessionID)
		return proactiveTopicTarget{}
	}
	chatID := outboundChatID(binding)

	// The topic may not exist yet: the message that opened the issue can have
	// been sent before the workspace opted in, or its own send may have failed.
	// Claiming the topic here opens it — the bot posts the entry message that
	// becomes the root, and the push hangs under it, so the issue's messages
	// stay together from the first one on.
	plan, planErr := resolveIssueTopic(ctx, s.q, issueThreadParams{
		WorkspaceID:    p.WorkspaceID,
		InstallationID: inst.ID,
		IssueID:        p.IssueID,
		ChatID:         string(chatID),
		ChatType:       binding.ChatType,
	})
	if planErr != nil {
		slog.Warn("lark proactive push: resolve issue topic failed",
			"issue_id", p.IssueID, "error", planErr)
		return proactiveTopicTarget{}
	}
	root := plan.root
	if plan.buildRoot {
		secret, secretErr := s.install.DecryptAppSecret(inst)
		if secretErr != nil {
			slog.Warn("lark proactive push: load installation secret failed",
				"issue_id", p.IssueID, "error", secretErr)
			return proactiveTopicTarget{}
		}
		creds := InstallationCredentials{AppID: inst.AppID, AppSecret: secret, Region: RegionOrDefault(inst.Region)}
		if inst.TenantKey.Valid {
			creds.TenantKey = inst.TenantKey.String
		}
		entryText := issueTopicEntryText(issueIdentifier(plan.workspace, plan.issue), plan.issue.Title)
		entry, entryErr := openIssueTopic(ctx, slog.Default(), s.q, plan, entryText, func(ctx context.Context, text string) (string, error) {
			return s.client.SendTextMessage(ctx, SendTextParams{
				InstallationID: creds,
				ChatID:         chatID,
				Text:           text,
			})
		})
		if entryErr != nil {
			slog.Warn("lark proactive push: open issue topic failed",
				"issue_id", p.IssueID, "error", entryErr)
			return proactiveTopicTarget{}
		}
		root = entry.MessageID
	}
	if root == "" {
		slog.Warn("lark proactive push: the issue has no topic in this conversation",
			"issue_id", p.IssueID, "chat_id", string(chatID))
		return proactiveTopicTarget{}
	}
	return proactiveTopicTarget{chatID: chatID, root: root, chatType: binding.ChatType}
}

// chatSessionForPush finds the conversation a push belongs to.
//
// The push's own task is only a hint, and often not even that: an agent that
// opened the issue from a plain chat ran under a CHAT task, which carries no
// issue id, so the push arrives without a task that points at a conversation.
// The conversation is therefore looked up on the ISSUE, where it is always
// recorded:
//
//   - An issue opened by an agent run records the TASK that opened it, so the
//     conversation is one lookup further away.
//   - An issue opened by a channel command records the CONVERSATION itself.
//
// The reason string says which lookup failed, so a push that stays flat can be
// traced from the logs.
func (s *DeliveryService) chatSessionForPush(ctx context.Context, p ProactivePushParams) (pgtype.UUID, string) {
	if p.SourceTaskID.Valid {
		task, err := s.q.GetAgentTask(ctx, p.SourceTaskID)
		if err != nil {
			return pgtype.UUID{}, "task not found"
		}
		if task.ChatSessionID.Valid {
			return task.ChatSessionID, ""
		}
	}
	issue, err := s.q.GetIssue(ctx, p.IssueID)
	if err != nil {
		return pgtype.UUID{}, "issue not found"
	}
	if !issue.OriginID.Valid {
		return pgtype.UUID{}, "the issue records no origin"
	}
	if issue.OriginType.String == issueOriginTypeAgentCreate {
		origin, originErr := s.q.GetAgentTask(ctx, issue.OriginID)
		if originErr == nil && origin.ChatSessionID.Valid {
			return origin.ChatSessionID, ""
		}
	}
	// The origin of a channel-opened issue IS the conversation.
	if conversation, ok := issueOriginConversation(issue); ok {
		if _, sessionErr := s.q.GetChatSession(ctx, conversation); sessionErr == nil {
			return conversation, ""
		}
	}
	return pgtype.UUID{}, "the issue origin is neither a task with a conversation nor a conversation"
}

func flattenOutboundPost(raw json.RawMessage) (string, error) {
	var locales map[string]json.RawMessage
	if err := json.Unmarshal(raw, &locales); err != nil || len(locales) == 0 {
		return "", errors.New("Feishu post must be a non-empty locale object")
	}
	keys := make([]string, 0, len(locales))
	for key := range locales {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	selected := locales["zh_cn"]
	if len(selected) == 0 {
		selected = locales[keys[0]]
	}
	content := strings.TrimSpace(flattenPostContent(string(selected)))
	if content == "" {
		return "", errors.New("Feishu post has no readable content")
	}
	return content, nil
}

type outboundPostLocale struct {
	Title   string             `json:"title"`
	Content [][]map[string]any `json:"content"`
}

func appendFooterToPost(raw json.RawMessage, footer string) (json.RawMessage, error) {
	var locales map[string]outboundPostLocale
	if err := json.Unmarshal(raw, &locales); err != nil || len(locales) == 0 {
		return nil, errors.New("Feishu post must be a non-empty locale object")
	}
	for locale, post := range locales {
		post.Content = append(post.Content,
			[]map[string]any{{"tag": "text", "text": " "}},
			[]map[string]any{{"tag": "text", "text": "──────────"}},
			[]map[string]any{{"tag": "text", "text": footer}},
		)
		locales[locale] = post
	}
	encoded, err := json.Marshal(locales)
	if err != nil {
		return nil, fmt.Errorf("encode Feishu post footer: %w", err)
	}
	return encoded, nil
}

func proactiveMessageFooter(agentName, issueIdentifier string) string {
	agentName = strings.TrimSpace(agentName)
	if agentName == "" {
		agentName = "agent"
	}
	footer := "from " + agentName
	if issueIdentifier != "" {
		footer += " (issue " + issueIdentifier + ")"
	}
	return footer
}

func appendMessageFooter(content, footer string) string {
	return strings.TrimSpace(content) + "\n\n──────────\n" + footer
}

func proactiveChatTitle(agentName string) string {
	agentName = strings.TrimSpace(agentName)
	if agentName == "" {
		return "Feishu proactive chat"
	}
	return agentName + " · Feishu proactive chat"
}

func selectSingleAccessibleInstallation(installations []Installation) (Installation, error) {
	switch len(installations) {
	case 0:
		return Installation{}, ErrNoAccessibleInstallation
	case 1:
		return installations[0], nil
	default:
		ids := make([]string, 0, len(installations))
		for _, installation := range installations {
			ids = append(ids, uuidString(installation.ID))
		}
		return Installation{}, fmt.Errorf("%w; pass --installation-id with one of: %s", ErrAmbiguousInstallations, strings.Join(ids, ", "))
	}
}

func proactiveDeliveryRow(row db.GetOrCreateProactiveDeliveryRow) db.ChannelDelivery {
	return db.ChannelDelivery{
		ID: row.ID, WorkspaceID: row.WorkspaceID, InstallationID: row.InstallationID,
		ChannelType: row.ChannelType, Kind: row.Kind, RequestKey: row.RequestKey,
		RouteType: row.RouteType, ReplyPolicy: row.ReplyPolicy, TaskID: row.TaskID,
		ChatSessionID: row.ChatSessionID, IssueID: row.IssueID, AgentID: row.AgentID,
		SourceUserID: row.SourceUserID, DestinationChannelUserID: row.DestinationChannelUserID,
		DestinationChatID: row.DestinationChatID, DestinationThreadID: row.DestinationThreadID,
		DestinationMessageID: row.DestinationMessageID, ChatType: row.ChatType, Status: row.Status,
		LeaseToken: row.LeaseToken, LeaseExpiresAt: row.LeaseExpiresAt,
		AttemptCount: row.AttemptCount, NextAttemptAt: row.NextAttemptAt,
		TerminalReason: row.TerminalReason, LastError: row.LastError,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
