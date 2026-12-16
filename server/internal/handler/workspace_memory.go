package handler

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/multica-ai/multica/server/internal/service"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

// Settings changes and memory dispatch share the workspace lock.
func (h *Handler) updateWorkspaceMemorySettings(ctx context.Context, params db.UpdateWorkspaceParams) (db.Workspace, error) {
	tx, err := h.TxStarter.Begin(ctx)
	if err != nil {
		return db.Workspace{}, err
	}
	defer tx.Rollback(ctx)
	q := h.Queries.WithTx(tx)
	before, err := q.MemoryWorkspaceLock(ctx, params.ID)
	if err != nil {
		return db.Workspace{}, err
	}
	ws, err := q.UpdateWorkspace(ctx, params)
	if err != nil {
		return ws, err
	}
	if projectmemory.AutomaticEnabled(before.Settings) != projectmemory.AutomaticEnabled(ws.Settings) {
		if err = q.ResetAutomaticMemoryStart(ctx, ws.ID); err != nil {
			return ws, err
		}
	}
	var cancelled []db.AgentTaskQueue
	if !projectmemory.AutomaticEnabled(ws.Settings) {
		cancelled, err = q.CancelWorkspaceMemoryTasks(ctx, db.CancelWorkspaceMemoryTasksParams{WorkspaceID: ws.ID})
		if err == nil {
			err = service.SettleTerminalTaskState(ctx, q, cancelled...)
		}
		if err == nil {
			err = q.CancelAutomaticMemoryJobs(ctx, ws.ID)
		}
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err == nil && len(cancelled) > 0 {
		h.TaskService.BroadcastCancelledTasks(ctx, uuidToString(ws.ID), cancelled)
	}
	return ws, err
}

func (h *Handler) ClearWorkspaceMemories(w http.ResponseWriter, r *http.Request) {
	member, ok := h.requireWorkspaceMember(w, r, chi.URLParam(r, "id"), "workspace not found")
	if !ok {
		return
	}
	if isMachineCredentialActor(r) || !roleAllowed(member.Role, "owner", "admin") {
		writeError(w, http.StatusForbidden, "workspace administrator required")
		return
	}
	ctx := r.Context()
	tx, err := h.TxStarter.Begin(ctx)
	if err != nil {
		writeError(w, 500, "failed to begin memory cleanup")
		return
	}
	defer tx.Rollback(ctx)
	q := h.Queries.WithTx(tx)
	if _, err = q.MemoryWorkspaceLock(ctx, member.WorkspaceID); err != nil {
		writeError(w, 500, "failed to lock workspace")
		return
	}
	cancelled, err := q.CancelWorkspaceMemoryTasks(ctx, db.CancelWorkspaceMemoryTasksParams{WorkspaceID: member.WorkspaceID, IncludeManual: true})
	if err == nil {
		err = service.SettleTerminalTaskState(ctx, q, cancelled...)
	}
	if err == nil {
		err = q.ResetAutomaticMemoryStart(ctx, member.WorkspaceID)
	}
	if err == nil {
		err = q.DeleteWorkspaceMemoryData(ctx, member.WorkspaceID)
	}
	if err == nil {
		err = q.BumpWorkspaceMemoryRevisions(ctx, member.WorkspaceID)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		writeError(w, 500, "failed to clear workspace memories")
		return
	}
	h.TaskService.BroadcastCancelledTasks(ctx, uuidToString(member.WorkspaceID), cancelled)
	w.WriteHeader(http.StatusNoContent)
}
