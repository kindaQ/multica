package lark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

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
	Card               json.RawMessage
	CardAnchorKey      string
	IdempotencyKey     string
	ReplyPolicy        string
}

type ProactivePushResult struct {
	InstallationID pgtype.UUID
	DeliveryID     pgtype.UUID
	MessageID      string
	Duplicate      bool
	Skipped        bool
}

const defaultProgressHeartbeatMinutes = 30

// progressHeartbeatInterval is the minimum quiet period between outward
// progress messages on the same Issue. Approval, blocked, and completion
// notifications bypass it.
func progressHeartbeatInterval() time.Duration {
	minutes := defaultProgressHeartbeatMinutes
	if raw := strings.TrimSpace(os.Getenv("MULTICA_PROGRESS_HEARTBEAT_MINUTES")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			minutes = parsed
		}
	}
	return time.Duration(minutes) * time.Minute
}

// shouldThrottleProgress keeps routine progress notifications quiet while the
// Issue has already spoken recently, so the user sees steady heartbeat updates
// without being flooded by every intermediate status change.
func (s *DeliveryService) shouldThrottleProgress(ctx context.Context, p ProactivePushParams) bool {
	if p.SystemNotification || p.Event != "progress" || !p.IssueID.Valid {
		return false
	}
	activities, err := s.q.ListActivitiesForIssue(ctx, db.ListActivitiesForIssueParams{
		IssueID: p.IssueID, Limit: 50,
	})
	if err != nil {
		return false
	}
	cutoff := time.Now().Add(-progressHeartbeatInterval())
	for i := len(activities) - 1; i >= 0; i-- {
		activity := activities[i]
		if activity.Action != "channel_notification" || !activity.CreatedAt.Valid {
			continue
		}
		return activity.CreatedAt.Time.After(cutoff)
	}
	return false
}

var (
	ErrNoAccessibleInstallation   = errors.New("no active Feishu Bot is available to this agent")
	ErrAmbiguousInstallations     = errors.New("multiple active Feishu Bots are available")
	ErrNotificationDeliveryFailed = errors.New("Feishu notification delivery failed")
	ErrInternalIssueComment       = errors.New("internal notes and agent/squad handoff comments stay in the Issue and cannot be sent to Feishu; send user-facing content as a separate notification")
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
	storage   NotificationStorage
}

func NewDeliveryService(q *db.Queries, store *ChannelStore, install *InstallationService, client APIClient, txStarter deliveryTxStarter, storage NotificationStorage) *DeliveryService {
	return &DeliveryService{q: q, store: store, install: install, client: client, txStarter: txStarter, storage: storage}
}

func (s *DeliveryService) Push(ctx context.Context, p ProactivePushParams) (ProactivePushResult, error) {
	if !p.CommentID.Valid {
		if s == nil || s.txStarter == nil {
			return ProactivePushResult{}, errors.New("notification transaction service is unavailable")
		}
		tx, err := s.txStarter.Begin(ctx)
		if err != nil {
			return ProactivePushResult{}, err
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", uuidString(p.WorkspaceID)+":"+p.IdempotencyKey); err != nil {
			return ProactivePushResult{}, err
		}
		copy := *s
		copy.q = s.q.WithTx(tx)
		copy.store = NewChannelStore(copy.q)
		result, sendErr := copy.push(ctx, p)
		if err = tx.Commit(ctx); err != nil {
			return ProactivePushResult{}, fmt.Errorf("%w: commit notification: %v", ErrNotificationDeliveryFailed, err)
		}
		return result, sendErr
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
	copy.store = NewChannelStore(copy.q)
	comment, err := copy.q.GetCommentForNotificationUpdate(ctx, db.GetCommentForNotificationUpdateParams{ID: p.CommentID, WorkspaceID: p.WorkspaceID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ProactivePushResult{}, fmt.Errorf("%w: load comment: %v", ErrNotificationDeliveryFailed, err)
	}
	if err != nil || comment.IssueID != p.IssueID || comment.AuthorType != "agent" || comment.Type != "comment" {
		return ProactivePushResult{}, errors.New("comment_id must reference an agent comment in this issue")
	}
	if isInternalIssueComment(comment.Content) {
		return ProactivePushResult{}, ErrInternalIssueComment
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
	p.CardAnchorKey = strings.TrimSpace(p.CardAnchorKey)
	hasCard := len(p.Card) > 0
	if hasCard {
		if len(p.Card) > 20*1024 || !json.Valid(p.Card) {
			return ProactivePushResult{}, errors.New("Feishu card must be valid JSON within 20KB")
		}
		if len(p.CardAnchorKey) > 128 {
			return ProactivePushResult{}, errors.New("card anchor key is too long")
		}
		if p.CardAnchorKey != "" {
			p.IdempotencyKey = "card_anchor:" + p.CardAnchorKey
		}
		if p.Content == "" {
			p.Content = cardSummaryText(p.Card)
		}
	} else if p.CardAnchorKey != "" {
		return ProactivePushResult{}, errors.New("card_anchor_key requires a card")
	}
	hasContent := p.Content != ""
	hasPost := len(p.Post) > 0
	if !p.CommentID.Valid && !hasCard && hasContent == hasPost {
		return ProactivePushResult{}, errors.New("exactly one of content or post is required")
	}
	if p.IdempotencyKey == "" || !p.WorkspaceID.Valid || !p.AgentID.Valid {
		return ProactivePushResult{}, errors.New("workspace, agent, message, and idempotency key are required")
	}
	if hasPost && !hasCard {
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
	if s.shouldThrottleProgress(ctx, p) {
		return ProactivePushResult{InstallationID: p.InstallationID, Duplicate: true, Skipped: true}, nil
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
	outboundPost := p.Post
	if hasPost {
		outboundPost, err = appendFooterToPost(p.Post, footer)
		if err != nil {
			return ProactivePushResult{}, err
		}
		if len(outboundPost) > 20*1024 {
			return ProactivePushResult{}, errors.New("Feishu post exceeds 20KB")
		}
	}
	routeType := "chat"
	var target proactiveTopicTarget
	if p.IssueID.Valid {
		routeType = "issue"
		group, groupErr := issueOriginGroup(ctx, s.q, p.WorkspaceID, inst.ID, p.IssueID)
		if groupErr != nil {
			return ProactivePushResult{}, fmt.Errorf("load issue creation group: %w", groupErr)
		}
		if group != "" {
			target = proactiveTopicTarget{chatID: ChatID(group), chatType: string(ChatTypeGroup)}
		}
	}
	var destinationUser pgtype.Text
	if target.chatID == "" {
		binding, err := s.q.GetChannelUserBindingForMulticaUser(ctx, db.GetChannelUserBindingForMulticaUserParams{
			InstallationID: inst.ID, MulticaUserID: inst.InstallerUserID,
		})
		if err != nil {
			return ProactivePushResult{}, fmt.Errorf("installation owner has no Feishu identity binding: %w", err)
		}
		destinationUser = textOrNull(binding.ChannelUserID)
		target = s.resolveProactiveTopic(ctx, inst, p)
	}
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
			DestinationChannelUserID: destinationUser,
			DestinationChatID:        textOrNull(string(target.chatID)),
			DestinationThreadID:      textOrNull(target.root),
			DestinationMessageID:     textOrNull(target.root),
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
	if delivery.WorkspaceID != p.WorkspaceID || delivery.IssueID != p.IssueID || (!p.CommentID.Valid && delivery.AgentID != p.AgentID) {
		return ProactivePushResult{}, errors.New("notification key belongs to another target")
	}
	if p.CommentID.Valid && delivery.TerminalReason.String == "attachment_failed" {
		return ProactivePushResult{}, fmt.Errorf("%w: retry the original rich-text notification to finish saving its images", ErrNotificationDeliveryFailed)
	}
	key := "proactive:" + p.IdempotencyKey
	if p.CommentID.Valid && delivery.Kind != "proactive_push" {
		key = "comment:" + uuidString(p.CommentID)
	}
	for _, message := range messages {
		if !sourceCommentID.Valid && message.SourceCommentID.Valid {
			sourceCommentID = message.SourceCommentID
		}
	}
	message, err := s.q.CreateChannelDeliveryMessage(ctx, db.CreateChannelDeliveryMessageParams{
		DeliveryID: delivery.ID, SourceCommentID: sourceCommentID, IdempotencyKey: key,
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
	var attachments []db.Attachment
	if sourceCommentID.Valid {
		attachments, err = s.q.ListAttachmentsByComment(ctx, db.ListAttachmentsByCommentParams{CommentID: sourceCommentID, WorkspaceID: p.WorkspaceID})
		if err != nil {
			return ProactivePushResult{}, err
		}
	}
	duplicate := notificationPartsSent(messages, key, attachments)
	// Supplements for earlier deliveries also follow the creation group.
	if delivery.Kind == "proactive_push" || target.chatType == string(ChatTypeGroup) {
		delivery.ChatType = textOrNull(target.chatType)
		delivery.DestinationChatID = textOrNull(string(target.chatID))
		delivery.DestinationChannelUserID = destinationUser
		delivery.DestinationMessageID = textOrNull(target.root)
		delivery.DestinationThreadID = textOrNull(target.root)
	}
	var messageID string
	if hasCard {
		messageID, err = s.sendCardDeliveryMessage(ctx, creds, delivery, p, message)
	} else {
		patcher := NewPatcher(NewChannelStore(s.q), s.install, s.client, PatcherConfig{AttachmentStorage: s.storage})
		messageID, err = patcher.sendCommentParts(ctx, s.q, delivery, deliveryComment{id: sourceCommentID, content: p.Content}, attachments, key, footer, outboundPost)
	}
	if err != nil {
		_, _ = s.q.SetChannelDeliveryStatus(ctx, db.SetChannelDeliveryStatusParams{ID: delivery.ID, Status: "failed", TerminalReason: textOrNull("send_failed")})
		return ProactivePushResult{}, fmt.Errorf("%w: %v", ErrNotificationDeliveryFailed, err)
	}
	if hasPost && sourceCommentID.Valid {
		if err := s.persistPostImages(ctx, creds, p, sourceCommentID, messageID); err != nil {
			_, _ = s.q.SetChannelDeliveryStatus(ctx, db.SetChannelDeliveryStatusParams{ID: delivery.ID, Status: "failed", TerminalReason: textOrNull("attachment_failed")})
			return ProactivePushResult{}, fmt.Errorf("%w: %v", ErrNotificationDeliveryFailed, err)
		}
	}
	_, _ = s.q.SetChannelDeliveryStatus(ctx, db.SetChannelDeliveryStatusParams{ID: delivery.ID, Status: "sent", TerminalReason: textOrNull("sent")})
	return ProactivePushResult{InstallationID: inst.ID, DeliveryID: delivery.ID, MessageID: messageID, Duplicate: duplicate}, nil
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

// resolveProactiveTopic sends issue pushes to the installation owner's direct
// conversation and reuses the issue topic in that conversation.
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
	chatID, reason := s.chatForPush(ctx, inst, p)
	if chatID == "" {
		slog.Warn("lark proactive push: no conversation for the topic",
			"issue_id", p.IssueID, "task_id", p.SourceTaskID, "reason", reason)
		return proactiveTopicTarget{}
	}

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
		ChatType:       string(ChatTypeP2P),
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
	return proactiveTopicTarget{chatID: chatID, root: root, chatType: string(ChatTypeP2P)}
}

// chatForPush uses the recipient's issue replies before consulting creation
// provenance. Issue tasks and delegated work do not need a chat session.
func (s *DeliveryService) chatForPush(ctx context.Context, inst Installation, p ProactivePushParams) (ChatID, string) {
	chatID, err := s.q.GetLatestIssueDirectChatForUser(ctx, db.GetLatestIssueDirectChatForUserParams{
		WorkspaceID: p.WorkspaceID, InstallationID: inst.ID,
		IssueID: p.IssueID, SourceUserID: inst.InstallerUserID,
	})
	if err == nil {
		return ChatID(chatID), ""
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Sprintf("load recipient issue conversation: %v", err)
	}
	chatSessionID, reason := s.chatSessionForPush(ctx, p)
	if !chatSessionID.Valid {
		return "", reason
	}
	binding, err := s.store.GetLarkChatSessionBindingBySession(ctx, chatSessionID)
	if err != nil {
		return "", fmt.Sprintf("load conversation binding: %v", err)
	}
	if binding.InstallationID != inst.ID || binding.ChatType != string(ChatTypeP2P) {
		return "", "conversation is not a direct chat on this installation"
	}
	session, err := s.q.GetChatSession(ctx, chatSessionID)
	if err != nil {
		return "", fmt.Sprintf("load conversation: %v", err)
	}
	if session.WorkspaceID != p.WorkspaceID || session.CreatorID != inst.InstallerUserID {
		return "", "conversation belongs to another workspace or member"
	}
	return outboundChatID(binding), ""
}

// chatSessionForPush finds a source conversation when the recipient has not
// replied to the issue yet. An agent-created issue references its creating task;
// a channel-created issue references the conversation itself.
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

func cardSummaryText(card json.RawMessage) string {
	var parsed struct {
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
		} `json:"header"`
		Title string `json:"title"`
	}
	if json.Unmarshal(card, &parsed) == nil {
		if parsed.Header.Title.Content != "" {
			return parsed.Header.Title.Content
		}
		if parsed.Title != "" {
			return parsed.Title
		}
	}
	return "工作区总览卡片"
}

func (s *DeliveryService) sendCardDeliveryMessage(ctx context.Context, creds InstallationCredentials, delivery db.ChannelDelivery, p ProactivePushParams, message db.ChannelDeliveryMessage) (string, error) {
	messages, err := s.q.ListChannelDeliveryMessages(ctx, delivery.ID)
	if err != nil {
		return "", fmt.Errorf("list card delivery messages: %w", err)
	}
	for _, existing := range messages {
		if existing.Status == "sent" && existing.ChannelMessageID.Valid && existing.ChannelMessageID.String != "" {
			if err := s.client.PatchInteractiveCard(ctx, PatchCardParams{
				InstallationID:    creds,
				LarkCardMessageID: existing.ChannelMessageID.String,
				CardJSON:          string(p.Card),
			}); err != nil {
				return "", err
			}
			return existing.ChannelMessageID.String, nil
		}
	}
	cardID, err := s.client.SendInteractiveCard(ctx, SendCardParams{
		InstallationID: creds,
		ChatID:         ChatID(delivery.DestinationChatID.String),
		OpenID:         OpenID(delivery.DestinationChannelUserID.String),
		CardJSON:       string(p.Card),
	})
	if err != nil {
		return "", err
	}
	if p.CardAnchorKey != "" {
		if pinner, ok := s.client.(CardPinner); ok {
			if pinErr := pinner.PinMessage(ctx, PinMessageParams{InstallationID: creds, MessageID: cardID}); pinErr != nil {
				slog.Warn("lark card push: pin failed", "message_id", cardID, "error", pinErr)
			}
		}
	}
	if _, err := s.q.MarkChannelDeliveryMessageSent(ctx, db.MarkChannelDeliveryMessageSentParams{
		ID: message.ID, ChannelMessageID: textOrNull(cardID),
	}); err != nil {
		return "", fmt.Errorf("persist card delivery message id: %w", err)
	}
	return cardID, nil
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
