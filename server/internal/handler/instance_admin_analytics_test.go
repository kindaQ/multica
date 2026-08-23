package handler

import (
	"strings"
	"testing"
)

func TestAdminTaskConditionsUseStablePlaceholders(t *testing.T) {
	where, args := adminTaskConditions(adminTaskFilter{Date: "2026-08-23", WorkspaceID: "11111111-1111-1111-1111-111111111111"}, 1)
	if len(args) != 2 {
		t.Fatalf("args = %d, want 2", len(args))
	}
	if strings.Contains(where, "MISSING") || !strings.Contains(where, "$1::date") || !strings.Contains(where, "$2::uuid") {
		t.Fatalf("unexpected where clause: %s", where)
	}
}

func TestAdminTaskConditionsActiveStatusIsAStatusGroup(t *testing.T) {
	where, args := adminTaskConditions(adminTaskFilter{Status: "active"}, 1)
	if len(args) != 0 {
		t.Fatalf("active status should not add an argument: %v", args)
	}
	if !strings.Contains(where, "waiting_local_directory") || !strings.Contains(where, "running") {
		t.Fatalf("active status group is incomplete: %s", where)
	}
}
