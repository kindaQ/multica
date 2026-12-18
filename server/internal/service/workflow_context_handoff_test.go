package service

import (
	"encoding/json"
	"testing"
)

func TestHandoffBranchReadsBranch(t *testing.T) {
	branch := "feature/202612021200-user-filter"
	raw, err := json.Marshal(map[string]any{"branch": branch, "note": "keep me"})
	if err != nil {
		t.Fatal(err)
	}
	if got := handoffBranch(raw); got != branch {
		t.Fatalf("handoffBranch = %q, want %q", got, branch)
	}
	for _, raw := range []json.RawMessage{nil, json.RawMessage(`{}`), json.RawMessage(`{"note":"no branch"}`), json.RawMessage(`not json`)} {
		if got := handoffBranch(raw); got != "" {
			t.Fatalf("handoffBranch(%s) = %q, want empty", raw, got)
		}
	}
}

func TestWithHandoffBranchPreservesOtherFields(t *testing.T) {
	raw := json.RawMessage(`{"branch":"fix/202612021200-old","note":"keep me"}`)
	out := withHandoffBranch(raw, "feature/202612021200-new")
	if got := handoffBranch(out); got != "feature/202612021200-new" {
		t.Fatalf("pinned branch = %q", got)
	}
	var obj map[string]any
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatal(err)
	}
	if obj["note"] != "keep me" {
		t.Fatalf("other handoff fields lost: %v", obj)
	}
	// A downstream handoff that omits branch must still gain the pinned one.
	out = withHandoffBranch(json.RawMessage(`{"note":"no branch here"}`), "fix/202612021300-export")
	if got := handoffBranch(out); got != "fix/202612021300-export" {
		t.Fatalf("branch not restored into branchless handoff: %s", out)
	}
}
