package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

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
	writeJSON(w, http.StatusOK, map[string]any{"counts": counts, "trend": points})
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
	search, limit, offset := instanceAdminPage(r)
	rows, err := h.Queries.ListInstanceIssues(r.Context(), db.ListInstanceIssuesParams{Search: search, PageLimit: limit, PageOffset: offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list issues")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"issues": rows})
}

func (h *Handler) ListInstanceAdminWorkspaces(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	search, limit, offset := instanceAdminPage(r)
	rows, err := h.Queries.ListInstanceWorkspaces(r.Context(), db.ListInstanceWorkspacesParams{Search: search, PageLimit: limit, PageOffset: offset})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list workspaces")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": rows})
}

func (h *Handler) ListInstanceAdminAgents(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireInstanceAdmin(w, r); !ok {
		return
	}
	search, limit, offset := instanceAdminPage(r)
	rows, err := h.Queries.ListInstanceAgents(r.Context(), db.ListInstanceAgentsParams{Search: search, PageLimit: limit, PageOffset: offset})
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
