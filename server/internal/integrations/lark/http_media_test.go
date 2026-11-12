package lark

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestUploadMessageMediaMultipartAndTokenRefresh(t *testing.T) {
	for _, image := range []bool{true, false} {
		name := "file"
		if image {
			name = "image"
		}
		t.Run(name, func(t *testing.T) {
			f := newLarkFake(t)
			f.stubToken("tenant-token", 7200)
			path, keyField := "/open-apis/im/v1/files", "file_key"
			if image {
				path, keyField = "/open-apis/im/v1/images", "image_key"
			}
			attempts := 0
			f.mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
				attempts++
				if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer tenant-token" {
					t.Errorf("invalid upload request")
				}
				if err := r.ParseMultipartForm(1 << 20); err != nil {
					t.Error(err)
					return
				}
				defer r.MultipartForm.RemoveAll()
				if image {
					if r.FormValue("image_type") != "message" {
						t.Error("missing image_type")
					}
				} else if r.FormValue("file_type") != "stream" || r.FormValue("file_name") != "测试附件.pdf" {
					t.Error("incorrect file metadata")
				}
				file, header, err := r.FormFile(name)
				if err != nil {
					t.Error(err)
					return
				}
				defer file.Close()
				data, _ := io.ReadAll(file)
				if string(data) != "binary\x00content" || header.Filename != "测试附件.pdf" {
					t.Errorf("corrupt multipart file: %q %q", data, header.Filename)
				}
				if attempts == 1 {
					w.WriteHeader(http.StatusBadRequest)
					writeJSON(w, map[string]any{"code": codeTenantTokenInvalid, "msg": "expired"})
					return
				}
				writeJSON(w, map[string]any{"code": 0, "data": map[string]string{keyField: "resource-key"}})
			})
			api := NewHTTPAPIClient(HTTPClientConfig{BaseURL: f.URL()}).(AttachmentMessageSender)
			key, err := api.UploadMessageMedia(context.Background(), UploadMediaParams{InstallationID: InstallationCredentials{AppID: "app", AppSecret: "secret"}, Filename: "测试附件.pdf", ContentType: "application/pdf", Data: []byte("binary\x00content"), Image: image})
			if err != nil || key != "resource-key" || attempts != 2 || f.tokenN.Load() != 2 {
				t.Fatalf("key=%q err=%v attempts=%d tokens=%d", key, err, attempts, f.tokenN.Load())
			}
		})
	}
}

func TestSendFileMessageRepliesToBody(t *testing.T) {
	f := newLarkFake(t)
	f.stubToken("token", 7200)
	f.mux.HandleFunc("/open-apis/im/v1/messages/om_body/reply", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["msg_type"] != "file" || body["reply_in_thread"] != true || body["uuid"] != "stable-request" || body["content"] != `{"file_key":"uploaded-file"}` {
			t.Errorf("file message = %v", body)
		}
		writeJSON(w, map[string]any{"code": 0, "data": map[string]string{"message_id": "om_file"}})
	})
	api := NewHTTPAPIClient(HTTPClientConfig{BaseURL: f.URL()}).(AttachmentMessageSender)
	id, err := api.SendFileMessage(context.Background(), SendFileParams{InstallationID: InstallationCredentials{AppID: "app", AppSecret: "secret"}, ChatID: "oc_chat", FileKey: "uploaded-file", ReplyTarget: ReplyTarget{MessageID: "om_body", InThread: true}, UUID: "stable-request"})
	if err != nil || id != "om_file" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

func TestUploadMessageMediaRejectsInvalidResource(t *testing.T) {
	for _, response := range []string{`{"code":0,"data":{}}`, `{"code":234001,"msg":"invalid image"}`, `not-json`} {
		t.Run(response, func(t *testing.T) {
			f := newLarkFake(t)
			f.stubToken("token", 7200)
			f.mux.HandleFunc("/open-apis/im/v1/images", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, response) })
			api := NewHTTPAPIClient(HTTPClientConfig{BaseURL: f.URL()}).(AttachmentMessageSender)
			_, err := api.UploadMessageMedia(context.Background(), UploadMediaParams{InstallationID: InstallationCredentials{AppID: "app", AppSecret: "secret"}, Filename: "image.png", Data: []byte("data"), Image: true})
			if err == nil {
				t.Fatal("invalid upload result accepted")
			}
		})
	}
}

func TestDownloadUploadedImageRefreshesToken(t *testing.T) {
	f := newLarkFake(t)
	f.stubToken("token", 7200)
	calls := 0
	f.mux.HandleFunc("/open-apis/im/v1/images/img_test", func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer token" {
			t.Error("wrong image request")
		}
		if calls == 1 {
			writeJSON(w, map[string]any{"code": codeTenantTokenInvalid, "msg": "expired"})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("image-data"))
	})
	client := NewHTTPAPIClient(HTTPClientConfig{BaseURL: f.URL()}).(uploadedImageDownloader)
	image, err := client.DownloadUploadedImage(context.Background(), InstallationCredentials{AppID: "app", AppSecret: "secret"}, "img_test")
	if err != nil || string(image.Data) != "image-data" || calls != 2 {
		t.Fatalf("image=%v err=%v calls=%d", image, err, calls)
	}
}
