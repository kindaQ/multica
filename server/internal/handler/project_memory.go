package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/service"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
	"github.com/multica-ai/multica/server/pkg/redact"
)

type memoryScope struct {
	ID             pgtype.UUID
	WorkspaceID    pgtype.UUID
	MemoryRevision int64
}
type sharedMemoryScopeKey struct{}

func (h *Handler) SharedMemory(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		next(w, r.WithContext(context.WithValue(r.Context(), sharedMemoryScopeKey{}, true)))
	}
}

func (h *Handler) loadMemoryScope(w http.ResponseWriter, r *http.Request) (memoryScope, bool) {
	if shared, _ := r.Context().Value(sharedMemoryScopeKey{}).(bool); shared {
		member, ok := h.requireWorkspaceMember(w, r, chi.URLParam(r, "id"), "workspace not found")
		if !ok {
			return memoryScope{}, false
		}
		ws, err := h.Queries.GetWorkspace(r.Context(), member.WorkspaceID)
		if err != nil {
			writeError(w, 500, "failed to load workspace")
			return memoryScope{}, false
		}
		return memoryScope{WorkspaceID: ws.ID, MemoryRevision: ws.MemoryRevision}, true
	}
	p, ok := h.loadProjectForResource(w, r, chi.URLParam(r, "id"))
	return memoryScope{ID: p.ID, WorkspaceID: p.WorkspaceID, MemoryRevision: p.MemoryRevision}, ok
}

func lockMemoryScope(ctx context.Context, q *db.Queries, scope memoryScope) error {
	if !scope.ID.Valid {
		return nil
	}
	_, err := q.LockMemoryProject(ctx, db.LockMemoryProjectParams{WorkspaceID: scope.WorkspaceID, ProjectID: scope.ID})
	return err
}

func (h *Handler) CountProjectMemories(w http.ResponseWriter, r *http.Request) {
	p, ok := h.loadMemoryScope(w, r)
	if !ok {
		return
	}
	count, err := h.Queries.CountProjectMemories(r.Context(), db.CountProjectMemoriesParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count memories")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"count": count})
}

func (h *Handler) ListProjectMemories(w http.ResponseWriter, r *http.Request) {
	p, ok := h.loadMemoryScope(w, r)
	if !ok {
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	rows, err := h.Queries.ListProjectMemories(r.Context(), db.ListProjectMemoriesParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID, IncludeDeleted: r.URL.Query().Get("include_deleted") == "true", Search: r.URL.Query().Get("search"), PageLimit: 100, PageOffset: int32(offset)})
	if err != nil {
		writeError(w, 500, "failed to load memories")
		return
	}
	entries := make([]projectmemory.Entry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, service.MemoryEntry(row))
	}
	jobs, err := h.Queries.ListProjectMemoryJobs(r.Context(), db.ListProjectMemoryJobsParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		writeError(w, 500, "failed to load memory jobs")
		return
	}
	manager, err := h.Queries.GetMemoryManager(r.Context(), p.WorkspaceID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 500, "failed to load manager")
		return
	}
	writeJSON(w, 200, map[string]any{"entries": entries, "revision": p.MemoryRevision, "jobs": jobs, "manager_id": uuidToPtr(manager.ID), "has_more": len(rows) == 100})
}
func (h *Handler) GetProjectMemory(w http.ResponseWriter, r *http.Request) {
	p, ok := h.loadMemoryScope(w, r)
	if !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "memoryId"), "memory id")
	if !ok {
		return
	}
	m, err := h.Queries.GetProjectMemory(r.Context(), db.GetProjectMemoryParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID, ID: id})
	if err != nil || m.State == "deleted" {
		writeError(w, 404, "memory not found")
		return
	}
	writeJSON(w, 200, service.MemoryEntry(m))
}

// memoryWriter binds agent mutations to the memory scope and the server-authenticated task.
func (h *Handler) memoryWriter(w http.ResponseWriter, r *http.Request, p memoryScope, q *db.Queries) (pgtype.UUID, bool, bool, bool) {
	user, ok := parseUUIDOrBadRequest(w, r.Header.Get("X-User-ID"), "user id")
	if !ok {
		return user, false, false, false
	}
	if r.Header.Get("X-Actor-Source") != "task_token" {
		if isMachineCredentialActor(r) {
			writeError(w, 403, "member or memory task required")
			return user, false, false, false
		}
		return user, true, true, true
	}
	aid, ok := parseUUIDOrBadRequest(w, r.Header.Get("X-Agent-ID"), "agent id")
	if !ok {
		return user, false, false, false
	}
	tid, ok := parseUUIDOrBadRequest(w, r.Header.Get("X-Task-ID"), "task id")
	if !ok {
		return user, false, false, false
	}
	a, err := q.GetAgent(r.Context(), aid)
	if err != nil || a.WorkspaceID != p.WorkspaceID || a.SystemKey.String != projectmemory.ManagerKey {
		writeError(w, 403, "memory manager required")
		return user, false, false, false
	}
	task, err := q.GetAgentTask(r.Context(), tid)
	if err != nil || task.AgentID != aid || (task.Status != "queued" && task.Status != "dispatched" && task.Status != "running") {
		writeError(w, 403, "invalid memory task")
		return user, false, false, false
	}
	if c, valid := projectmemory.ParseRun(task.Context); valid && (!p.ID.Valid || c.ProjectID == uuidToString(p.ID)) && c.WorkspaceID == uuidToString(p.WorkspaceID) {
		jobID, err := memoryUUID(c.JobID)
		if err != nil {
			writeError(w, 403, "invalid memory job")
			return user, false, false, false
		}
		job, err := q.GetMemoryJob(r.Context(), db.GetMemoryJobParams{WorkspaceID: p.WorkspaceID, ID: jobID})
		if err == nil && job.TaskID == tid && job.State == "running" {
			ws, e := q.GetWorkspace(r.Context(), p.WorkspaceID)
			if e != nil || (job.Request == "" && !projectmemory.AutomaticEnabled(ws.Settings)) {
				writeError(w, 403, "automatic memory extraction is disabled")
				return user, false, false, false
			}
			if job.InteractionID.Valid {
				valid, e := q.MemoryJobSourceExists(r.Context(), db.MemoryJobSourceExistsParams{InteractionID: job.InteractionID, ProjectID: job.ProjectID})
				if e != nil || !valid {
					writeError(w, 409, "memory source changed or was removed")
					return user, false, false, false
				}
			}
			return aid, false, job.Request != "", true
		}
	}
	if task.ChatSessionID.Valid {
		c, err := q.GetChatSession(r.Context(), task.ChatSessionID)
		if err == nil && c.WorkspaceID == p.WorkspaceID && (!p.ID.Valid || c.ProjectID == p.ID) {
			return aid, false, true, true
		}
	}
	writeError(w, 403, "task does not manage this project")
	return user, false, false, false
}
func memoryUUID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID
	err := id.Scan(value)
	return id, err
}

func (h *Handler) SaveProjectMemory(w http.ResponseWriter, r *http.Request) {
	p, ok := h.loadMemoryScope(w, r)
	if !ok {
		return
	}
	var in projectmemory.Write
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 40000)).Decode(&in); err != nil || in.Validate() != nil {
		writeError(w, 400, "invalid memory fields")
		return
	}
	in.Title = redact.Text(in.Title)
	in.Applicability = redact.Text(in.Applicability)
	in.Keywords = redact.Text(in.Keywords)
	in.Content = redact.Text(in.Content)
	in.Summary = redact.Text(in.Summary)
	// Existing provenance remains valid when its original issue has been removed.
	var previousSources []projectmemory.Source
	if raw := chi.URLParam(r, "memoryId"); raw != "" {
		id, valid := parseUUIDOrBadRequest(w, raw, "memory id")
		if !valid {
			return
		}
		previous, err := h.Queries.GetProjectMemory(r.Context(), db.GetProjectMemoryParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID, ID: id})
		if err != nil || previous.State == "deleted" {
			writeError(w, 404, "memory not found")
			return
		}
		_ = json.Unmarshal(previous.Sources, &previousSources)
	}
	// Source task references are checked before publishing a reusable lesson.
	for index, source := range in.Sources {
		if slices.Contains(previousSources, source) {
			continue
		}
		in.Sources[index].Note = redact.Text(source.Note)
		in.Sources[index].IssueID = ""
		in.Sources[index].ChatSessionID = ""
		if source.MessageID != "" && r.Header.Get("X-Actor-Source") == "task_token" {
			taskID, valid := parseUUIDOrBadRequest(w, r.Header.Get("X-Task-ID"), "task id")
			if !valid {
				return
			}
			evidence, err := h.Queries.GetMemoryJobEvidenceSource(r.Context(), db.GetMemoryJobEvidenceSourceParams{
				WorkspaceID: p.WorkspaceID, TaskID: taskID, MessageID: source.MessageID, SourceTaskID: source.TaskID,
			})
			if err == nil {
				if evidence.SourceKind == "issue" {
					in.Sources[index].IssueID = uuidToString(evidence.SourceID)
				}
				if evidence.SourceKind == "chat" {
					in.Sources[index].ChatSessionID = uuidToString(evidence.SourceID)
				}
				continue
			}
		}
		if source.MessageID != "" && source.TaskID == "" {
			writeError(w, 400, "message source requires a task")
			return
		}
		if source.TaskID != "" {
			id, e := memoryUUID(source.TaskID)
			if e != nil {
				writeError(w, 400, "invalid source task")
				return
			}

			t, e := h.Queries.GetAgentTask(r.Context(), id)
			if e != nil || h.TaskService.ResolveTaskWorkspaceID(r.Context(), t) != uuidToString(p.WorkspaceID) {
				writeError(w, 403, "source outside workspace")
				return
			}
			sourceProject := h.memoryTaskProject(r.Context(), t)
			in.Sources[index].IssueID = uuidToString(t.IssueID)
			in.Sources[index].ChatSessionID = uuidToString(t.ChatSessionID)
			if p.ID.Valid && sourceProject != p.ID {
				writeError(w, 403, "source outside project")
				return
			}
			if source.MessageID != "" {
				mid, valid := parseUUIDOrBadRequest(w, source.MessageID, "source message id")
				if !valid {
					return
				}
				exists, err := h.Queries.MemorySourceMessageExists(r.Context(), db.MemorySourceMessageExistsParams{TaskID: id, MessageID: mid})
				if err != nil || !exists {
					writeError(w, 400, "source message does not belong to task")
					return
				}
			}
		}
	}
	sources, _ := json.Marshal(in.Sources)
	if in.Sources == nil {
		sources = []byte("[]")
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "failed to begin memory update")
		return
	}
	defer tx.Rollback(r.Context())
	q := h.Queries.WithTx(tx)
	if _, err = q.MemoryWorkspaceLock(r.Context(), p.WorkspaceID); err != nil {
		writeError(w, 500, "failed to lock workspace")
		return
	}
	actor, human, allowCurated, ok := h.memoryWriter(w, r, p, q)
	if !ok {
		return
	}
	if err = lockMemoryScope(r.Context(), q, p); err != nil {
		writeError(w, 404, "project not found")
		return
	}
	var row db.ProjectMemory
	if raw := chi.URLParam(r, "memoryId"); raw != "" {
		id, valid := parseUUIDOrBadRequest(w, raw, "memory id")
		if !valid {
			return
		}
		row, err = q.ReviseProjectMemory(r.Context(), db.ReviseProjectMemoryParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID, ID: id, Title: in.Title, Summary: in.Summary, Content: in.Content, Applicability: in.Applicability, Keywords: in.Keywords, State: in.State, Sources: sources, Curated: human, UpdatedBy: actor, ExpectedRevision: in.ExpectedRevision, AllowCurated: allowCurated})
	} else {
		row, err = q.SaveProjectMemory(r.Context(), db.SaveProjectMemoryParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID, Key: in.Key, Title: in.Title, Summary: in.Summary, Content: in.Content, Applicability: in.Applicability, Keywords: in.Keywords, State: in.State, Sources: sources, Curated: human, UpdatedBy: actor, ExpectedRevision: in.ExpectedRevision})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 409, "memory changed, deleted, or protected by a human edit; reload before retrying")
		return
	}
	if err != nil {
		writeError(w, 500, "failed to save memory")
		return
	}
	snapshot, _ := json.Marshal(service.MemoryEntry(row))
	if err = q.RecordProjectMemoryRevision(r.Context(), db.RecordProjectMemoryRevisionParams{MemoryID: row.ID, Revision: row.Revision, Snapshot: snapshot, TaskID: memoryRevisionTask(r)}); err == nil {
		err = q.BumpProjectMemoryRevision(r.Context(), db.BumpProjectMemoryRevisionParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, 500, "failed to commit memory")
		return
	}
	writeJSON(w, 200, service.MemoryEntry(row))
}
func (h *Handler) DeleteProjectMemory(w http.ResponseWriter, r *http.Request) {
	p, ok := h.loadMemoryScope(w, r)
	if !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "memoryId"), "memory id")
	if !ok {
		return
	}
	revision, err := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
	if err != nil || revision < 1 {
		writeError(w, 400, "revision required")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "failed to begin deletion")
		return
	}
	defer tx.Rollback(r.Context())
	q := h.Queries.WithTx(tx)
	if _, err = q.MemoryWorkspaceLock(r.Context(), p.WorkspaceID); err != nil {
		writeError(w, 500, "failed to lock workspace")
		return
	}
	actor, _, allow, ok := h.memoryWriter(w, r, p, q)
	if !ok {
		return
	}
	if err = lockMemoryScope(r.Context(), q, p); err != nil {
		writeError(w, 404, "project not found")
		return
	}
	row, err := q.DeleteProjectMemory(r.Context(), db.DeleteProjectMemoryParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID, ID: id, ExpectedRevision: revision, UpdatedBy: actor, AllowCurated: allow})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 409, "memory changed or protected; reload before retrying")
		return
	}
	if err != nil {
		writeError(w, 500, "failed to delete memory")
		return
	}
	snapshot, _ := json.Marshal(service.MemoryEntry(row))
	err = q.RecordProjectMemoryRevision(r.Context(), db.RecordProjectMemoryRevisionParams{MemoryID: row.ID, Revision: row.Revision, Snapshot: snapshot, TaskID: memoryRevisionTask(r)})
	if err == nil {
		err = q.BumpProjectMemoryRevision(r.Context(), db.BumpProjectMemoryRevisionParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID})
	}
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, 500, "failed to commit deletion")
		return
	}
	w.WriteHeader(204)
}

// Called only after memoryWriter validates the authenticated task identity.
func memoryRevisionTask(r *http.Request) pgtype.UUID {
	if r.Header.Get("X-Actor-Source") == "task_token" {
		id, _ := memoryUUID(r.Header.Get("X-Task-ID"))
		return id
	}
	return pgtype.UUID{}
}

func (h *Handler) RequestProjectMemory(w http.ResponseWriter, r *http.Request) {
	p, ok := h.loadMemoryScope(w, r)
	if !ok {
		return
	}
	if isMachineCredentialActor(r) {
		writeError(w, 403, "manual memory requests require a member")
		return
	}
	user, ok := parseUUIDOrBadRequest(w, r.Header.Get("X-User-ID"), "user id")
	if !ok {
		return
	}
	var body struct {
		Request string `json:"request"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 10000)).Decode(&body) != nil || strings.TrimSpace(body.Request) == "" {
		writeError(w, 400, "request required")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "failed to begin request")
		return
	}
	defer tx.Rollback(r.Context())
	q := h.Queries.WithTx(tx)
	if _, err = q.MemoryWorkspaceLock(r.Context(), p.WorkspaceID); err != nil {
		writeError(w, 500, "failed to lock workspace")
		return
	}
	if err = lockMemoryScope(r.Context(), q, p); err != nil {
		writeError(w, 404, "project not found")
		return
	}
	row, err := q.CreateManualMemoryJob(r.Context(), db.CreateManualMemoryJobParams{WorkspaceID: p.WorkspaceID, ProjectID: p.ID, RequestedBy: user, Request: body.Request})
	if err != nil {
		writeError(w, 500, "failed to request memory update")
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, 500, "failed to commit request")
		return
	}
	writeJSON(w, 202, row)
}
func (h *Handler) memoryJobForRequest(w http.ResponseWriter, r *http.Request) (db.ProjectMemoryJob, bool) {
	p, ok := h.loadMemoryScope(w, r)
	if !ok {
		return db.ProjectMemoryJob{}, false
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "jobId"), "job id")
	if !ok {
		return db.ProjectMemoryJob{}, false
	}
	j, err := h.Queries.GetMemoryJob(r.Context(), db.GetMemoryJobParams{WorkspaceID: p.WorkspaceID, ID: id})
	if err != nil || j.ProjectID != p.ID {
		writeError(w, 404, "memory job not found")
		return j, false
	}
	if r.Header.Get("X-Actor-Source") == "task_token" && uuidToString(j.TaskID) != r.Header.Get("X-Task-ID") {
		writeError(w, 403, "memory job belongs to another task")
		return j, false
	}
	return j, true
}
func (h *Handler) ProjectMemorySources(w http.ResponseWriter, r *http.Request) {
	j, ok := h.memoryJobForRequest(w, r)
	if !ok {
		return
	}
	if j.InteractionID.Valid {
		valid, err := h.Queries.MemoryJobSourceExists(r.Context(), db.MemoryJobSourceExistsParams{InteractionID: j.InteractionID, ProjectID: j.ProjectID})
		if err != nil || !valid {
			writeError(w, 409, "memory source changed or was removed")
			return
		}
		if raw := r.URL.Query().Get("message_id"); raw != "" {
			id, ok := parseUUIDOrBadRequest(w, raw, "message id")
			if !ok {
				return
			}
			body, err := h.Queries.GetMemoryEvidenceByID(r.Context(), db.GetMemoryEvidenceByIDParams{InteractionID: j.InteractionID, EventID: id, UntilAt: j.SourceEndAt})
			if err != nil {
				writeError(w, 404, "source message not found")
				return
			}
			writeJSON(w, 200, map[string]any{"detail": projectmemory.EvidenceDetail(body)})
			return
		}
		progress, err := h.Queries.GetMemoryInteractionProgress(r.Context(), j.InteractionID)
		if err != nil {
			writeError(w, 500, "failed to read memory context")
			return
		}
		writeJSON(w, 200, map[string]any{"request": j.Request, "evidence": json.RawMessage(j.SourcePayload),
			"previous_summary": j.PreviousSummary, "has_more": j.HasMore, "source_kind": progress.SourceKind,
			"source_id": uuidToString(progress.SourceID), "messages": []any{}, "related_tasks": []any{}, "next_after": nil})
		return
	}
	response := map[string]any{"request": j.Request, "cutoff": j.CreatedAt.Time.Format(time.RFC3339), "source_task_id": uuidToPtr(j.SourceTaskID), "messages": []any{}, "related_tasks": []any{}, "interaction": nil, "next_after": nil}
	if j.SourceTaskID.Valid {
		source, err := h.Queries.GetAgentTask(r.Context(), j.SourceTaskID)
		if err != nil || h.memoryTaskProject(r.Context(), source) != j.ProjectID {
			writeError(w, 409, "source task is no longer in this project")
			return
		}
		related, err := h.Queries.ListMemoryRelatedTasks(r.Context(), j.SourceTaskID)
		if err != nil {
			writeError(w, 500, "failed to read source tasks")
			return
		}
		response["related_tasks"] = related
		taskID := j.SourceTaskID
		if raw := r.URL.Query().Get("task_id"); raw != "" {
			parsed, valid := parseUUIDOrBadRequest(w, raw, "source task id")
			if !valid {
				return
			}
			found := false
			for _, t := range related {
				if t.ID == parsed {
					found = true
				}
			}
			if !found {
				writeError(w, 403, "source task not in this interaction")
				return
			}
			taskID = parsed
		}
		after, _ := strconv.Atoi(r.URL.Query().Get("after"))
		if after < 0 {
			after = 0
		}
		messages, err := h.Queries.ListMemorySourceMessages(r.Context(), db.ListMemorySourceMessagesParams{TaskID: taskID, AfterSeq: int32(after)})
		if err != nil {
			writeError(w, 500, "failed to read source messages")
			return
		}
		for i := range messages {
			messages[i].Content.String = redact.Text(messages[i].Content.String)
			if len(messages[i].Input) > 0 {
				messages[i].Input = redactMemoryJSON(messages[i].Input)
			}
			messages[i].Output.String = redact.Text(messages[i].Output.String)
			if len(messages[i].Output.String) > 16000 {
				messages[i].Output.String = string([]rune(messages[i].Output.String)[:min(4000, len([]rune(messages[i].Output.String)))])
				messages[i].OutputTruncated = pgtype.Bool{Bool: true, Valid: true}
			}
		}
		type sourceMessage struct {
			db.TaskMessage
			Input json.RawMessage `json:"input"`
		}
		readable := make([]sourceMessage, 0, len(messages))
		for _, m := range messages {
			readable = append(readable, sourceMessage{TaskMessage: m, Input: json.RawMessage(m.Input)})
		}
		response["messages"] = readable
		if len(messages) == 50 {
			response["next_after"] = messages[len(messages)-1].Seq
		}
		interaction, err := h.Queries.GetMemoryInteraction(r.Context(), db.GetMemoryInteractionParams{TaskID: j.SourceTaskID, Cutoff: j.CreatedAt})
		if err != nil {
			writeError(w, 500, "failed to read interaction")
			return
		}
		response["interaction"] = json.RawMessage(redactMemoryJSON(interaction))
	}
	writeJSON(w, 200, response)
}
func (h *Handler) FinishProjectMemory(w http.ResponseWriter, r *http.Request) {
	j, ok := h.memoryJobForRequest(w, r)
	if !ok {
		return
	}
	if r.Header.Get("X-Actor-Source") != "task_token" || uuidToString(j.TaskID) != r.Header.Get("X-Task-ID") {
		writeError(w, 403, "running memory task required")
		return
	}
	var body struct {
		Summary string `json:"summary"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12000)).Decode(&body); err != nil {
			writeError(w, 400, "invalid summary")
			return
		}
	}
	if len(body.Summary) > 8000 {
		writeError(w, 400, "summary too long")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, 500, "failed to finish memory")
		return
	}
	defer tx.Rollback(r.Context())
	q := h.Queries.WithTx(tx)
	ws, err := q.MemoryWorkspaceLock(r.Context(), j.WorkspaceID)
	if err != nil {
		writeError(w, 500, "failed to finish memory")
		return
	}
	if j.Request == "" && !projectmemory.AutomaticEnabled(ws.Settings) {
		writeError(w, 409, "automatic extraction disabled")
		return
	}
	if j.InteractionID.Valid {
		valid, e := q.MemoryJobSourceExists(r.Context(), db.MemoryJobSourceExistsParams{InteractionID: j.InteractionID, ProjectID: j.ProjectID})
		if e != nil || !valid {
			writeError(w, 409, "memory source changed or was removed")
			return
		}
	}
	row, err := q.SubmitMemoryJob(r.Context(), j.TaskID)
	if err != nil {
		writeError(w, 409, "memory job already submitted or not running")
		return
	}
	err = q.CompleteMemoryInteraction(r.Context(), db.CompleteMemoryInteractionParams{JobID: j.ID, ContextSummary: redact.Text(body.Summary)})
	if err == nil {
		err = tx.Commit(r.Context())
	}
	if err != nil {
		writeError(w, 500, "failed to finish memory")
		return
	}
	writeJSON(w, 200, row)
}

func redactMemoryJSON(data []byte) []byte {
	var value any
	if json.Unmarshal(data, &value) != nil {
		return []byte("null")
	}
	var scrub func(any) any
	scrub = func(v any) any {
		switch node := v.(type) {
		case map[string]any:
			for key, child := range node {
				lower := strings.ToLower(key)
				sensitive := false
				for _, word := range []string{"password", "passwd", "secret", "authorization", "cookie", "api_key", "apikey", "access_token", "refresh_token", "private_key"} {
					if strings.Contains(lower, word) {
						sensitive = true
						break
					}
				}
				if sensitive {
					node[key] = "[REDACTED]"
				} else {
					node[key] = scrub(child)
				}
			}
		case []any:
			for i, child := range node {
				node[i] = scrub(child)
			}
		}
		return v
	}
	redacted := redact.InputMap(map[string]any{"value": scrub(value)})
	out, err := json.Marshal(redacted["value"])
	if err != nil {
		return []byte("null")
	}
	return out
}

func (h *Handler) memoryTaskProject(ctx context.Context, t db.AgentTaskQueue) pgtype.UUID {
	if t.IssueID.Valid {
		i, err := h.Queries.GetIssue(ctx, t.IssueID)
		if err == nil {
			return i.ProjectID
		}
	}
	if t.ChatSessionID.Valid {
		c, err := h.Queries.GetChatSession(ctx, t.ChatSessionID)
		if err == nil {
			return c.ProjectID
		}
	}
	if t.AutopilotRunID.Valid {
		run, err := h.Queries.GetAutopilotRun(ctx, t.AutopilotRunID)
		if err == nil {
			ap, err := h.Queries.GetAutopilot(ctx, run.AutopilotID)
			if err == nil {
				return ap.ProjectID
			}
		}
	}
	return pgtype.UUID{}
}

func (h *Handler) RetryProjectMemory(w http.ResponseWriter, r *http.Request) {
	if isMachineCredentialActor(r) {
		writeError(w, 403, "member required")
		return
	}
	j, ok := h.memoryJobForRequest(w, r)
	if !ok {
		return
	}
	row, err := h.Queries.RetryMemoryJob(r.Context(), db.RetryMemoryJobParams{ID: j.ID, WorkspaceID: j.WorkspaceID})
	if err != nil {
		writeError(w, 409, "only failed memory reviews can be retried")
		return
	}
	writeJSON(w, 202, row)
}
