package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type instanceAdminRecord struct {
	Email       string  `json:"email"`
	UserID      *string `json:"user_id"`
	UserName    string  `json:"user_name"`
	AvatarURL   *string `json:"avatar_url"`
	Status      string  `json:"status"`
	CreatedAt   string  `json:"created_at"`
	ActivatedAt *string `json:"activated_at"`
}

func (h *Handler) requireInstanceAdmin(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return pgtype.UUID{}, false
	}
	parsed, ok := parseUUIDOrBadRequest(w, userID, "user_id")
	if !ok {
		return pgtype.UUID{}, false
	}
	admin, err := h.Queries.IsInstanceAdmin(r.Context(), parsed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify instance administrator")
		return pgtype.UUID{}, false
	}
	if !admin {
		writeError(w, http.StatusForbidden, "instance administrator access required")
		return pgtype.UUID{}, false
	}
	return parsed, true
}

func instanceAdminPage(r *http.Request) (string, int32, int32) {
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	limit := int64(100)
	offset := int64(0)
	if parsed, err := strconv.ParseInt(r.URL.Query().Get("limit"), 10, 32); err == nil && parsed > 0 {
		limit = min(parsed, 200)
	}
	if parsed, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 32); err == nil && parsed >= 0 {
		offset = parsed
	}
	return search, int32(limit), int32(offset)
}

func (h *Handler) GetInstanceAdminOverview(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	counts, err := h.Queries.GetInstanceOverviewCounts(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load instance overview")
		return
	}
	trend, err := h.Queries.ListInstanceTaskTrend(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load instance activity")
		return
	}
	points := make([]map[string]any, 0, len(trend))
	for _, point := range trend {
		day := ""
		if point.Day.Valid {
			day = point.Day.Time.Format("2006-01-02")
		}
		points = append(points, map[string]any{
			"day":             day,
			"task_count":      point.TaskCount,
			"completed_count": point.CompletedCount,
			"failed_count":    point.FailedCount,
			"token_count":     point.TokenCount,
		})
	}
	issueTrend, err := h.listInstanceIssueTrend(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load issue activity")
		return
	}
	toolAnalytics, err := h.getInstanceToolAnalytics(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load tool activity")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"counts": counts, "trend": points, "issue_trend": issueTrend, "tool_analytics": toolAnalytics})
}

func (h *Handler) ListInstanceAdminUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	search, limit, offset := instanceAdminPage(r)
	rows, err := h.Queries.ListInstanceUsers(r.Context(), db.ListInstanceUsersParams{Search: search, PageLimit: limit, PageOffset: offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list users")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": rows})
}

func (h *Handler) ListInstanceAdminIssues(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	// workspace_id may carry one or many UUIDs, comma-separated. Each must be
	// a valid UUID; the SQL filter accepts the whole string and parses it
	// server-side so a single hit on an empty value still means "all".
	workspaceID := strings.TrimSpace(r.URL.Query().Get("workspace_id"))
	if workspaceID != "" {
		parts := strings.Split(workspaceID, ",")
		cleaned := make([]string, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part != "" {
				cleaned = append(cleaned, part)
			}
		}
		if len(cleaned) == 0 {
			workspaceID = ""
		} else if _, ok := parseUUIDSliceOrBadRequest(w, cleaned, "workspace_id"); !ok {
			return
		}
	}
	ownerUserID := strings.TrimSpace(r.URL.Query().Get("owner_user_id"))
	agentID := strings.TrimSpace(r.URL.Query().Get("agent_id"))
	runtimeID := strings.TrimSpace(r.URL.Query().Get("runtime_id"))
	for name, value := range map[string]string{"owner_user_id": ownerUserID, "agent_id": agentID, "runtime_id": runtimeID} {
		if value != "" {
			if _, ok := parseUUIDOrBadRequest(w, value, name); !ok {
				return
			}
		}
	}
	dateFrom := strings.TrimSpace(r.URL.Query().Get("date_from"))
	dateTo := strings.TrimSpace(r.URL.Query().Get("date_to"))
	taskDate := strings.TrimSpace(r.URL.Query().Get("task_date"))
	for name, value := range map[string]string{"date_from": dateFrom, "date_to": dateTo, "task_date": taskDate} {
		if value != "" {
			if _, err := time.Parse("2006-01-02", value); err != nil {
				writeError(w, http.StatusBadRequest, name+" must use YYYY-MM-DD")
				return
			}
		}
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	statusCategory := strings.TrimSpace(r.URL.Query().Get("status_category"))
	switch statusCategory {
	case "", "unstarted", "started", "done", "closed":
	default:
		writeError(w, http.StatusBadRequest, "Invalid issue status category")
		return
	}
	taskStatus := strings.TrimSpace(r.URL.Query().Get("task_status"))
	query := `WITH RECURSIVE
matches AS (
  SELECT i.id, i.parent_issue_id
  FROM issue i JOIN workspace w ON w.id=i.workspace_id
  WHERE ($1::text='' OR i.title ILIKE '%'||$1||'%' OR (w.issue_prefix||'-'||i.number::text) ILIKE '%'||$1||'%')
    AND ($2::text='' OR i.workspace_id = ANY(string_to_array($2, ',')::uuid[])) AND ($3::text='' OR i.status=$3)
    AND ($11::text='' OR (i.status='done' AND $11='done') OR EXISTS (
      SELECT 1 FROM issue_status s WHERE s.workspace_id=i.workspace_id AND s.key=i.status AND s.category=$11
    ))
    AND ($4::text='' OR EXISTS (SELECT 1 FROM agent_task_queue ft JOIN agent fa ON fa.id=ft.agent_id WHERE ft.issue_id=i.id AND fa.owner_id=$4::uuid))
    AND ($5::text='' OR EXISTS (SELECT 1 FROM agent_task_queue ft WHERE ft.issue_id=i.id AND ft.agent_id=$5::uuid))
    AND ($6::text='' OR EXISTS (SELECT 1 FROM agent_task_queue ft WHERE ft.issue_id=i.id AND ft.runtime_id=$6::uuid))
    AND ($7::text='' OR i.created_at >= $7::date)
    AND ($8::text='' OR i.created_at < $8::date + interval '1 day')
    AND ($9::text='' OR EXISTS (SELECT 1 FROM agent_task_queue ft WHERE ft.issue_id=i.id AND ft.created_at >= $9::date AND ft.created_at < $9::date + interval '1 day'))
    AND ($10::text='' OR EXISTS (SELECT 1 FROM agent_task_queue ft WHERE ft.issue_id=i.id AND (($10='active' AND ft.status IN ('queued','dispatched','running','waiting_local_directory')) OR ($10<>'active' AND ft.status=$10))))
),
visible AS (
  SELECT id,parent_issue_id FROM matches
  UNION
  SELECT parent.id,parent.parent_issue_id FROM issue parent JOIN visible child ON child.parent_issue_id=parent.id
),
hierarchy AS (
  SELECT i.id,i.parent_issue_id,0 AS depth FROM issue i WHERE i.parent_issue_id IS NULL
  UNION ALL
  SELECT child.id,child.parent_issue_id,parent.depth+1 FROM issue child JOIN hierarchy parent ON child.parent_issue_id=parent.id
),
descendants AS (
  SELECT i.id AS root_id,i.id AS issue_id FROM issue i
  UNION ALL
  SELECT d.root_id,child.id FROM descendants d JOIN issue child ON child.parent_issue_id=d.issue_id
),
task_tokens AS (
  SELECT t.id,t.issue_id,COALESCE(sum(u.input_tokens+u.output_tokens+u.cache_read_tokens+u.cache_write_tokens),0)::bigint AS tokens
  FROM agent_task_queue t LEFT JOIN task_usage u ON u.task_id=t.id GROUP BY t.id,t.issue_id
),
direct_stats AS (SELECT issue_id,count(*)::bigint task_count,COALESCE(sum(tokens),0)::bigint tokens FROM task_tokens GROUP BY issue_id),
subtree_stats AS (
  SELECT d.root_id,count(tt.id)::bigint task_count,COALESCE(sum(tt.tokens),0)::bigint tokens
  FROM descendants d LEFT JOIN task_tokens tt ON tt.issue_id=d.issue_id GROUP BY d.root_id
),
first_done AS (
  SELECT issue_id,min(created_at) AS completed_at FROM activity_log
  WHERE action='status_changed' AND details->>'to'='done' GROUP BY issue_id
)
SELECT i.id,i.parent_issue_id,COALESCE(h.depth,0),i.number,i.title,i.status,i.priority,i.created_at,i.updated_at,fd.completed_at,
       w.id,w.name,w.slug,w.issue_prefix,a.id,COALESCE(a.name,''),
       COALESCE(ds.task_count,0),COALESCE(ds.tokens,0),COALESCE(ss.task_count,0),COALESCE(ss.tokens,0)
FROM issue i JOIN visible v ON v.id=i.id JOIN workspace w ON w.id=i.workspace_id
LEFT JOIN hierarchy h ON h.id=i.id LEFT JOIN agent a ON i.assignee_type='agent' AND a.id=i.assignee_id
LEFT JOIN direct_stats ds ON ds.issue_id=i.id LEFT JOIN subtree_stats ss ON ss.root_id=i.id LEFT JOIN first_done fd ON fd.issue_id=i.id
ORDER BY w.name,i.created_at,i.number`
	rows, err := h.DB.Query(r.Context(), query, search, workspaceID, status, ownerUserID, agentID, runtimeID, dateFrom, dateTo, taskDate, taskStatus, statusCategory)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list issues")
		return
	}
	defer rows.Close()
	issues := make([]map[string]any, 0)
	for rows.Next() {
		var id, parentID, workspace, agentID pgtype.UUID
		var depth int32
		var number int32
		var title, issueStatus, priority, workspaceName, slug, prefix, agentName string
		var createdAt, updatedAt, completedAt pgtype.Timestamptz
		var directTasks, directTokens, subtreeTasks, subtreeTokens int64
		if err := rows.Scan(&id, &parentID, &depth, &number, &title, &issueStatus, &priority, &createdAt, &updatedAt, &completedAt, &workspace, &workspaceName, &slug, &prefix, &agentID, &agentName, &directTasks, &directTokens, &subtreeTasks, &subtreeTokens); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read issues")
			return
		}
		issues = append(issues, map[string]any{"id": uuidToString(id), "parent_issue_id": uuidToPtr(parentID), "depth": depth, "number": number, "key": prefix + "-" + strconv.Itoa(int(number)), "title": title, "status": issueStatus, "priority": priority, "created_at": timestampToString(createdAt), "updated_at": timestampToString(updatedAt), "completed_at": timestampToPtr(completedAt), "workspace_id": uuidToString(workspace), "workspace_name": workspaceName, "workspace_slug": slug, "agent_id": uuidToPtr(agentID), "agent_name": agentName, "direct_task_count": directTasks, "direct_token_count": directTokens, "subtree_task_count": subtreeTasks, "subtree_token_count": subtreeTokens})
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read issues")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"issues": issues})
}

func (h *Handler) ListInstanceAdminWorkspaces(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	search, limit, offset := instanceAdminPage(r)
	userID := strings.TrimSpace(r.URL.Query().Get("user_id"))
	if userID != "" {
		if _, ok := parseUUIDOrBadRequest(w, userID, "user_id"); !ok {
			return
		}
	}
	sortBy := strings.TrimSpace(r.URL.Query().Get("sort_by"))
	if sortBy != "" && sortBy != "issues" && sortBy != "tokens" {
		writeError(w, http.StatusBadRequest, "sort_by must be issues or tokens")
		return
	}
	rows, err := h.Queries.ListInstanceWorkspaces(r.Context(), db.ListInstanceWorkspacesParams{Search: search, UserID: userID, SortBy: sortBy, PageLimit: limit, PageOffset: offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list workspaces")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": rows})
}

// UpdateInstanceWorkspaceDefaultVisible toggles the `default_visible` flag the
// admin issue surface uses to seed the workspace filter. Callable by either an
// instance administrator or the workspace's owner so a non-admin owner can
// still curate their own row in the admin workspace list.
func (h *Handler) UpdateInstanceWorkspaceDefaultVisible(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	idUUID, ok := parseUUIDOrBadRequest(w, id, "id")
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	userUUID, ok := parseUUIDOrBadRequest(w, userID, "user_id")
	if !ok {
		return
	}
	var req struct {
		DefaultVisible bool `json:"default_visible"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	isAdmin, err := h.Queries.IsInstanceAdmin(r.Context(), userUUID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify instance administrator")
		return
	}
	if !isAdmin {
		member, err := h.Queries.GetMemberByUserAndWorkspace(r.Context(), db.GetMemberByUserAndWorkspaceParams{UserID: userUUID, WorkspaceID: idUUID})
		if err != nil || member.Role != "owner" {
			writeError(w, http.StatusForbidden, "instance administrator or workspace owner required")
			return
		}
	}
	if err := h.Queries.SetWorkspaceDefaultVisible(r.Context(), db.SetWorkspaceDefaultVisibleParams{ID: idUUID, DefaultVisible: req.DefaultVisible}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update workspace default visibility")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": uuidToString(idUUID), "default_visible": req.DefaultVisible})
}

func (h *Handler) ListInstanceAdminAgents(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	search, limit, offset := instanceAdminPage(r)
	taskStatus := strings.TrimSpace(r.URL.Query().Get("task_status"))
	if taskStatus != "" && taskStatus != "running" {
		writeError(w, http.StatusBadRequest, "task_status must be running")
		return
	}
	rows, err := h.Queries.ListInstanceAgents(r.Context(), db.ListInstanceAgentsParams{Search: search, TaskStatus: taskStatus, PageLimit: limit, PageOffset: offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list agents")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": rows})
}

func (h *Handler) ListInstanceAdminRuntimes(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	search, limit, offset := instanceAdminPage(r)
	rows, err := h.Queries.ListInstanceRuntimes(r.Context(), db.ListInstanceRuntimesParams{Search: search, PageLimit: limit, PageOffset: offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list runtimes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runtimes": rows})
}

func (h *Handler) ListInstanceAdmins(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	rows, err := h.Queries.ListInstanceAdmins(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list instance administrators")
		return
	}
	admins := make([]instanceAdminRecord, 0, len(rows))
	for _, row := range rows {
		admins = append(admins, instanceAdminRecord{
			Email: row.Email, UserID: uuidToPtr(row.UserID), UserName: row.UserName,
			AvatarURL: textToPtr(row.AvatarUrl), Status: row.Status,
			CreatedAt: timestampToString(row.CreatedAt), ActivatedAt: timestampToPtr(row.ActivatedAt),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"admins": admins})
}

func (h *Handler) GrantInstanceAdmin(w http.ResponseWriter, r *http.Request) {
	actorID, ok := h.requireInstanceAdmin(w, r)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if !strings.Contains(email, "@") || len(email) > 320 {
		writeError(w, http.StatusBadRequest, "valid email is required")
		return
	}
	row, err := h.Queries.GrantInstanceAdmin(r.Context(), db.GrantInstanceAdminParams{Email: email, GrantedByUserID: actorID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to grant instance administrator")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"admin": instanceAdminRecord{Email: row.Email, UserID: uuidToPtr(row.UserID), Status: row.Status, CreatedAt: timestampToString(row.CreatedAt), ActivatedAt: timestampToPtr(row.ActivatedAt)},
	})
}

func (h *Handler) RevokeInstanceAdmin(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	email := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "email")))
	if email == "" {
		writeError(w, http.StatusBadRequest, "email is required")
		return
	}
	if _, err := h.Queries.RevokeInstanceAdmin(r.Context(), email); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "cannot remove the last active instance administrator")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to revoke instance administrator")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
