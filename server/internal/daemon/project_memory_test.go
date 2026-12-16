package daemon

import (
	"github.com/multica-ai/multica/server/pkg/projectmemory"
	"strings"
	"testing"
)

func TestProjectMemoryPrompt(t *testing.T) {
	snapshot := &projectmemory.Snapshot{ProjectID: "project", Revision: 4, Summary: "Use the authenticated browser"}
	prompt := BuildPrompt(Task{IssueID: "issue", PriorSessionID: "existing", ProjectMemory: snapshot}, "codex")
	if !strings.Contains(prompt, `"revision":4`) || !strings.Contains(prompt, "authenticated browser") {
		t.Fatal("resumed task lost current memory")
	}
	prompt = BuildPrompt(Task{MemoryJobID: "job", ProjectID: "project"}, "claude")
	if !strings.Contains(prompt, "multica memory finish project job") || strings.Contains(prompt, "issue comment add") {
		t.Fatalf("review delivery instructions: %s", prompt)
	}
	snapshot.Entries = nil
	snapshot.Summary = ""
	snapshot.Revision = 5
	if !strings.Contains(BuildPrompt(Task{IssueID: "issue", ProjectMemory: snapshot}, "codex"), `"revision":5`) {
		t.Fatal("empty snapshots must revoke older memory")
	}
}

func TestWorkspaceMemoryPrompt(t *testing.T) {
	snapshot := &projectmemory.Snapshot{WorkspaceID: "ws", WorkspaceRevision: 3, Summary: "Shared browser convention"}
	prompt := BuildPrompt(Task{ChatSessionID: "chat", ProjectMemory: snapshot}, "codex")
	for _, want := range []string{`"workspace_revision":3`, "Shared browser convention", "multica memory list ws --workspace", "Current user instructions take priority"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("missing %q in prompt: %s", want, prompt)
		}
	}
	prompt = BuildPrompt(Task{MemoryJobID: "job", WorkspaceID: "ws"}, "codex")
	for _, want := range []string{"multica memory sources ws job --workspace", "multica memory finish ws job --workspace"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("missing shared job command %q: %s", want, prompt)
		}
	}
}
