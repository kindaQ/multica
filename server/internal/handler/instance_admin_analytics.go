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

func (h *Handler) getInstanceToolAnalytics(r *http.Request) (map[string]any, error) {
	var callCount, resultCount, taskCount, failedTaskCount, uniqueToolCount int64
	err := h.DB.QueryRow(r.Context(), `
SELECT count(*) FILTER (WHERE tm.type='tool_use')::bigint,
       count(*) FILTER (WHERE tm.type='tool_result')::bigint,
       count(DISTINCT tm.task_id) FILTER (WHERE tm.type='tool_use')::bigint,
       count(DISTINCT tm.task_id) FILTER (WHERE tm.type='tool_use' AND t.status='failed')::bigint,
       count(DISTINCT NULLIF(tm.tool,'')) FILTER (WHERE tm.type='tool_use')::bigint
FROM task_message tm
JOIN agent_task_queue t ON t.id=tm.task_id`).Scan(&callCount, &resultCount, &taskCount, &failedTaskCount, &uniqueToolCount)
	if err != nil {
		return nil, err
	}

	topRows, err := h.DB.Query(r.Context(), `
SELECT COALESCE(NULLIF(tm.tool,''),'未命名工具') AS tool,
       count(*)::bigint AS call_count,
       count(DISTINCT tm.task_id)::bigint AS task_count,
       count(DISTINCT tm.task_id) FILTER (WHERE t.status='failed')::bigint AS failed_task_count
FROM task_message tm
JOIN agent_task_queue t ON t.id=tm.task_id
WHERE tm.type='tool_use'
GROUP BY COALESCE(NULLIF(tm.tool,''),'未命名工具')
ORDER BY call_count DESC, tool ASC
LIMIT 10`)
	if err != nil {
		return nil, err
	}
	defer topRows.Close()
	topTools := make([]map[string]any, 0, 10)
	for topRows.Next() {
		var tool string
		var calls, tasks, failedTasks int64
		if err := topRows.Scan(&tool, &calls, &tasks, &failedTasks); err != nil {
			return nil, err
		}
		topTools = append(topTools, map[string]any{"tool": tool, "call_count": calls, "task_count": tasks, "failed_task_count": failedTasks})
	}
	if err := topRows.Err(); err != nil {
		return nil, err
	}

	trendRows, err := h.DB.Query(r.Context(), `
SELECT d.day::date,
       count(tm.id)::bigint AS call_count,
       count(tm.id) FILTER (WHERE t.status='failed')::bigint AS failed_task_call_count
FROM generate_series(current_date-29,current_date,interval '1 day') d(day)
LEFT JOIN task_message tm ON tm.type='tool_use' AND tm.created_at>=d.day AND tm.created_at<d.day+interval '1 day'
LEFT JOIN agent_task_queue t ON t.id=tm.task_id
GROUP BY d.day
ORDER BY d.day`)
	if err != nil {
		return nil, err
	}
	defer trendRows.Close()
	trend := make([]map[string]any, 0, 30)
	for trendRows.Next() {
		var day pgtype.Date
		var calls, failedCalls int64
		if err := trendRows.Scan(&day, &calls, &failedCalls); err != nil {
			return nil, err
		}
		trend = append(trend, map[string]any{"day": day.Time.Format("2006-01-02"), "call_count": calls, "failed_task_call_count": failedCalls})
	}
	if err := trendRows.Err(); err != nil {
		return nil, err
	}

	failureRate := float64(0)
	if taskCount > 0 {
		failureRate = float64(failedTaskCount) / float64(taskCount)
	}
	return map[string]any{
		"summary": map[string]any{
			"call_count": callCount, "result_count": resultCount, "task_count": taskCount,
			"failed_task_count": failedTaskCount, "failed_task_rate": failureRate, "unique_tool_count": uniqueToolCount,
		},
		"top_tools": topTools,
		"trend":     trend,
	}, nil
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
		entitySQL, dimension = `SELECT i.id, w.issue_prefix || '-' || i.number::text || ' ' || i.title, w.name, w.id, w.slug FROM issue i JOIN workspace w ON w.id=i.workspace_id WHERE i.id=$1`, "issue"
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
	// Only the issues dimension needs the workspace identity alongside the
	// entity (for the admin-side issue detail page to find the product
	// surface). Other dimensions leave workspaceID / workspaceSlug empty.
	var workspaceID pgtype.UUID
	var workspaceSlug string
	if dimension == "issue" {
		if err := h.DB.QueryRow(r.Context(), entitySQL, id).Scan(&entityID, &name, &subtitle, &workspaceID, &workspaceSlug); errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "resource not found")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load resource")
			return
		}
	} else {
		if err := h.DB.QueryRow(r.Context(), entitySQL, id).Scan(&entityID, &name, &subtitle); errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "resource not found")
			return
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load resource")
			return
		}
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
	entityPayload := map[string]any{
		"id":        uuidToString(entityID),
		"dimension": dimension,
		"name":      name,
		"subtitle":  subtitle,
	}
	if dimension == "issue" {
		entityPayload["workspace_id"] = uuidToString(workspaceID)
		entityPayload["workspace_slug"] = workspaceSlug
	}
	writeJSON(w, http.StatusOK, map[string]any{"entity": entityPayload, "summary": map[string]any{"task_count": taskCount, "completed_task_count": completed, "failed_task_count": failed, "input_tokens": input, "output_tokens": output, "cache_read_tokens": cacheRead, "cache_write_tokens": cacheWrite, "token_count": tokens}, "trend": trend})
}
