package execenv

import (
	"github.com/multica-ai/multica/server/pkg/projectmemory"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectMemorySnapshotFiles(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"task-a", "task-b"} {
		s := &projectmemory.Snapshot{TaskID: id, ProjectID: "project", Revision: 3, Summary: id}
		if err := writeProjectMemory(dir, TaskContextForEnv{ProjectMemory: s}, nil); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, ".multica/project/memory", id, "project-v3.json"))
		if err != nil || !strings.Contains(string(data), id) {
			t.Fatalf("snapshot isolation: %v %s", err, data)
		}
	}
	if err := writeProjectMemory(dir, TaskContextForEnv{ProjectMemory: &projectmemory.Snapshot{TaskID: "../bad"}}, nil); err == nil {
		t.Fatal("accepted path traversal")
	}
	brief := buildMetaSkillContent("codex", TaskContextForEnv{MemoryJobID: "job", AgentInstructions: "Maintain project memories"})
	if brief != "Maintain project memories" {
		t.Fatalf("unexpected delivery instructions: %s", brief)
	}
}

func TestWorkspaceMemorySnapshotVersions(t *testing.T) {
	dir := t.TempDir()
	snapshot := &projectmemory.Snapshot{TaskID: "task", WorkspaceID: "workspace", WorkspaceRevision: 1, ProjectID: "project", Revision: 2, Summary: "old"}
	if err := writeProjectMemory(dir, TaskContextForEnv{ProjectMemory: snapshot}, nil); err != nil {
		t.Fatal(err)
	}
	snapshot.WorkspaceRevision = 2
	snapshot.Summary = "updated"
	if err := writeProjectMemory(dir, TaskContextForEnv{ProjectMemory: snapshot}, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".multica/project/memory/task/workspace-w2-project-v2.json"))
	if err != nil || !strings.Contains(string(data), "updated") {
		t.Fatalf("shared revision lost: %v %s", err, data)
	}
}
