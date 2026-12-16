package handler

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (h *Handler) ListInstanceAdminIssueTasks(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	issueID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "issue_id")
	if !ok {
		return
	}
	tasks, err := h.listInstanceAdminIssueTasks(r, issueID, pgtype.UUID{})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list issue tasks")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (h *Handler) GetInstanceAdminIssueTask(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	issueID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "issue_id")
	if !ok {
		return
	}
	taskID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "taskId"), "task_id")
	if !ok {
		return
	}
	tasks, err := h.listInstanceAdminIssueTasks(r, issueID, taskID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load task")
		return
	}
	if len(tasks) == 0 {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}

	usageRows, err := h.DB.Query(r.Context(), `SELECT provider,model,input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,COALESCE(cost_usd_ticks,0)::bigint FROM task_usage WHERE task_id=$1 ORDER BY provider,model`, taskID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load task usage")
		return
	}
	usage := make([]map[string]any, 0)
	for usageRows.Next() {
		var provider, model string
		var input, output, cacheRead, cacheWrite, cost int64
		if err := usageRows.Scan(&provider, &model, &input, &output, &cacheRead, &cacheWrite, &cost); err != nil {
			usageRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read task usage")
			return
		}
		usage = append(usage, map[string]any{"provider": provider, "model": model, "input_tokens": input, "output_tokens": output, "cache_read_tokens": cacheRead, "cache_write_tokens": cacheWrite, "cost_usd_ticks": cost})
	}
	if err := usageRows.Err(); err != nil {
		usageRows.Close()
		writeError(w, http.StatusInternalServerError, "failed to read task usage")
		return
	}
	usageRows.Close()

	toolRows, err := h.DB.Query(r.Context(), `SELECT COALESCE(NULLIF(tool,''),'未命名工具'),count(*) FILTER (WHERE type='tool_use')::bigint,count(*) FILTER (WHERE type='tool_result')::bigint FROM task_message WHERE task_id=$1 AND type IN ('tool_use','tool_result') GROUP BY COALESCE(NULLIF(tool,''),'未命名工具') ORDER BY count(*) FILTER (WHERE type='tool_use') DESC,1`, taskID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load tool metrics")
		return
	}
	toolMetrics := make([]map[string]any, 0)
	for toolRows.Next() {
		var tool string
		var calls, results int64
		if err := toolRows.Scan(&tool, &calls, &results); err != nil {
			toolRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read tool metrics")
			return
		}
		toolMetrics = append(toolMetrics, map[string]any{"tool": tool, "call_count": calls, "result_count": results})
	}
	if err := toolRows.Err(); err != nil {
		toolRows.Close()
		writeError(w, http.StatusInternalServerError, "failed to read tool metrics")
		return
	}
	toolRows.Close()

	messageRows, err := h.DB.Query(r.Context(), `SELECT seq,type,COALESCE(tool,''),input,COALESCE(output,''),created_at FROM task_message WHERE task_id=$1 AND type IN ('tool_use','tool_result') ORDER BY seq`, taskID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load tool calls")
		return
	}
	defer messageRows.Close()
	messages := make([]map[string]any, 0)
	for messageRows.Next() {
		var seq int32
		var messageType, tool, output string
		var input []byte
		var createdAt pgtype.Timestamptz
		if err := messageRows.Scan(&seq, &messageType, &tool, &input, &output, &createdAt); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read tool calls")
			return
		}
		var decodedInput any
		if len(input) > 0 {
			_ = json.Unmarshal(input, &decodedInput)
		}
		messages = append(messages, map[string]any{"seq": seq, "type": messageType, "tool": tool, "input": decodedInput, "output": output, "created_at": timestampToString(createdAt)})
	}
	if err := messageRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read tool calls")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": tasks[0], "usage": usage, "tool_metrics": toolMetrics, "tool_messages": messages})
}

func (h *Handler) listInstanceAdminIssueTasks(r *http.Request, issueID, taskID pgtype.UUID) ([]map[string]any, error) {
	rows, err := h.DB.Query(r.Context(), `WITH usage AS (
  SELECT task_id,
         COALESCE(sum(input_tokens),0)::bigint input_tokens,
         COALESCE(sum(output_tokens),0)::bigint output_tokens,
         COALESCE(sum(cache_read_tokens),0)::bigint cache_read_tokens,
         COALESCE(sum(cache_write_tokens),0)::bigint cache_write_tokens,
         COALESCE(sum(input_tokens+output_tokens+cache_read_tokens+cache_write_tokens),0)::bigint token_count,
         string_agg(DISTINCT provider,', ' ORDER BY provider) providers,
         string_agg(DISTINCT model,', ' ORDER BY model) models
  FROM task_usage GROUP BY task_id
), tools AS (
  SELECT task_id,count(*) FILTER (WHERE type='tool_use')::bigint tool_call_count,count(*) FILTER (WHERE type='tool_result')::bigint tool_result_count
  FROM task_message GROUP BY task_id
)
SELECT t.id,t.status,t.created_at,t.started_at,t.completed_at,
       CASE WHEN t.started_at IS NULL THEN 0 ELSE GREATEST(0,floor(extract(epoch FROM (COALESCE(t.completed_at,now())-t.started_at))*1000))::bigint END duration_ms,
       a.id,a.name,ar.id,COALESCE(ar.name,''),COALESCE(owner.name,''),
       COALESCE(u.input_tokens,0),COALESCE(u.output_tokens,0),COALESCE(u.cache_read_tokens,0),COALESCE(u.cache_write_tokens,0),COALESCE(u.token_count,0),
       COALESCE(u.providers,''),COALESCE(u.models,''),COALESCE(tools.tool_call_count,0),COALESCE(tools.tool_result_count,0),COALESCE(t.error,''),COALESCE(t.failure_reason,'')
FROM agent_task_queue t
JOIN agent a ON a.id=t.agent_id
LEFT JOIN agent_runtime ar ON ar.id=t.runtime_id
LEFT JOIN "user" owner ON owner.id=a.owner_id
LEFT JOIN usage u ON u.task_id=t.id
LEFT JOIN tools ON tools.task_id=t.id
WHERE t.issue_id=$1 AND ($2::uuid IS NULL OR t.id=$2)
ORDER BY t.created_at DESC`, issueID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]map[string]any, 0)
	for rows.Next() {
		var id, agentID, runtimeID pgtype.UUID
		var status, agentName, runtimeName, ownerName, providers, models, taskError, failureReason string
		var createdAt, startedAt, completedAt pgtype.Timestamptz
		var duration, input, output, cacheRead, cacheWrite, tokens, toolCalls, toolResults int64
		if err := rows.Scan(&id, &status, &createdAt, &startedAt, &completedAt, &duration, &agentID, &agentName, &runtimeID, &runtimeName, &ownerName, &input, &output, &cacheRead, &cacheWrite, &tokens, &providers, &models, &toolCalls, &toolResults, &taskError, &failureReason); err != nil {
			return nil, err
		}
		task := map[string]any{
			"id": uuidToString(id), "issue_id": uuidToString(issueID), "status": status,
			"created_at": timestampToString(createdAt), "started_at": timestampToPtr(startedAt), "completed_at": timestampToPtr(completedAt), "duration_ms": duration,
			"agent_id": uuidToString(agentID), "agent_name": agentName, "runtime_id": uuidToString(runtimeID), "runtime_name": runtimeName, "owner_name": ownerName,
			"input_tokens": input, "output_tokens": output, "cache_read_tokens": cacheRead, "cache_write_tokens": cacheWrite, "token_count": tokens,
			"providers": providers, "models": models, "tool_call_count": toolCalls, "tool_result_count": toolResults, "error": taskError, "failure_reason": failureReason,
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}
