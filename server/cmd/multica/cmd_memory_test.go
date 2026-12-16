package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMemoryScopeCommands(t *testing.T) {
	for _, tc := range []struct {
		name   string
		shared bool
		args   []string
		path   string
		method string
	}{
		{"list", false, []string{"project"}, "/api/projects/project/memories", "GET"},
		{"list", true, []string{"workspace"}, "/api/workspaces/workspace/shared-memories", "GET"},
		{"sources", true, []string{"workspace", "job"}, "/api/workspaces/workspace/shared-memories/jobs/job/sources", "GET"},
		{"finish", true, []string{"workspace", "job"}, "/api/workspaces/workspace/shared-memories/jobs/job/finish", "POST"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			called := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.URL.Path != tc.path || r.Method != tc.method {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{}`))
			}))
			defer srv.Close()
			setCLITestServerEnv(t, srv.URL)
			t.Setenv("MULTICA_TOKEN", "mat_test-token")
			cmd, _, err := rootCmd.Find([]string{"memory", tc.name})
			if err != nil {
				t.Fatal(err)
			}
			oldOut := cmd.OutOrStdout()
			cmd.SetOut(io.Discard)
			t.Cleanup(func() { _ = cmd.Flags().Set("workspace", "false"); cmd.SetOut(oldOut) })
			if tc.shared {
				if err = cmd.Flags().Set("workspace", "true"); err != nil {
					t.Fatal(err)
				}
			}
			if err = runMemory(cmd, tc.args); err != nil {
				t.Fatal(err)
			}
			if !called {
				t.Fatal("memory API was not called")
			}
		})
	}
}
