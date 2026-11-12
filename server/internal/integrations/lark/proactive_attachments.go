package lark

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// NotificationStorage keeps outgoing images available in their Issue comment.
type NotificationStorage interface {
	AttachmentStorage
	Upload(context.Context, string, []byte, string, string) (string, error)
}

type uploadedImageDownloader interface {
	DownloadUploadedImage(context.Context, InstallationCredentials, string) (DownloadedResource, error)
}

// postCommentContent omits image placeholders; the comment renders attached images.
// All locales' images are preserved, with repeated keys stored once.
func postCommentContent(raw json.RawMessage) (string, []string, error) {
	var locales map[string]outboundPostLocale
	if err := json.Unmarshal(raw, &locales); err != nil || len(locales) == 0 {
		return "", nil, errors.New("invalid Feishu post")
	}
	names := make([]string, 0, len(locales))
	for name := range locales {
		names = append(names, name)
	}
	sort.Strings(names)
	selected := names[0]
	if _, ok := locales["zh_cn"]; ok {
		selected = "zh_cn"
	}
	var keys []string
	seen := map[string]bool{}
	for _, name := range names {
		post := locales[name]
		var rows [][]map[string]any
		for _, row := range post.Content {
			var spans []map[string]any
			for _, span := range row {
				if span["tag"] == "img" {
					key, _ := span["image_key"].(string)
					if strings.TrimSpace(key) == "" {
						return "", nil, errors.New("post image has no image_key")
					}
					if !seen[key] {
						keys = append(keys, key)
						seen[key] = true
					}
				} else {
					spans = append(spans, span)
				}
			}
			if len(spans) > 0 {
				rows = append(rows, spans)
			}
		}
		post.Content = rows
		locales[name] = post
	}
	encoded, err := json.Marshal(locales[selected])
	if err != nil {
		return "", nil, err
	}
	return strings.TrimSpace(flattenPostContent(string(encoded))), keys, nil
}

func (s *DeliveryService) persistPostImages(ctx context.Context, creds InstallationCredentials, p ProactivePushParams, commentID pgtype.UUID) error {
	content, keys, err := postCommentContent(p.Post)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return nil
	}
	downloader, ok := s.client.(uploadedImageDownloader)
	if !ok || s.storage == nil {
		return errors.New("notification image storage is unavailable")
	}
	for _, key := range keys {
		id := pgtype.UUID{Bytes: uuid.NewSHA1(uuid.UUID(commentID.Bytes), []byte(key)), Valid: true}
		existing, err := s.q.GetAttachment(ctx, db.GetAttachmentParams{ID: id, WorkspaceID: p.WorkspaceID})
		if err == nil {
			if existing.CommentID != commentID || existing.IssueID != p.IssueID {
				return errors.New("image belongs to another comment")
			}
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		image, err := downloader.DownloadUploadedImage(ctx, creds, key)
		if err != nil {
			return fmt.Errorf("download notification image: %w", err)
		}
		if len(image.Data) == 0 || len(image.Data) > maxOutboundImageBytes {
			return errors.New("invalid notification image size")
		}
		ct := http.DetectContentType(image.Data)
		if !strings.HasPrefix(ct, "image/") {
			return errors.New("notification image resource is not an image")
		}
		filename := "feishu-image-" + uuidString(id) + mediaExtension(ct)
		objectKey := "workspaces/" + uuidString(p.WorkspaceID) + "/attachments/" + uuidString(id) + "/" + filename
		link, err := s.storage.Upload(ctx, objectKey, image.Data, ct, filename)
		if err != nil {
			return fmt.Errorf("store notification image: %w", err)
		}
		_, err = s.q.CreateAttachment(ctx, db.CreateAttachmentParams{ID: id, WorkspaceID: p.WorkspaceID, IssueID: p.IssueID, CommentID: commentID, UploaderType: "agent", UploaderID: p.AgentID, Filename: filename, Url: link, ContentType: ct, SizeBytes: int64(len(image.Data))})
		if err != nil {
			return err
		}
	}
	_, err = s.q.UpdateComment(ctx, db.UpdateCommentParams{ID: commentID, Content: content})
	return err
}

func notificationPartsSent(messages []db.ChannelDeliveryMessage, key string, attachments []db.Attachment) bool {
	sent := map[string]bool{}
	for _, m := range messages {
		if m.Status == "sent" && m.ChannelMessageID.Valid {
			sent[m.IdempotencyKey] = true
		}
	}
	if !sent[key] {
		return false
	}
	for _, a := range attachments {
		if !inlineCommentImage(a) && !sent[key+":attachment:"+uuidString(a.ID)] {
			return false
		}
	}
	return true
}
