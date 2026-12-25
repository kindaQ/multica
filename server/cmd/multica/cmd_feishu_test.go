package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestFeishuPushOmitsInstallationForServerDiscovery(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/workspaces/workspace-1/lark/deliveries" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"installation_id":"install-1","delivery_id":"delivery-1","message_id":"message-1"}`))
	}))
	defer srv.Close()

	t.Setenv("MULTICA_SERVER_URL", srv.URL)
	t.Setenv("MULTICA_WORKSPACE_ID", "workspace-1")
	t.Setenv("MULTICA_TOKEN", "mat_task-token")
	t.Setenv("MULTICA_AGENT_ID", "agent-1")
	t.Setenv("MULTICA_TASK_ID", "task-1")

	cmd := newFeishuPushTestCommand()
	if err := cmd.Flags().Set("content", "Please review"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Flags().Set("idempotency-key", "task-1:review"); err != nil {
		t.Fatal(err)
	}
	if err := runFeishuPush(cmd, nil); err != nil {
		t.Fatalf("runFeishuPush() error = %v", err)
	}
	if _, exists := body["installation_id"]; exists {
		t.Fatalf("installation_id should be omitted for automatic discovery: %#v", body)
	}
	if _, exists := body["parent_id"]; exists {
		t.Fatal("an unspecified parent must remain omitted")
	}
	_ = cmd.Flags().Set("parent", "parent-1")
	if err := runFeishuPush(cmd, nil); err == nil || !strings.Contains(err.Error(), "--parent requires --issue-id") {
		t.Fatalf("missing issue: %v", err)
	}
	_ = cmd.Flags().Set("issue-id", "issue-1")
	if err := runFeishuPush(cmd, nil); err != nil {
		t.Fatal(err)
	}
	if body["parent_id"] != "parent-1" {
		t.Fatalf("parent_id = %v", body["parent_id"])
	}
}

func newFeishuPushTestCommand() *cobra.Command {
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	cmd.Flags().String("installation-id", "", "")
	cmd.Flags().String("issue-id", "", "")
	cmd.Flags().String("parent", "", "")
	cmd.Flags().String("content", "", "")
	cmd.Flags().String("post-file", "", "")
	cmd.Flags().String("card-file", "", "")
	cmd.Flags().String("card-anchor-key", "", "")
	cmd.Flags().String("idempotency-key", "", "")
	cmd.Flags().String("reply-policy", "", "")
	return cmd
}

func TestFeishuPushAcceptsWebhookPostFile(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"installation_id":"install-1","delivery_id":"delivery-1","message_id":"message-1"}`))
	}))
	defer srv.Close()

	t.Setenv("MULTICA_SERVER_URL", srv.URL)
	t.Setenv("MULTICA_WORKSPACE_ID", "workspace-1")
	t.Setenv("MULTICA_TOKEN", "mat_task-token")
	t.Setenv("MULTICA_AGENT_ID", "agent-1")
	t.Setenv("MULTICA_TASK_ID", "task-1")

	path := filepath.Join(t.TempDir(), "notification.json")
	payload := `{"msg_type":"post","content":{"post":{"zh_cn":{"title":"阶段完成","content":[[{"tag":"text","text":"完成"}]]}}}}`
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := newFeishuPushTestCommand()
	_ = cmd.Flags().Set("post-file", path)
	_ = cmd.Flags().Set("idempotency-key", "task-1:completed")
	_ = cmd.Flags().Set("issue-id", "issue-1")
	_ = cmd.Flags().Set("parent", "parent-1")
	if err := runFeishuPush(cmd, nil); err != nil {
		t.Fatalf("runFeishuPush() error = %v", err)
	}
	if _, exists := body["content"]; exists {
		t.Fatalf("content should be omitted for a post delivery: %#v", body)
	}
	post, ok := body["post"].(map[string]any)
	if body["parent_id"] != "parent-1" {
		t.Fatalf("reply parent not forwarded: %#v", body)
	}
	if !ok || post["zh_cn"] == nil {
		t.Fatalf("post payload = %#v, want zh_cn locale", body["post"])
	}
}

func TestFeishuPushCardAnchorUsesStableKey(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"installation_id":"install-1","delivery_id":"delivery-1","message_id":"message-1"}`))
	}))
	defer srv.Close()

	t.Setenv("MULTICA_SERVER_URL", srv.URL)
	t.Setenv("MULTICA_WORKSPACE_ID", "workspace-1")
	t.Setenv("MULTICA_TOKEN", "mat_task-token")
	t.Setenv("MULTICA_AGENT_ID", "agent-1")
	t.Setenv("MULTICA_TASK_ID", "task-1")

	path := filepath.Join(t.TempDir(), "overview.json")
	if err := os.WriteFile(path, []byte(`{"schema":"2.0","header":{"title":{"tag":"plain_text","content":"工作区总览"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := newFeishuPushTestCommand()
	_ = cmd.Flags().Set("card-file", path)
	_ = cmd.Flags().Set("card-anchor-key", "overview")
	if err := runFeishuPush(cmd, nil); err != nil {
		t.Fatalf("runFeishuPush() error = %v", err)
	}
	if body["idempotency_key"] != "card_anchor:overview" || body["card_anchor_key"] != "overview" {
		t.Fatalf("card anchor fields = %#v", body)
	}
	card, ok := body["card"].(map[string]any)
	if !ok || card["schema"] != "2.0" {
		t.Fatalf("card payload = %#v", body["card"])
	}
	if _, exists := body["content"]; exists {
		t.Fatalf("content should be omitted for a card delivery: %#v", body)
	}
}

func TestReadFeishuCardFile(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name    string
		content string
		want    string
		wantErr bool
	}{
		{
			name:    "card object",
			content: `{"schema":"2.0","header":{"title":{"tag":"plain_text","content":"工作区总览"}}}`,
			want:    `{"schema":"2.0","header":{"title":{"tag":"plain_text","content":"工作区总览"}}}`,
		},
		{
			name:    "webhook wrapper",
			content: `{"msg_type":"interactive","card":{"schema":"2.0"}}`,
			want:    `{"schema":"2.0"}`,
		},
		{
			name:    "wrong webhook msg_type",
			content: `{"msg_type":"post","card":{"schema":"2.0"}}`,
			wantErr: true,
		},
		{
			name:    "invalid json",
			content: `{`,
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name+".json")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := readFeishuCardFile(path)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}
