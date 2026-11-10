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
