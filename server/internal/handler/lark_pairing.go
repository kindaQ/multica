package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/lark"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// Pairing administration requires the owner's authenticated client, never a task token.
func pairingOwner(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	if r.Header.Get("X-Actor-Source") == "task_token" || r.Header.Get("X-Agent-ID") != "" {
		writeError(w, http.StatusForbidden, "Pairing must be approved by the bot owner using a personal login")
		return pgtype.UUID{}, false
	}
	user, ok := requireUserID(w, r)
	if !ok {
		return pgtype.UUID{}, false
	}
	return parseUUIDOrBadRequest(w, user, "user_id")
}

func (h *Handler) ListFeishuPairings(w http.ResponseWriter, r *http.Request) {
	owner, ok := pairingOwner(w, r)
	if !ok {
		return
	}
	rows, err := h.Queries.ListOwnedFeishuPairings(r.Context(), owner)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list pairing requests")
		return
	}
	if rows == nil {
		rows = []db.FeishuPairing{}
	}
	writeJSON(w, http.StatusOK, rows)
}

func (h *Handler) ApproveFeishuPairing(w http.ResponseWriter, r *http.Request) {
	owner, ok := pairingOwner(w, r)
	if !ok {
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body")
		return
	}
	req.Code = strings.ToUpper(strings.TrimSpace(req.Code))
	if len(req.Code) != 8 {
		writeError(w, http.StatusBadRequest, "Pairing code must contain 8 characters")
		return
	}
	row, err := h.Queries.ApproveFeishuPairing(r.Context(), db.ApproveFeishuPairingParams{Code: req.Code, OwnerUserID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		// Repeating approval is safe and does not send another confirmation.
		row, err = h.Queries.GetOwnedFeishuPairingByCode(r.Context(), db.GetOwnedFeishuPairingByCodeParams{Code: req.Code, OwnerUserID: owner})
		if err == nil && row.Status == "approved" {
			writeJSON(w, http.StatusOK, map[string]any{"pairing": row, "already_approved": true})
			return
		}
		if err == nil || errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "Pairing code expired, revoked, or does not belong to your bot")
			return
		}
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to approve pairing")
		return
	}
	notified := h.notifyFeishuPairingApproved(r, row)
	writeJSON(w, http.StatusOK, map[string]any{"pairing": row, "notification_sent": notified})
}

func (h *Handler) RevokeFeishuPairing(w http.ResponseWriter, r *http.Request) {
	owner, ok := pairingOwner(w, r)
	if !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "id")
	if !ok {
		return
	}
	row, err := h.Queries.RevokeFeishuPairing(r.Context(), db.RevokeFeishuPairingParams{ID: id, OwnerUserID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Pairing not found for your bot")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to revoke pairing")
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *Handler) notifyFeishuPairingApproved(r *http.Request, row db.FeishuPairing) bool {
	if h.LarkAPIClient == nil || h.LarkInstallations == nil {
		return false
	}
	inst, err := lark.NewChannelStore(h.Queries).GetLarkInstallation(r.Context(), row.InstallationID)
	if err != nil || inst.Status != "active" || inst.InstallerUserID != row.OwnerUserID || inst.AppID != row.AppID {
		return false
	}
	secret, err := h.LarkInstallations.DecryptAppSecret(inst)
	if err != nil {
		return false
	}
	err = h.LarkAPIClient.SendBindingPromptCard(r.Context(), lark.BindingPromptParams{
		InstallationID: lark.InstallationCredentials{AppID: inst.AppID, AppSecret: secret, Region: lark.RegionOrDefault(inst.Region), TenantKey: inst.TenantKey.String},
		OpenID:         lark.OpenID(row.ChannelUserID), Approved: true,
	})
	if err != nil {
		slog.Warn("Feishu pairing approved; confirmation failed", "installation_id", uuidToString(row.InstallationID), "error", err)
	}
	return err == nil
}
