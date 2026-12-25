package lark

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHTTPClient_OpenIDFallbackRoutesToOwnerOpenID(t *testing.T) {
	tests := []struct {
		name    string
		send    func(*httpAPIClient) (string, error)
		wantTyp string
	}{
		{
			name: "text",
			send: func(c *httpAPIClient) (string, error) {
				return c.SendTextMessage(context.Background(), SendTextParams{
					InstallationID: testCreds(), OpenID: "ou_owner_1", Text: "hello",
				})
			},
			wantTyp: "text",
		},
		{
			name: "markdown",
			send: func(c *httpAPIClient) (string, error) {
				return c.SendMarkdownCard(context.Background(), SendMarkdownCardParams{
					InstallationID: testCreds(), OpenID: "ou_owner_1", Markdown: "**hello**",
				})
			},
			wantTyp: "interactive",
		},
		{
			name: "post",
			send: func(c *httpAPIClient) (string, error) {
				return c.SendPostMessage(context.Background(), SendPostParams{
					InstallationID: testCreds(), OpenID: "ou_owner_1",
					PostJSON: `{"zh_cn":{"title":"T","content":[[{"tag":"text","text":"hello"}]]}}`,
				})
			},
			wantTyp: "post",
		},
		{
			name: "file",
			send: func(c *httpAPIClient) (string, error) {
				return c.SendFileMessage(context.Background(), SendFileParams{
					InstallationID: testCreds(), OpenID: "ou_owner_1", FileKey: "file_key_1",
				})
			},
			wantTyp: "file",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := newLarkFake(t)
			fake.stubToken("tok_openid", 7200)
			var gotQuery, gotReceiveID, gotMsgType string
			fake.mux.HandleFunc("/open-apis/im/v1/messages", func(w http.ResponseWriter, r *http.Request) {
				gotQuery = r.URL.Query().Get("receive_id_type")
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				gotReceiveID, _ = body["receive_id"].(string)
				gotMsgType, _ = body["msg_type"].(string)
				writeJSON(w, map[string]any{"code": 0, "data": map[string]string{"message_id": "om_openid"}})
			})
			c := newTestClient(fake, time.Now)
			id, err := tc.send(c)
			if err != nil {
				t.Fatalf("send: %v", err)
			}
			if id != "om_openid" {
				t.Fatalf("message id = %q", id)
			}
			if gotQuery != "open_id" {
				t.Fatalf("receive_id_type = %q, want open_id", gotQuery)
			}
			if gotReceiveID != "ou_owner_1" {
				t.Fatalf("receive_id = %q, want ou_owner_1", gotReceiveID)
			}
			if gotMsgType != tc.wantTyp {
				t.Fatalf("msg_type = %q, want %q", gotMsgType, tc.wantTyp)
			}
		})
	}
}

func TestHTTPClient_OpenIDFallbackPreservesChatPrecedence(t *testing.T) {
	fake := newLarkFake(t)
	fake.stubToken("tok_chat", 7200)
	var gotQuery, gotReceiveID string
	fake.mux.HandleFunc("/open-apis/im/v1/messages", func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("receive_id_type")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotReceiveID, _ = body["receive_id"].(string)
		writeJSON(w, map[string]any{"code": 0, "data": map[string]string{"message_id": "om_chat"}})
	})
	c := newTestClient(fake, time.Now)
	if _, err := c.SendPostMessage(context.Background(), SendPostParams{
		InstallationID: testCreds(), ChatID: "oc_chat_1", OpenID: "ou_owner_1",
		PostJSON: `{"zh_cn":{"content":[[{"tag":"text","text":"hello"}]]}}`,
	}); err != nil {
		t.Fatalf("send: %v", err)
	}
	if gotQuery != "chat_id" || gotReceiveID != "oc_chat_1" {
		t.Fatalf("chat destination changed: receive_id_type=%q receive_id=%q", gotQuery, gotReceiveID)
	}
}

func TestHTTPClient_OpenIDFallbackRequiresSomeDestination(t *testing.T) {
	c := newTestClient(newLarkFake(t), time.Now)
	if _, err := c.SendPostMessage(context.Background(), SendPostParams{
		InstallationID: testCreds(), PostJSON: `{"zh_cn":{"content":[]}}`,
	}); err == nil || !strings.Contains(err.Error(), "missing chat_id or open_id") {
		t.Fatalf("post without destination: %v", err)
	}
	if _, err := c.SendTextMessage(context.Background(), SendTextParams{
		InstallationID: testCreds(), Text: "hello",
	}); err == nil || !strings.Contains(err.Error(), "missing chat_id or open_id") {
		t.Fatalf("text without destination: %v", err)
	}
	if _, err := c.SendMarkdownCard(context.Background(), SendMarkdownCardParams{
		InstallationID: testCreds(), Markdown: "hello",
	}); err == nil || !strings.Contains(err.Error(), "missing chat_id or open_id") {
		t.Fatalf("markdown without destination: %v", err)
	}
	if _, err := c.SendFileMessage(context.Background(), SendFileParams{
		InstallationID: testCreds(), FileKey: "file_key_1",
	}); err == nil || !strings.Contains(err.Error(), "missing chat_id or open_id") {
		t.Fatalf("file without destination: %v", err)
	}
}
