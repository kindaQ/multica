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

// automaticMemorySources attaches references to the reviewed material, not
// model-authored claims about which message proves an individual statement.
func (h *Handler) automaticMemorySources(r *http.Request, q *db.Queries, scope memoryScope, previous []projectmemory.Source) ([]projectmemory.Source, error) {
	sources := make([]projectmemory.Source, 0, len(previous))
	seen := make(map[projectmemory.Source]bool)
	add := func(source projectmemory.Source) {
		source.Note = ""
		if source == (projectmemory.Source{}) || seen[source] {
			return
		}
		seen[source] = true
		sources = append(sources, source)
	}
	for _, source := range previous {
		add(source)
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
			for _, item := range evidence {
				if item.ID == "" {
					continue
				}
				source := projectmemory.Source{TaskID: item.TaskID, MessageID: item.ID}
				if interaction.SourceKind == "issue" {
					source.IssueID = uuidToString(interaction.SourceID)
				} else if interaction.SourceKind == "chat" {
					source.ChatSessionID = uuidToString(interaction.SourceID)
				}
				add(source)
			}
			return sources, nil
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
