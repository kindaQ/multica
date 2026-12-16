package lark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"strings"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const (
	maxOutboundImageBytes = 10 << 20
	maxOutboundFileBytes  = 30 << 20
)

// AttachmentStorage reads only objects already linked to the delivered comment.
type AttachmentStorage interface {
	KeyFromURL(string) string
	GetReader(context.Context, string) (io.ReadCloser, error)
}

type UploadMediaParams struct {
	InstallationID InstallationCredentials
	Filename       string
	ContentType    string
	Data           []byte
	Image          bool
}

type SendFileParams struct {
	FileType       string
	UUID           string
	InstallationID InstallationCredentials
	ChatID         ChatID
	OpenID         OpenID
	FileKey        string
	ReplyTarget    ReplyTarget
}

type AttachmentMessageSender interface {
	PostMessageSender
	UploadMessageMedia(context.Context, UploadMediaParams) (string, error)
	SendFileMessage(context.Context, SendFileParams) (string, error)
}

func inlineCommentImage(a db.Attachment) bool {
	if a.SizeBytes <= 0 || a.SizeBytes > maxOutboundImageBytes {
		return false
	}
	mediaType, _, _ := mime.ParseMediaType(a.ContentType)
	switch strings.ToLower(mediaType) {
	case "image/jpeg", "image/png", "image/webp", "image/gif", "image/bmp", "image/x-ms-bmp", "image/x-icon", "image/vnd.microsoft.icon", "image/tiff", "image/heic":
		return true
	}
	return false
}

func (p *Patcher) uploadCommentAttachment(ctx context.Context, sender AttachmentMessageSender, creds InstallationCredentials, a db.Attachment, image bool) (string, error) {
	limit := int64(maxOutboundFileBytes)
	if image {
		limit = maxOutboundImageBytes
	}
	if a.SizeBytes <= 0 || a.SizeBytes > limit {
		return "", fmt.Errorf("attachment %s exceeds Feishu size limits", a.Filename)
	}
	if p.cfg.AttachmentStorage == nil {
		return "", errors.New("comment attachment storage is unavailable")
	}
	key := p.cfg.AttachmentStorage.KeyFromURL(a.Url)
	if key == "" {
		return "", fmt.Errorf("attachment %s has no storage key", a.Filename)
	}
	r, err := p.cfg.AttachmentStorage.GetReader(ctx, key)
	if err != nil {
		return "", fmt.Errorf("read attachment %s: %w", a.Filename, err)
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return "", fmt.Errorf("read attachment %s: %w", a.Filename, err)
	}
	if int64(len(data)) != a.SizeBytes || int64(len(data)) > limit {
		return "", fmt.Errorf("attachment %s size does not match stored content", a.Filename)
	}
	return sender.UploadMessageMedia(ctx, UploadMediaParams{InstallationID: creds, Filename: a.Filename, ContentType: a.ContentType, Data: data, Image: image})
}

func (p *Patcher) sendCommentAttachments(ctx context.Context, dq deliveryQueries, delivery db.ChannelDelivery, comment deliveryComment) error {
	attachments, err := p.queries.ListAttachmentsByComment(ctx, db.ListAttachmentsByCommentParams{CommentID: comment.id, WorkspaceID: delivery.WorkspaceID})
	if err != nil {
		return fmt.Errorf("list comment attachments: %w", err)
	}
	_, err = p.sendCommentParts(ctx, dq, delivery, comment, attachments, "comment:"+uuidString(comment.id), p.deliveryFooter(ctx, delivery), nil)
	return err
}

// sendCommentParts is shared by automatic replies, supplements and proactive pushes.
func (p *Patcher) sendCommentParts(ctx context.Context, dq deliveryQueries, delivery db.ChannelDelivery, comment deliveryComment, attachments []db.Attachment, key, footer string, post json.RawMessage) (string, error) {
	if comment.content == "" && len(attachments) == 0 && len(post) == 0 {
		return "", nil
	}
	sender, ok := p.client.(AttachmentMessageSender)
	if !ok && len(attachments) > 0 {
		return "", errors.New("comment attachment sender is unavailable")
	}
	var images, files []db.Attachment
	for _, a := range attachments {
		if a.WorkspaceID != delivery.WorkspaceID || a.IssueID != delivery.IssueID || a.CommentID != comment.id || a.SourceContextID.Valid {
			return "", errors.New("comment attachment owner does not match delivery")
		}
		if inlineCommentImage(a) {
			images = append(images, a)
		} else {
			files = append(files, a)
		}
	}
	content := comment.content
	if footer != "" {
		content = appendMessageFooter(content, footer)
	}
	bodySender := p.textDeliverySender(ctx, delivery, key, content)
	if len(post) > 0 {
		postSender, ok := p.client.(PostMessageSender)
		if !ok {
			return "", errors.New("post sender is unavailable")
		}
		bodySender = func(creds InstallationCredentials, target ReplyTarget) (string, error) {
			return postSender.SendPostMessage(ctx, SendPostParams{InstallationID: creds, ChatID: ChatID(delivery.DestinationChatID.String), OpenID: OpenID(delivery.DestinationChannelUserID.String), PostJSON: string(post), ReplyTarget: target, UUID: deliveryRequestUUID(delivery, key)})
		}
	} else if len(images) > 0 {
		// Reuse successful uploads if sending into a deleted topic needs a retry.
		imageKeys := make([]string, len(images))
		bodySender = func(creds InstallationCredentials, target ReplyTarget) (string, error) {
			rows := make([][]map[string]string, 0, len(images)+1)
			if content != "" {
				rows = append(rows, []map[string]string{{"tag": "md", "text": content}})
			}
			for i, a := range images {
				if imageKeys[i] == "" {
					uploaded, err := p.uploadCommentAttachment(ctx, sender, creds, a, true)
					if err != nil {
						return "", err
					}
					imageKeys[i] = uploaded
				}
				rows = append(rows, []map[string]string{{"tag": "img", "image_key": imageKeys[i]}})
			}
			post, err := json.Marshal(map[string]any{"zh_cn": map[string]any{"content": rows}})
			if err != nil {
				return "", err
			}
			return sender.SendPostMessage(ctx, SendPostParams{InstallationID: creds, ChatID: ChatID(delivery.DestinationChatID.String), OpenID: OpenID(delivery.DestinationChannelUserID.String), PostJSON: string(post), ReplyTarget: target, UUID: deliveryRequestUUID(delivery, key)})
		}
	}
	bodyID, err := p.sendDeliveryPart(ctx, dq, delivery, comment.id, key, 0, nil, bodySender)
	if err != nil {
		return "", err
	}
	// File replies belong to the body message's topic, including when the
	// original conversation did not yet have a thread.
	target := ReplyTarget{MessageID: bodyID, InThread: true}
	var failures []error
	for i, a := range files {
		fileKey := ""
		partKey := key + ":attachment:" + uuidString(a.ID)
		_, err := p.sendDeliveryPart(ctx, dq, delivery, comment.id, partKey, int32(i+1), &target, func(creds InstallationCredentials, reply ReplyTarget) (string, error) {
			if fileKey == "" {
				uploaded, err := p.uploadCommentAttachment(ctx, sender, creds, a, false)
				if err != nil {
					return "", err
				}
				fileKey = uploaded
			}
			return sender.SendFileMessage(ctx, SendFileParams{InstallationID: creds, ChatID: ChatID(delivery.DestinationChatID.String), OpenID: OpenID(delivery.DestinationChannelUserID.String), FileKey: fileKey, ReplyTarget: reply, UUID: deliveryRequestUUID(delivery, partKey)})
		})
		if err != nil {
			failures = append(failures, fmt.Errorf("send attachment %s: %w", a.Filename, err))
		}
	}
	return bodyID, errors.Join(failures...)
}
