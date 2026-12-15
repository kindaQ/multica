package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
	"github.com/multica-ai/multica/server/pkg/redact"
)

func (h *Handler) memorySourcesVisible(r *http.Request) bool {
	if r.Header.Get("X-Actor-Source") != "task_token" {
		return true
	}
	id, err := memoryUUID(r.Header.Get("X-Agent-ID"))
	if err != nil {
		return false
	}
	agent, err := h.Queries.GetAgent(r.Context(), id)
	return err == nil && agent.SystemKey.String == projectmemory.ManagerKey
}

func (h *Handler) retainedMemoryTask(w http.ResponseWriter, r *http.Request, job db.ProjectMemoryJob) {
	id, ok := parseUUIDOrBadRequest(w, r.URL.Query().Get("task_id"), "source task id")
	if !ok {
		return
	}
	task, err := h.Queries.GetRetainedMemoryTask(r.Context(), db.GetRetainedMemoryTaskParams{WorkspaceID: job.WorkspaceID, ProjectID: job.ProjectID, TaskID: id})
	if err != nil || h.TaskService.ResolveTaskWorkspaceID(r.Context(), task) != uuidToString(job.WorkspaceID) {
		writeError(w, 404, "retained source task not found")
		return
	}
	if run, ok := projectmemory.ParseRun(task.Context); ok {
		sourceID, err := memoryUUID(run.JobID)
		if err == nil {
			source, err := h.Queries.GetMemoryJob(r.Context(), db.GetMemoryJobParams{WorkspaceID: job.WorkspaceID, ID: sourceID})
			if err == nil && source.TaskID == task.ID {
				writeJSON(w, 200, map[string]any{"request": redact.Text(source.Request)})
				return
			}
		}
	}
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	messages, err := h.Queries.ListMemorySourceMessages(r.Context(), db.ListMemorySourceMessagesParams{TaskID: id, AfterSeq: int32(max(0, after))})
	if err != nil {
		writeError(w, 500, "failed to read retained source task")
		return
	}
	data, _ := json.Marshal(map[string]any{"context": json.RawMessage(task.Context), "result": json.RawMessage(task.Result), "messages": messages})
	writeJSON(w, 200, map[string]any{"detail": projectmemory.EvidenceDetail(data)})
}

// uniqueMemorySources drops model-authored notes and duplicate references.
func uniqueMemorySources(in []projectmemory.Source) []projectmemory.Source {
	out := make([]projectmemory.Source, 0, len(in))
	seen := make(map[projectmemory.Source]bool)
	for _, source := range in {
		source.Note = ""
		if source == (projectmemory.Source{}) || seen[source] {
			continue
		}
		seen[source] = true
		out = append(out, source)
	}
	return out
}

// batchMemorySources builds provenance for one interaction batch. Earlier
// revisions are intentionally not inherited: re-appending them made a single
// memory accumulate hundreds of references to the same source.
func batchMemorySources(evidence []projectmemory.Evidence, sourceKind, sourceID string) []projectmemory.Source {
	in := make([]projectmemory.Source, 0, len(evidence))
	for _, item := range evidence {
		if item.ID == "" {
			continue
		}
		source := projectmemory.Source{TaskID: item.TaskID, MessageID: item.ID}
		if sourceKind == "issue" {
			source.IssueID = sourceID
		} else if sourceKind == "chat" {
			source.ChatSessionID = sourceID
		}
		in = append(in, source)
	}
	return uniqueMemorySources(in)
}

// automaticMemorySources attaches references to the reviewed material, not
// model-authored claims about which message proves an individual statement.
func (h *Handler) automaticMemorySources(r *http.Request, q *db.Queries, scope memoryScope, previous []projectmemory.Source) ([]projectmemory.Source, error) {
	sources := uniqueMemorySources(previous)
	seen := make(map[projectmemory.Source]bool)
	for _, source := range sources {
		seen[source] = true
	}
	add := func(source projectmemory.Source) {
		source.Note = ""
		if source == (projectmemory.Source{}) || seen[source] {
			return
		}
		seen[source] = true
		sources = append(sources, source)
	}
	if r.Header.Get("X-Actor-Source") != "task_token" {
		return sources, nil
	}
	// memoryWriter has validated this task and its workspace before this call.
	task, err := q.GetAgentTask(r.Context(), memoryRevisionTask(r))
	if err != nil {
		return nil, err
	}
	if run, ok := projectmemory.ParseRun(task.Context); ok {
		job, err := q.GetMemoryJob(r.Context(), db.GetMemoryJobParams{WorkspaceID: scope.WorkspaceID, ID: parseUUID(run.JobID)})
		if err != nil {
			return nil, err
		}
		if job.InteractionID.Valid {
			interaction, err := q.GetMemoryInteractionProgress(r.Context(), job.InteractionID)
			if err != nil {
				return nil, err
			}
			var evidence []projectmemory.Evidence
			if err := json.Unmarshal(job.SourcePayload, &evidence); err != nil {
				return nil, err
			}
			// Each interaction job reviews one batch. Rebuild sources from this
			// batch instead of appending to previous revisions, so provenance
			// does not grow without bound across refinements.
			return batchMemorySources(evidence, interaction.SourceKind, uuidToString(interaction.SourceID)), nil
		}
		if job.SourceTaskID.Valid {
			task, err = q.GetAgentTask(r.Context(), job.SourceTaskID)
			if err != nil {
				return nil, err
			}
		} else if len(previous) > 0 {
			// Refinement preserves original evidence rather than citing itself.
			return sources, nil
		}
	}
	add(projectmemory.Source{TaskID: uuidToString(task.ID), IssueID: uuidToString(task.IssueID), ChatSessionID: uuidToString(task.ChatSessionID)})
	return sources, nil
}
