package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFeishuPairingCommands(t *testing.T) {
	for _, tc := range []struct {
		args         []string
		method, path string
	}{
		{[]string{"list"}, "GET", "/api/lark/pairings"},
		{[]string{"approve", "abcd2345"}, "POST", "/api/lark/pairings/approve"},
		{[]string{"revoke", "pairing-id"}, "DELETE", "/api/lark/pairings/pairing-id"},
	} {
		t.Run(tc.args[0], func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				if r.Method == "POST" {
					var body map[string]string
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					if body["code"] != "ABCD2345" {
						t.Errorf("body=%v", body)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `{"ok":true}`)
			}))
			defer srv.Close()
			t.Setenv("MULTICA_SERVER_URL", srv.URL)
			t.Setenv("MULTICA_TOKEN", "test-owner-token")
			t.Setenv("MULTICA_WORKSPACE_ID", "")
			cmd := newFeishuPairingCommand()
			cmd.SetOut(io.Discard)
			cmd.SetArgs(tc.args)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatalf("requests=%d", calls)
			}
		})
	}
}
