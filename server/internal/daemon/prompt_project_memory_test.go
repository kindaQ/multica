package daemon

import (
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

// The project-memory snapshot handed to a claimed task must be rendered into
// the agent brief. Historical memory carries no instruction authority: the
// rendered block tells the agent to verify applicability and prioritize the
// current user instructions over recalled entries.
func TestBuildPromptRendersProjectMemory(t *testing.T) {
	snapshot := projectmemory.Snapshot{
		WorkspaceID: "ws-1", ProjectID: "project-1", Revision: 2,
		Summary: "Use the test browser",
		Entries: []projectmemory.RecallEntry{{
			Scope: "project", ID: "entry-1", Title: "Browser rule",
			Content: "Always use the dedicated test browser.", Applicability: "browser testing",
		}},
	}
	out := BuildPrompt(Task{IssueID: "issue-1", ProjectID: "project-1", ProjectMemory: &snapshot}, "claude")
	for _, want := range []string{"<project_memory>", "Browser rule", "Current user instructions take priority", "</project_memory>"} {
		if !strings.Contains(out, want) {
			t.Fatalf("prompt missing %q: %s", want, out)
		}
	}
}

func TestBuildPromptWithoutProjectMemory(t *testing.T) {
	out := BuildPrompt(Task{IssueID: "issue-1"}, "claude")
	if strings.Contains(out, "<project_memory>") {
		t.Fatalf("prompt injected an empty memory block: %s", out)
	}
}
