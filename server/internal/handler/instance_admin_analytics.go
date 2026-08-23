package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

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

type adminTaskScope struct {
	WorkspaceID, OwnerUserID, IssueID, AgentID, RuntimeID string
	IncludeChildIssues                                    bool
}

func adminTaskScopeConditions(scope adminTaskScope, start int) (string, []any) {
	conditions := make([]string, 0, 5)
	args := make([]any, 0, 5)
	add := func(expr string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(expr, start+len(args)-1))
	}
	if scope.WorkspaceID != "" {
		add("i.workspace_id = $%d::uuid", scope.WorkspaceID)
	}
	if scope.OwnerUserID != "" {
		add("a.owner_id = $%d::uuid", scope.OwnerUserID)
	}
	if scope.IssueID != "" {
		if scope.IncludeChildIssues {
			add("t.issue_id IN (WITH RECURSIVE issue_scope AS (SELECT id FROM issue WHERE id = $%d::uuid UNION ALL SELECT child.id FROM issue child JOIN issue_scope parent ON child.parent_issue_id = parent.id) SELECT id FROM issue_scope)", scope.IssueID)
		} else {
			add("t.issue_id = $%d::uuid", scope.IssueID)
		}
	}
	if scope.AgentID != "" {
		add("t.agent_id = $%d::uuid", scope.AgentID)
	}
	if scope.RuntimeID != "" {
		add("t.runtime_id = $%d::uuid", scope.RuntimeID)
	}
	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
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
	scope := adminTaskScope{}
	switch dimension {
	case "user":
		scope.OwnerUserID = uuidToString(id)
	case "workspace":
		scope.WorkspaceID = uuidToString(id)
	case "issue":
		scope.IssueID, scope.IncludeChildIssues = uuidToString(id), r.URL.Query().Get("include_child_issues") != "false"
	case "agent":
		scope.AgentID = uuidToString(id)
	case "runtime":
		scope.RuntimeID = uuidToString(id)
	}
	where, args := adminTaskScopeConditions(scope, 1)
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
