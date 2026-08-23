package handler

import (
	"strings"
	"testing"
)

func TestAdminTaskScopeConditionsUseStablePlaceholders(t *testing.T) {
	where, args := adminTaskScopeConditions(adminTaskScope{WorkspaceID: "11111111-1111-1111-1111-111111111111", OwnerUserID: "22222222-2222-2222-2222-222222222222"}, 1)
	if len(args) != 2 {
		t.Fatalf("args = %d, want 2", len(args))
	}
	if !strings.Contains(where, "$1::uuid") || !strings.Contains(where, "$2::uuid") {
		t.Fatalf("unexpected where clause: %s", where)
	}
}

func TestAdminTaskScopeConditionsCanIncludeIssueDescendants(t *testing.T) {
	where, args := adminTaskScopeConditions(adminTaskScope{IssueID: "33333333-3333-3333-3333-333333333333", IncludeChildIssues: true}, 1)
	if len(args) != 1 {
		t.Fatalf("args = %d, want 1", len(args))
	}
	if !strings.Contains(where, "WITH RECURSIVE issue_scope") || !strings.Contains(where, "$1::uuid") {
		t.Fatalf("issue scope is incomplete: %s", where)
	}
}
