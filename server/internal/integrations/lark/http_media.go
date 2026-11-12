package lark

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
)

// UploadMessageMedia uploads with the destination installation's credentials.
// A reader assembled from framing and content avoids a second full file copy.
func (c *httpAPIClient) UploadMessageMedia(ctx context.Context, p UploadMediaParams) (string, error) {
	limit, field, path := maxOutboundFileBytes, "file", "/open-apis/im/v1/files"
	if p.Image {
		limit, field, path = maxOutboundImageBytes, "image", "/open-apis/im/v1/images"
	}
	if len(p.Data) == 0 || len(p.Data) > limit || p.Filename == "" {
		return "", errors.New("lark upload: invalid filename or media size")
	}
	var framing bytes.Buffer
	w := multipart.NewWriter(&framing)
	if p.Image {
		if err := w.WriteField("image_type", "message"); err != nil {
			return "", err
		}
	} else {
		if err := w.WriteField("file_type", "stream"); err != nil {
			return "", err
		}
		if err := w.WriteField("file_name", p.Filename); err != nil {
			return "", err
		}
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": field, "filename": p.Filename}))
	contentType, _, err := mime.ParseMediaType(p.ContentType)
	if err != nil || contentType == "" {
		contentType = "application/octet-stream"
	}
	h.Set("Content-Type", contentType)
	if _, err := w.CreatePart(h); err != nil {
		return "", err
	}
	prefixLen := framing.Len()
	if err := w.Close(); err != nil {
		return "", err
	}
	prefix, suffix := framing.Bytes()[:prefixLen], framing.Bytes()[prefixLen:]
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.tenantAccessToken(ctx, p.InstallationID)
		if err != nil {
			return "", err
		}
		body := io.MultiReader(bytes.NewReader(prefix), bytes.NewReader(p.Data), bytes.NewReader(suffix))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.resolveBaseURL(p.InstallationID)+path, body)
		if err != nil {
			return "", err
		}
		req.ContentLength = int64(len(prefix) + len(p.Data) + len(suffix))
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := c.cfg.ResourceHTTPClient.Do(req)
		if err != nil {
			return "", fmt.Errorf("upload message media: %w", err)
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			return "", readErr
		}
		var result struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
			Data struct {
				ImageKey string `json:"image_key"`
				FileKey  string `json:"file_key"`
			} `json:"data"`
		}
		decodeErr := json.Unmarshal(raw, &result)
		if isTokenError(result.Code) {
			c.invalidateToken(p.InstallationID.AppID)
			if attempt == 0 {
				continue
			}
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", &larkAPIStatusError{StatusCode: resp.StatusCode, Code: result.Code, Msg: result.Msg}
		}
		if decodeErr != nil {
			return "", fmt.Errorf("decode media upload response: %w", decodeErr)
		}
		if result.Code != 0 {
			return "", &APIError{Op: "upload message media", Code: result.Code, Msg: result.Msg}
		}
		key := result.Data.FileKey
		if p.Image {
			key = result.Data.ImageKey
		}
		if key == "" {
			return "", errors.New("media upload returned an empty resource key")
		}
		return key, nil
	}
	return "", errors.New("media upload authentication failed")
}

func (c *httpAPIClient) SendFileMessage(ctx context.Context, p SendFileParams) (string, error) {
	if (p.ChatID == "" && p.OpenID == "") || p.FileKey == "" {
		return "", errors.New("lark file message: missing chat_id or file_key")
	}
	content, err := json.Marshal(map[string]string{"file_key": p.FileKey})
	if err != nil {
		return "", err
	}
	path, body := outboundMessageRequest(p.ChatID, p.OpenID, "file", string(content), p.ReplyTarget)
	if p.UUID != "" {
		body["uuid"] = p.UUID
	}
	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	}
	if err := c.doAuthedJSON(ctx, p.InstallationID, http.MethodPost, path, body, &result); err != nil {
		return "", err
	}
	if result.Code != 0 || result.Data.MessageID == "" {
		if isTokenError(result.Code) {
			c.invalidateToken(p.InstallationID.AppID)
		}
		return "", &APIError{Op: "send file message", Code: result.Code, Msg: result.Msg}
	}
	return result.Data.MessageID, nil
}

// DownloadUploadedImage retrieves an image uploaded by the destination bot.
func (c *httpAPIClient) DownloadUploadedImage(ctx context.Context, creds InstallationCredentials, key string) (DownloadedResource, error) {
	if strings.TrimSpace(key) == "" {
		return DownloadedResource{}, errors.New("missing image_key")
	}
	for attempt := 0; attempt < 2; attempt++ {
		token, err := c.tenantAccessToken(ctx, creds)
		if err != nil {
			return DownloadedResource{}, err
		}
		stream, err := c.downloadMessageResourceStreamOnce(ctx, creds, "/open-apis/im/v1/images/"+url.PathEscape(key), token)
		if err != nil {
			if attempt == 0 && isTokenError(larkErrorCode(err)) {
				c.invalidateToken(creds.AppID)
				continue
			}
			return DownloadedResource{}, err
		}
		data, readErr := io.ReadAll(io.LimitReader(stream.Body, maxOutboundImageBytes+1))
		stream.Body.Close()
		if readErr != nil {
			return DownloadedResource{}, readErr
		}
		if len(data) == 0 || len(data) > maxOutboundImageBytes {
			return DownloadedResource{}, errors.New("invalid notification image size")
		}
		return DownloadedResource{Data: data, ContentType: stream.ContentType, SizeBytes: int64(len(data))}, nil
	}
	return DownloadedResource{}, errors.New("image download authentication failed")
}
