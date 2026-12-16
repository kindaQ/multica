package handler

import (
	"encoding/json"
	"testing"

	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

func TestBatchMemorySourcesOnlyCurrentBatch(t *testing.T) {
	evidence := []projectmemory.Evidence{
		{ID: "msg-3", TaskID: "task-3", Content: json.RawMessage(`{"kind":"comment"}`)},
		{ID: "msg-4", TaskID: "task-3", Content: json.RawMessage(`{"kind":"comment"}`)},
	}
	got := batchMemorySources(evidence, "issue", "issue-1")
	if len(got) != 2 {
		t.Fatalf("batch sources: %+v", got)
	}
	for _, source := range got {
		if source.IssueID != "issue-1" || source.MessageID == "" || source.Note != "" {
			t.Fatalf("invalid batch source: %+v", source)
		}
		if source.MessageID != "msg-3" && source.MessageID != "msg-4" {
			t.Fatalf("source outside current batch: %+v", source)
		}
	}
}

func TestBatchMemorySourcesDeduplicatesWithinBatch(t *testing.T) {
	evidence := []projectmemory.Evidence{
		{ID: "msg-1", TaskID: "task-1"},
		{ID: "msg-1", TaskID: "task-1"},
		{ID: "", TaskID: "task-1"},
	}
	got := batchMemorySources(evidence, "chat", "chat-1")
	if len(got) != 1 {
		t.Fatalf("deduplicated batch sources: %+v", got)
	}
	if got[0].ChatSessionID != "chat-1" || got[0].MessageID != "msg-1" {
		t.Fatalf("invalid batch source: %+v", got[0])
	}
}
