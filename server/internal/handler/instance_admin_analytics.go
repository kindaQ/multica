package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (h *Handler) listInstanceIssueTrend(r *http.Request) ([]map[string]any, error) {
	rows, err := h.DB.Query(r.Context(), `WITH first_done AS (
  SELECT issue_id,min(created_at) AS completed_at FROM activity_log
  WHERE action='status_changed' AND details->>'to'='done' GROUP BY issue_id
)
SELECT d.day::date,count(DISTINCT i.id)::bigint,count(DISTINCT fd.issue_id)::bigint
FROM generate_series(current_date-29,current_date,interval '1 day') d(day)
LEFT JOIN issue i ON i.created_at>=d.day AND i.created_at<d.day+interval '1 day'
LEFT JOIN first_done fd ON fd.completed_at>=d.day AND fd.completed_at<d.day+interval '1 day'
GROUP BY d.day ORDER BY d.day`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]map[string]any, 0, 30)
	for rows.Next() {
		var day pgtype.Date
		var created, completed int64
		if err := rows.Scan(&day, &created, &completed); err != nil {
			return nil, err
		}
		result = append(result, map[string]any{"day": day.Time.Format("2006-01-02"), "created_count": created, "completed_count": completed})
	}
	return result, rows.Err()
}

type adminTaskFilter struct {
	Date, DateFrom, DateTo                       string
	WorkspaceID, OwnerUserID, InitiatorUserID    string
	IssueID, AgentID, RuntimeID, Provider, Model string
	Status                                       string
	IncludeChildIssues                           bool
}

type instanceAdminTask struct {
	ID, Status, IssueID, IssueKey, IssueTitle  string
	WorkspaceID, WorkspaceName, WorkspaceSlug  string
	AgentID, AgentName, RuntimeID, RuntimeName string
	OwnerUserID, OwnerName                     *string
	InitiatorUserID, InitiatorName             *string
	Providers, Models, CreatedAt               string
	StartedAt, CompletedAt                     *string
	DurationMS, InputTokens, OutputTokens      int64
	CacheReadTokens, CacheWriteTokens          int64
	TokenCount                                 int64
	Error                                      *string
}

func (t instanceAdminTask) json() map[string]any {
	return map[string]any{
		"id": t.ID, "status": t.Status, "issue_id": t.IssueID, "issue_key": t.IssueKey, "issue_title": t.IssueTitle,
		"workspace_id": t.WorkspaceID, "workspace_name": t.WorkspaceName, "workspace_slug": t.WorkspaceSlug,
		"agent_id": t.AgentID, "agent_name": t.AgentName, "runtime_id": t.RuntimeID, "runtime_name": t.RuntimeName,
		"owner_user_id": t.OwnerUserID, "owner_name": t.OwnerName, "initiator_user_id": t.InitiatorUserID, "initiator_name": t.InitiatorName,
		"providers": t.Providers, "models": t.Models, "created_at": t.CreatedAt, "started_at": t.StartedAt, "completed_at": t.CompletedAt,
		"duration_ms": t.DurationMS, "input_tokens": t.InputTokens, "output_tokens": t.OutputTokens,
		"cache_read_tokens": t.CacheReadTokens, "cache_write_tokens": t.CacheWriteTokens, "token_count": t.TokenCount, "error": t.Error,
	}
}

func parseAdminTaskFilter(r *http.Request) adminTaskFilter {
	q := r.URL.Query()
	return adminTaskFilter{
		Date: q.Get("date"), DateFrom: q.Get("date_from"), DateTo: q.Get("date_to"), WorkspaceID: q.Get("workspace_id"),
		OwnerUserID: q.Get("owner_user_id"), InitiatorUserID: q.Get("initiator_user_id"), IssueID: q.Get("issue_id"),
		AgentID: q.Get("agent_id"), RuntimeID: q.Get("runtime_id"), Provider: q.Get("provider"), Model: q.Get("model"), Status: q.Get("status"),
		IncludeChildIssues: q.Get("include_child_issues") == "true",
	}
}

func validateAdminTaskFilter(w http.ResponseWriter, filter adminTaskFilter) bool {
	for name, value := range map[string]string{"workspace_id": filter.WorkspaceID, "owner_user_id": filter.OwnerUserID, "initiator_user_id": filter.InitiatorUserID, "issue_id": filter.IssueID, "agent_id": filter.AgentID, "runtime_id": filter.RuntimeID} {
		if value != "" {
			if _, ok := parseUUIDOrBadRequest(w, value, name); !ok {
				return false
			}
		}
	}
	for name, value := range map[string]string{"date": filter.Date, "date_from": filter.DateFrom, "date_to": filter.DateTo} {
		if value != "" {
			if _, err := time.Parse("2006-01-02", value); err != nil {
				writeError(w, http.StatusBadRequest, name+" must use YYYY-MM-DD")
				return false
			}
		}
	}
	validStatuses := map[string]bool{"active": true, "queued": true, "dispatched": true, "running": true, "waiting_local_directory": true, "completed": true, "failed": true, "cancelled": true}
	if filter.Status != "" && !validStatuses[filter.Status] {
		writeError(w, http.StatusBadRequest, "invalid task status")
		return false
	}
	return true
}

func adminTaskConditions(filter adminTaskFilter, start int) (string, []any) {
	conditions := make([]string, 0, 12)
	args := make([]any, 0, 12)
	add := func(expr string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(expr, start+len(args)-1))
	}
	if filter.Date != "" {
		add("t.created_at >= $%[1]d::date AND t.created_at < $%[1]d::date + interval '1 day'", filter.Date)
	}
	if filter.DateFrom != "" {
		add("t.created_at >= $%d::date", filter.DateFrom)
	}
	if filter.DateTo != "" {
		add("t.created_at < $%d::date + interval '1 day'", filter.DateTo)
	}
	if filter.WorkspaceID != "" {
		add("i.workspace_id = $%d::uuid", filter.WorkspaceID)
	}
	if filter.OwnerUserID != "" {
		add("a.owner_id = $%d::uuid", filter.OwnerUserID)
	}
	if filter.InitiatorUserID != "" {
		add("t.initiator_user_id = $%d::uuid", filter.InitiatorUserID)
	}
	if filter.IssueID != "" {
		if filter.IncludeChildIssues {
			add("t.issue_id IN (WITH RECURSIVE issue_scope AS (SELECT id FROM issue WHERE id = $%d::uuid UNION ALL SELECT child.id FROM issue child JOIN issue_scope parent ON child.parent_issue_id = parent.id) SELECT id FROM issue_scope)", filter.IssueID)
		} else {
			add("t.issue_id = $%d::uuid", filter.IssueID)
		}
	}
	if filter.AgentID != "" {
		add("t.agent_id = $%d::uuid", filter.AgentID)
	}
	if filter.RuntimeID != "" {
		add("t.runtime_id = $%d::uuid", filter.RuntimeID)
	}
	if filter.Status != "" {
		if filter.Status == "active" {
			conditions = append(conditions, "t.status IN ('queued','dispatched','running','waiting_local_directory')")
		} else {
			add("t.status = $%d", filter.Status)
		}
	}
	if filter.Provider != "" {
		add("EXISTS (SELECT 1 FROM task_usage uf WHERE uf.task_id = t.id AND uf.provider = $%d)", filter.Provider)
	}
	if filter.Model != "" {
		add("EXISTS (SELECT 1 FROM task_usage uf WHERE uf.task_id = t.id AND uf.model = $%d)", filter.Model)
	}
	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

const adminTaskSelect = `
SELECT t.id, t.status, i.id, w.issue_prefix || '-' || i.number::text, i.title,
       w.id, w.name, w.slug, a.id, a.name, ar.id, COALESCE(ar.name, '已解绑 Runtime'),
       owner.id, owner.name, initiator.id, initiator.name,
       COALESCE(usage.providers, ''), COALESCE(usage.models, ''),
       t.created_at, t.started_at, t.completed_at,
       COALESCE((extract(epoch FROM (COALESCE(t.completed_at, now()) - t.started_at)) * 1000)::bigint, 0),
       COALESCE(usage.input_tokens, 0), COALESCE(usage.output_tokens, 0),
       COALESCE(usage.cache_read_tokens, 0), COALESCE(usage.cache_write_tokens, 0),
       COALESCE(usage.token_count, 0), NULLIF(COALESCE(t.failure_reason, t.error, ''), '')
FROM agent_task_queue t
JOIN issue i ON i.id = t.issue_id
JOIN workspace w ON w.id = i.workspace_id
JOIN agent a ON a.id = t.agent_id
LEFT JOIN agent_runtime ar ON ar.id = t.runtime_id
LEFT JOIN "user" owner ON owner.id = a.owner_id
LEFT JOIN "user" initiator ON initiator.id = t.initiator_user_id
LEFT JOIN LATERAL (
  SELECT string_agg(DISTINCT u.provider, ', ') AS providers,
         string_agg(DISTINCT u.model, ', ') AS models,
         sum(u.input_tokens)::bigint AS input_tokens, sum(u.output_tokens)::bigint AS output_tokens,
         sum(u.cache_read_tokens)::bigint AS cache_read_tokens, sum(u.cache_write_tokens)::bigint AS cache_write_tokens,
         sum(u.input_tokens + u.output_tokens + u.cache_read_tokens + u.cache_write_tokens)::bigint AS token_count
  FROM task_usage u WHERE u.task_id = t.id
) usage ON true`

func scanInstanceAdminTask(row pgx.Row) (instanceAdminTask, error) {
	var t instanceAdminTask
	var id, issueID, workspaceID, agentID, runtimeID pgtype.UUID
	var ownerID, initiatorID pgtype.UUID
	var ownerName, initiatorName, errText pgtype.Text
	var createdAt, startedAt, completedAt pgtype.Timestamptz
	err := row.Scan(&id, &t.Status, &issueID, &t.IssueKey, &t.IssueTitle, &workspaceID, &t.WorkspaceName, &t.WorkspaceSlug,
		&agentID, &t.AgentName, &runtimeID, &t.RuntimeName, &ownerID, &ownerName, &initiatorID, &initiatorName,
		&t.Providers, &t.Models, &createdAt, &startedAt, &completedAt, &t.DurationMS, &t.InputTokens, &t.OutputTokens,
		&t.CacheReadTokens, &t.CacheWriteTokens, &t.TokenCount, &errText)
	if err != nil {
		return t, err
	}
	t.ID, t.IssueID, t.WorkspaceID, t.AgentID, t.RuntimeID = uuidToString(id), uuidToString(issueID), uuidToString(workspaceID), uuidToString(agentID), uuidToString(runtimeID)
	t.OwnerUserID, t.InitiatorUserID = uuidToPtr(ownerID), uuidToPtr(initiatorID)
	t.OwnerName, t.InitiatorName, t.Error = textToPtr(ownerName), textToPtr(initiatorName), textToPtr(errText)
	t.CreatedAt, t.StartedAt, t.CompletedAt = timestampToString(createdAt), timestampToPtr(startedAt), timestampToPtr(completedAt)
	return t, nil
}

func (h *Handler) ListInstanceAdminTasks(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	filter := parseAdminTaskFilter(r)
	if !validateAdminTaskFilter(w, filter) {
		return
	}
	where, args := adminTaskConditions(filter, 1)
	limit, offset := 100, 0
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 {
		limit = min(n, 200)
	}
	if n, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && n >= 0 {
		offset = n
	}
	countSQL := "SELECT count(*) FROM agent_task_queue t JOIN issue i ON i.id=t.issue_id JOIN agent a ON a.id=t.agent_id" + where
	var total int64
	if err := h.DB.QueryRow(r.Context(), countSQL, args...).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count tasks")
		return
	}
	query := adminTaskSelect + where + fmt.Sprintf(" ORDER BY t.created_at DESC, t.id DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, limit, offset)
	rows, err := h.DB.Query(r.Context(), query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list tasks")
		return
	}
	defer rows.Close()
	tasks := make([]map[string]any, 0)
	for rows.Next() {
		task, scanErr := scanInstanceAdminTask(rows)
		if scanErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to read tasks")
			return
		}
		tasks = append(tasks, task.json())
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read tasks")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks, "total": total})
}

func (h *Handler) GetInstanceAdminTask(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "task_id")
	if !ok {
		return
	}
	task, err := scanInstanceAdminTask(h.DB.QueryRow(r.Context(), adminTaskSelect+" WHERE t.id = $1", id))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load task")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task.json()})
}

func (h *Handler) GetInstanceAdminDimension(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "id")
	if !ok {
		return
	}
	resource := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/admin/"), "/")[0]
	var entitySQL, dimension string
	switch resource {
	case "users":
		entitySQL, dimension = `SELECT id, COALESCE(NULLIF(name,''), email), email FROM "user" WHERE id=$1`, "user"
	case "workspaces":
		entitySQL, dimension = `SELECT id, name, slug FROM workspace WHERE id=$1`, "workspace"
	case "issues":
		entitySQL, dimension = `SELECT i.id, w.issue_prefix || '-' || i.number::text || ' ' || i.title, w.name FROM issue i JOIN workspace w ON w.id=i.workspace_id WHERE i.id=$1`, "issue"
	case "agents":
		entitySQL, dimension = `SELECT a.id, a.name, w.name FROM agent a JOIN workspace w ON w.id=a.workspace_id WHERE a.id=$1`, "agent"
	case "runtimes":
		entitySQL, dimension = `SELECT ar.id, ar.name, w.name FROM agent_runtime ar JOIN workspace w ON w.id=ar.workspace_id WHERE ar.id=$1`, "runtime"
	default:
		writeError(w, http.StatusNotFound, "resource not found")
		return
	}
	var entityID pgtype.UUID
	var name, subtitle string
	if err := h.DB.QueryRow(r.Context(), entitySQL, id).Scan(&entityID, &name, &subtitle); errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "resource not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load resource")
		return
	}
	filter := adminTaskFilter{}
	switch dimension {
	case "user":
		if r.URL.Query().Get("mode") == "initiated" {
			filter.InitiatorUserID = uuidToString(id)
		} else {
			filter.OwnerUserID = uuidToString(id)
		}
	case "workspace":
		filter.WorkspaceID = uuidToString(id)
	case "issue":
		filter.IssueID, filter.IncludeChildIssues = uuidToString(id), r.URL.Query().Get("include_child_issues") != "false"
	case "agent":
		filter.AgentID = uuidToString(id)
	case "runtime":
		filter.RuntimeID = uuidToString(id)
	}
	where, args := adminTaskConditions(filter, 1)
	base := " FROM agent_task_queue t JOIN issue i ON i.id=t.issue_id JOIN agent a ON a.id=t.agent_id LEFT JOIN task_usage u ON u.task_id=t.id" + where
	var taskCount, completed, failed, input, output, cacheRead, cacheWrite, tokens int64
	summarySQL := `SELECT count(DISTINCT t.id), count(DISTINCT t.id) FILTER (WHERE t.status='completed'), count(DISTINCT t.id) FILTER (WHERE t.status='failed'), COALESCE(sum(u.input_tokens),0), COALESCE(sum(u.output_tokens),0), COALESCE(sum(u.cache_read_tokens),0), COALESCE(sum(u.cache_write_tokens),0), COALESCE(sum(u.input_tokens+u.output_tokens+u.cache_read_tokens+u.cache_write_tokens),0)` + base
	if err := h.DB.QueryRow(r.Context(), summarySQL, args...).Scan(&taskCount, &completed, &failed, &input, &output, &cacheRead, &cacheWrite, &tokens); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load analytics")
		return
	}
	trendSQL := `SELECT d.day::date, count(DISTINCT t.id), count(DISTINCT t.id) FILTER (WHERE t.status='completed'), count(DISTINCT t.id) FILTER (WHERE t.status='failed'), COALESCE(sum(u.input_tokens+u.output_tokens+u.cache_read_tokens+u.cache_write_tokens),0)::bigint FROM generate_series(current_date-29,current_date,interval '1 day') d(day) LEFT JOIN (` + `SELECT t.* FROM agent_task_queue t JOIN issue i ON i.id=t.issue_id JOIN agent a ON a.id=t.agent_id` + where + `) t ON t.created_at>=d.day AND t.created_at<d.day+interval '1 day' LEFT JOIN task_usage u ON u.task_id=t.id GROUP BY d.day ORDER BY d.day`
	rows, err := h.DB.Query(r.Context(), trendSQL, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load trend")
		return
	}
	defer rows.Close()
	trend := make([]map[string]any, 0, 30)
	for rows.Next() {
		var day pgtype.Date
		var tc, cc, fc, tk int64
		if err := rows.Scan(&day, &tc, &cc, &fc, &tk); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read trend")
			return
		}
		trend = append(trend, map[string]any{"day": day.Time.Format("2006-01-02"), "task_count": tc, "completed_count": cc, "failed_count": fc, "token_count": tk})
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read trend")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entity": map[string]any{"id": uuidToString(entityID), "dimension": dimension, "name": name, "subtitle": subtitle}, "summary": map[string]any{"task_count": taskCount, "completed_task_count": completed, "failed_task_count": failed, "input_tokens": input, "output_tokens": output, "cache_read_tokens": cacheRead, "cache_write_tokens": cacheWrite, "token_count": tokens}, "trend": trend})
}
