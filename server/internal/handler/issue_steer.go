package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/middleware"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

func (h *Handler) triggerIssueSteer(ctx context.Context, issue db.Issue, comment db.Comment, actorType string, triggers []commentAgentTrigger, text string) {
	message := "未插入：请明确指定一个可调用的 Agent，或回复该 Agent 的评论。"
	if actorType != "member" {
		message = "运行中插入仅接受用户指令。"
	}
	if actorType == "member" && len(triggers) == 1 && h.TxStarter != nil {
		tx, err := h.TxStarter.Begin(ctx)
		if err != nil {
			slog.Warn("begin issue steer", "error", err)
			return
		}
		defer tx.Rollback(ctx)
		input, notice, err := h.TaskService.PrepareIssueSteer(ctx, h.Queries.WithTx(tx), issue, triggers[0].Agent.ID, comment.ID, pgtype.UUID{}, text, "")
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			slog.Warn("prepare issue steer", "error", err)
			message = "未确认插入，请稍后检查执行记录；未创建新任务。"
		} else if input.ID.Valid {
			h.TaskService.PublishIssueSteer(ctx, input)
			return
		} else {
			message = notice
		}
	}
	receipt, err := h.Queries.CreateComment(ctx, db.CreateCommentParams{IssueID: issue.ID, WorkspaceID: issue.WorkspaceID, AuthorType: "system", AuthorID: comment.AuthorID, ParentID: comment.ID, Type: "comment", Content: message})
	if err == nil {
		h.publish(protocol.EventCommentCreated, uuidToString(issue.WorkspaceID), "system", uuidToString(comment.AuthorID), map[string]any{"comment": commentToResponse(receipt.Comment(), nil, nil), "issue_id": uuidToString(issue.ID)})
	}
}

func (h *Handler) ClaimIssueSteer(w http.ResponseWriter, r *http.Request) {
	task, _, ok := h.requireDaemonTaskAccessWithWorkspace(w, r, chi.URLParam(r, "taskId"))
	if !ok {
		return
	}
	if !h.requireIssueSteerRuntime(w, r, task) {
		return
	}
	inputID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "inputId"), "input id")
	if !ok {
		return
	}
	result, err := h.TaskService.ClaimIssueSteer(r.Context(), task.ID, inputID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to claim live input")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) FinishIssueSteer(w http.ResponseWriter, r *http.Request) {
	task, _, ok := h.requireDaemonTaskAccessWithWorkspace(w, r, chi.URLParam(r, "taskId"))
	if !ok {
		return
	}
	if !h.requireIssueSteerRuntime(w, r, task) {
		return
	}
	inputID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "inputId"), "input id")
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if json.NewDecoder(r.Body).Decode(&req) != nil || (req.Status != "delivered" && req.Status != "unknown" && req.Status != "unavailable") {
		writeError(w, http.StatusBadRequest, "invalid live input status")
		return
	}
	if err := h.TaskService.FinishIssueSteer(r.Context(), task.ID, inputID, req.Status); err != nil {
		writeError(w, http.StatusConflict, "live input is not claimed by this task")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": req.Status})
}

func (h *Handler) requireIssueSteerRuntime(w http.ResponseWriter, r *http.Request, task db.AgentTaskQueue) bool {
	runtime, ok := h.requireDaemonRuntimeAccess(w, r, uuidToString(task.RuntimeID))
	if !ok {
		return false
	}
	if daemonID := middleware.DaemonIDFromContext(r.Context()); daemonID != "" && daemonID != runtime.DaemonID.String {
		writeError(w, http.StatusForbidden, "runtime belongs to another daemon")
		return false
	}
	return true
}
