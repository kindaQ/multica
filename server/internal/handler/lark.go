package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/lark"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

// LarkInstallationResponse is the wire shape for an installation row.
// `app_secret_encrypted` is INTENTIONALLY absent — the encrypted blob
// is server-internal and there is no product reason to expose it (the
// only consumer that needs the plaintext is the WS hub, which calls
// InstallationService.DecryptAppSecret server-side). Likewise, the WS
// lease columns are omitted; they are runtime state, not API surface.
type LarkInstallationResponse struct {
	ID              string  `json:"id"`
	WorkspaceID     string  `json:"workspace_id"`
	AgentID         string  `json:"agent_id,omitempty"`
	TargetType      string  `json:"target_type"`
	TargetID        string  `json:"target_id"`
	TargetName      string  `json:"target_name,omitempty"`
	CurrentLeaderID string  `json:"current_leader_id,omitempty"`
	AppID           string  `json:"app_id"`
	TenantKey       *string `json:"tenant_key,omitempty"`
	BotOpenID       string  `json:"bot_open_id"`
	InstallerUserID string  `json:"installer_user_id"`
	Status          string  `json:"status"`
	// Region is the Lark cloud this installation lives on: "feishu"
	// (mainland) or "lark" (international). The UI uses it to render a
	// badge and to build the correct "Manage in Lark" dev-console host.
	Region      string `json:"region"`
	InstalledAt string `json:"installed_at"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func larkInstallationToResponse(row lark.Installation) LarkInstallationResponse {
	resp := LarkInstallationResponse{
		ID:              uuidToString(row.ID),
		WorkspaceID:     uuidToString(row.WorkspaceID),
		AgentID:         uuidToString(row.AgentID),
		TargetType:      row.TargetType,
		TargetID:        uuidToString(row.TargetID),
		AppID:           row.AppID,
		BotOpenID:       row.BotOpenID,
		InstallerUserID: uuidToString(row.InstallerUserID),
		Status:          row.Status,
		Region:          row.Region,
		InstalledAt:     row.InstalledAt.Time.UTC().Format(time.RFC3339),
		CreatedAt:       row.CreatedAt.Time.UTC().Format(time.RFC3339),
		UpdatedAt:       row.UpdatedAt.Time.UTC().Format(time.RFC3339),
	}
	if row.TenantKey.Valid {
		tk := row.TenantKey.String
		resp.TenantKey = &tk
	}
	return resp
}

// ListLarkInstallations (GET /api/workspaces/{id}/lark/installations)
// is member-visible — the Integrations tab should not render blank
// for non-admins. Unlike the GitHub list, we do not strip any field
// here because no API surface column doubles as a management handle:
// revocation goes by the UUID id, which is meaningless without the
// admin route's authorization, so exposing it is harmless.
//
// Response fields:
//   - configured: at-rest encryption key is set (`LarkInstallations
//     != nil`). When false, no install flow can succeed at all; the
//     UI hides the tab.
//   - install_supported: the device-flow install path is wired
//     end-to-end: a RegistrationService exists (deployment supplied
//     MULTICA_LARK_SECRET_KEY) AND the APIClient.IsConfigured signal
//     is true (the real Lark HTTP client is in place — the stub
//     cannot complete the post-poll GetBotInfo call). When false,
//     the agent-detail "Bind" button stays hidden and the Settings
//     tab surfaces a "coming soon" notice; already-installed bots
//     still appear and remain manageable.
func (h *Handler) ListLarkInstallations(w http.ResponseWriter, r *http.Request) {
	if h.LarkInstallations == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"installations":     []LarkInstallationResponse{},
			"configured":        false,
			"install_supported": false,
		})
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "workspace id")
	if !ok {
		return
	}
	rows, err := h.LarkInstallations.ListByWorkspace(r.Context(), wsUUID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list lark installations")
		return
	}
	out := make([]LarkInstallationResponse, 0, len(rows))
	for _, row := range rows {
		item := larkInstallationToResponse(row)
		if row.TargetType == string(lark.InstallationTargetSquad) {
			if squad, loadErr := h.Queries.GetSquadInWorkspace(r.Context(), db.GetSquadInWorkspaceParams{ID: row.TargetID, WorkspaceID: wsUUID}); loadErr == nil {
				item.TargetName = squad.Name
				item.CurrentLeaderID = uuidToString(squad.LeaderID)
			}
		} else if row.AgentID.Valid {
			if agent, loadErr := h.Queries.GetAgentInWorkspace(r.Context(), db.GetAgentInWorkspaceParams{ID: row.AgentID, WorkspaceID: wsUUID}); loadErr == nil {
				item.TargetName = agent.Name
			}
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"installations":     out,
		"configured":        true,
		"install_supported": h.LarkRegistration != nil && h.LarkAPIClient != nil && h.LarkAPIClient.IsConfigured(),
	})
}

// RevokeLarkInstallation (DELETE /api/workspaces/{id}/lark/installations/{installationId})
// flips status to 'revoked' so the WS hub drops the connection on its
// next sweep. The row itself is preserved for audit; a re-install via
// the device-flow path flips status back to 'active' atomically.
//
// Membership is checked at the router; the per-agent authorization
// (canManageAgent: the bound agent's owner OR a workspace owner/admin)
// is enforced here, symmetric with BeginLarkInstall so an agent owner
// can unbind the bot they bound (MUL-4213). When the bound agent has
// been hard-deleted the installation is an orphan (the active-connection
// query skips it and disconnecting it is the documented cleanup path);
// revoke then falls back to workspace owner/admin only, so the cleanup
// entry point keeps working without handing a plain member orphan-row
// rights.
func (h *Handler) RevokeLarkInstallation(w http.ResponseWriter, r *http.Request) {
	if h.LarkInstallations == nil {
		writeFeatureDisabled(w, "lark_not_configured", "lark integration not configured")
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "workspace id")
	if !ok {
		return
	}
	instUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "installationId"), "installation id")
	if !ok {
		return
	}
	// Workspace-scoped lookup ensures one workspace cannot revoke
	// another's installation by guessing the UUID.
	inst, err := h.LarkInstallations.GetInWorkspace(r.Context(), instUUID, wsUUID)
	if err != nil {
		if errors.Is(err, lark.ErrInstallationNotFound) {
			writeError(w, http.StatusNotFound, "lark installation not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load installation")
		return
	}
	// Authorize against the bound agent. Normally its owner or a workspace
	// owner/admin may revoke (canManageAgent writes the 403/404 itself).
	// If the agent has been hard-deleted the installation is an orphan, so
	// fall back to workspace owner/admin-only cleanup instead of 404-ing
	// the disconnect entry point (see ListByWorkspace vs the orphan-
	// filtered active list). No FK/cascade: the missing agent is handled
	// in the application layer.
	switch lark.InstallationTargetType(inst.TargetType) {
	case lark.InstallationTargetSquad:
		squad, squadErr := h.Queries.GetSquadInWorkspace(r.Context(), db.GetSquadInWorkspaceParams{
			ID:          inst.TargetID,
			WorkspaceID: wsUUID,
		})
		if squadErr != nil {
			if _, ok := h.requireWorkspaceRole(w, r, uuidToString(wsUUID), "lark installation not found", "owner", "admin"); !ok {
				return
			}
		} else {
			member, memberErr := h.getWorkspaceMember(r.Context(), userID, uuidToString(wsUUID))
			if memberErr != nil || !canManageSquad(member, squad) {
				writeError(w, http.StatusForbidden, "not allowed to manage this squad")
				return
			}
		}
	default:
		agent, agentErr := h.Queries.GetAgentInWorkspace(r.Context(), db.GetAgentInWorkspaceParams{
			ID:          inst.AgentID,
			WorkspaceID: wsUUID,
		})
		if agentErr != nil {
			if _, ok := h.requireWorkspaceRole(w, r, uuidToString(wsUUID), "lark installation not found", "owner", "admin"); !ok {
				return
			}
		} else if !h.canManageAgent(w, r, agent) {
			return
		}
	}
	if err := h.LarkInstallations.Revoke(r.Context(), instUUID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to revoke installation")
		return
	}
	h.publish(protocol.EventLarkInstallationRevoked, uuidToString(wsUUID), "user", userID, map[string]any{
		"id": uuidToString(instUUID),
	})
	w.WriteHeader(http.StatusNoContent)
}

type retargetLarkInstallationToSquadRequest struct {
	SquadID string `json:"squad_id"`
}

// RetargetLarkInstallationToSquad reuses the current leader's active Bot as
// the squad Bot. It avoids a second PersonalAgent registration while keeping
// the durable routing owner squad-scoped.
func (h *Handler) RetargetLarkInstallationToSquad(w http.ResponseWriter, r *http.Request) {
	if h.LarkInstallations == nil {
		writeError(w, http.StatusServiceUnavailable, "lark integration not configured")
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "workspace id")
	if !ok {
		return
	}
	instUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "installationId"), "installation id")
	if !ok {
		return
	}
	var body retargetLarkInstallationToSquadRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	squadUUID, ok := parseUUIDOrBadRequest(w, body.SquadID, "squad_id")
	if !ok {
		return
	}
	squad, err := h.Queries.GetSquadInWorkspace(r.Context(), db.GetSquadInWorkspaceParams{
		ID: squadUUID, WorkspaceID: wsUUID,
	})
	if err != nil || squad.ArchivedAt.Valid {
		writeError(w, http.StatusNotFound, "squad not found in this workspace")
		return
	}
	member, err := h.getWorkspaceMember(r.Context(), userID, uuidToString(wsUUID))
	if err != nil || !canManageSquad(member, squad) {
		writeError(w, http.StatusForbidden, "not allowed to manage this squad")
		return
	}
	inst, err := h.LarkInstallations.GetInWorkspace(r.Context(), instUUID, wsUUID)
	if err != nil || inst.Status != string(lark.InstallationActive) ||
		lark.InstallationTargetType(inst.TargetType) != lark.InstallationTargetAgent ||
		!inst.AgentID.Valid || inst.AgentID.Bytes != squad.LeaderID.Bytes {
		writeError(w, http.StatusConflict, "installation is not the current leader's active Bot")
		return
	}
	leader, err := h.Queries.GetAgentInWorkspace(r.Context(), db.GetAgentInWorkspaceParams{
		ID: squad.LeaderID, WorkspaceID: wsUUID,
	})
	if err != nil {
		writeError(w, http.StatusNotFound, "squad leader not found")
		return
	}
	if !h.canManageAgent(w, r, leader) {
		return
	}
	updated, err := h.LarkInstallations.RetargetToSquad(
		r.Context(), instUUID, wsUUID, squadUUID, squad.LeaderID,
	)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "this squad already has a Feishu Bot")
			return
		}
		writeError(w, http.StatusConflict, "could not use the leader Bot for this squad")
		return
	}
	h.publish(protocol.EventLarkInstallationCreated, uuidToString(wsUUID), "user", userID, map[string]any{
		"id": uuidToString(updated.ID),
	})
	w.WriteHeader(http.StatusNoContent)
}

// RedeemLarkBindingTokenRequest carries the raw token the user
// clicked through from the Bot's "you need to bind" reply card.
type RedeemLarkBindingTokenRequest struct {
	Token string `json:"token"`
}

// RedeemLarkBindingTokenResponse is the post-redemption shape. We
// echo the workspace/installation/open_id so the frontend can render
// "you are now bound to <workspace> via <agent>" without a second
// fetch.
type RedeemLarkBindingTokenResponse struct {
	WorkspaceID    string `json:"workspace_id"`
	InstallationID string `json:"installation_id"`
	LarkOpenID     string `json:"lark_open_id"`
}

// RedeemLarkBindingToken (POST /api/lark/binding/redeem) is the only
// path that writes a lark_user_binding row from user-driven action.
// The redeemer's identity is taken from the session, not the token,
// so a stolen token cannot bind a Lark open_id to an attacker's
// Multica account. The token only proves "this open_id requested
// binding" — combining it with the logged-in user is what creates
// the (open_id ↔ user) mapping.
//
// Consume + bind happen inside a single DB transaction (see
// lark.BindingTokenService.RedeemAndBind). The three failure modes
// each map to a distinct status code so the frontend can render the
// appropriate copy without a separate probe:
//   - 410 Gone:       token unknown / consumed / expired
//   - 409 Conflict:   open_id is already bound to a different user
//   - 403 Forbidden:  redeemer is not a workspace member
func (h *Handler) RedeemLarkBindingToken(w http.ResponseWriter, r *http.Request) {
	if h.LarkBindingTokens == nil {
		writeFeatureDisabled(w, "lark_not_configured", "lark integration not configured")
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	var req RedeemLarkBindingTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}
	userUUID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}

	redeemed, err := h.LarkBindingTokens.RedeemAndBind(r.Context(), req.Token, userUUID)
	if err != nil {
		switch {
		case errors.Is(err, lark.ErrBindingTokenInvalid):
			writeError(w, http.StatusGone, "binding token invalid or expired")
		case errors.Is(err, lark.ErrBindingAlreadyAssigned):
			writeError(w, http.StatusConflict, "this Lark account is already bound to a different Multica user")
		case errors.Is(err, lark.ErrBindingNotWorkspaceMember):
			writeError(w, http.StatusForbidden, "binding refused (are you a workspace member?)")
		default:
			writeError(w, http.StatusInternalServerError, "failed to redeem token")
		}
		return
	}

	writeJSON(w, http.StatusOK, RedeemLarkBindingTokenResponse{
		WorkspaceID:    uuidToString(redeemed.WorkspaceID),
		InstallationID: uuidToString(redeemed.InstallationID),
		LarkOpenID:     string(redeemed.LarkOpenID),
	})
}

// BeginLarkInstallResponse is the payload the QR-code dialog consumes.
// The frontend renders `qr_code_url` as a QR image (and as a tap-to-
// open link fallback) and starts polling
// /lark/install/{session_id}/status at the supplied cadence.
type BeginLarkInstallResponse struct {
	SessionID           string `json:"session_id"`
	QRCodeURL           string `json:"qr_code_url"`
	ExpiresInSeconds    int    `json:"expires_in_seconds"`
	PollIntervalSeconds int    `json:"poll_interval_seconds"`
}

// BeginLarkInstall (POST /api/workspaces/{id}/lark/install/begin)
// opens a new device-flow registration session against Lark. The router
// only requires workspace membership; this handler authorizes per-agent
// via canManageAgent (the agent's owner OR a workspace owner/admin), so
// an agent owner can bind their own agent's Bot without being a
// workspace admin (MUL-4213). The agent_id query param picks which
// Multica Agent the new Bot will be bound to; the agent must belong to
// this workspace (RegistrationService re-checks that defense-in-depth).
//
// Returns 503 when the integration is not wired (no at-rest key, no
// HTTP client, no RegistrationService); the UI hides the bind button
// in that case so this should not be reached through the normal flow.
func (h *Handler) BeginLarkInstall(w http.ResponseWriter, r *http.Request) {
	if h.LarkRegistration == nil {
		writeFeatureDisabled(w, "lark_not_configured", "lark install not configured")
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "workspace id")
	if !ok {
		return
	}
	targetType := lark.InstallationTargetType(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("target_type"))))
	if targetType == "" {
		targetType = lark.InstallationTargetAgent
	}
	targetIDStr := strings.TrimSpace(r.URL.Query().Get("target_id"))
	if targetIDStr == "" && targetType == lark.InstallationTargetAgent {
		targetIDStr = strings.TrimSpace(r.URL.Query().Get("agent_id"))
	}
	if targetIDStr == "" {
		writeError(w, http.StatusBadRequest, "target_id is required")
		return
	}
	targetUUID, ok := parseUUIDOrBadRequest(w, targetIDStr, "target_id")
	if !ok {
		return
	}
	// region is the cloud the user explicitly chose to bind against —
	// "feishu" (mainland, accounts.feishu.cn) or "lark" (international,
	// accounts.larksuite.com). The frontend now exposes two CTAs ("Bind
	// to Feishu" / "Bind to Lark") so the QR is rendered against the
	// right cloud up front rather than relying on the mid-poll
	// tenant-brand auto-switch from a Feishu-first begin. We accept
	// "feishu", "lark", and the empty string (for back-compat with
	// callers that pre-date the split CTA, which RegionOrDefault inside
	// the service maps to Feishu); any other value is a 400 — the
	// service would normalize an unknown value to Feishu silently and
	// that would mask a frontend regression where a typo'd region
	// landed users on the wrong cloud without telling them.
	regionParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("region")))
	switch regionParam {
	case "", "feishu", "lark":
		// ok — empty defaults to feishu downstream.
	default:
		writeError(w, http.StatusBadRequest, "region must be 'feishu' or 'lark'")
		return
	}
	// Ownership pre-check at the HTTP boundary so a malformed
	// agent_id surfaces 404 here (not an opaque service error from
	// inside the service's own re-check).
	var agentUUID pgtype.UUID
	switch targetType {
	case lark.InstallationTargetAgent:
		agent, err := h.Queries.GetAgentInWorkspace(r.Context(), db.GetAgentInWorkspaceParams{
			ID:          targetUUID,
			WorkspaceID: wsUUID,
		})
		if err != nil {
			writeError(w, http.StatusNotFound, "agent not found in this workspace")
			return
		}
		if !h.canManageAgent(w, r, agent) {
			return
		}
		agentUUID = targetUUID
	case lark.InstallationTargetSquad:
		squad, err := h.Queries.GetSquadInWorkspace(r.Context(), db.GetSquadInWorkspaceParams{
			ID:          targetUUID,
			WorkspaceID: wsUUID,
		})
		if err != nil || squad.ArchivedAt.Valid {
			writeError(w, http.StatusNotFound, "squad not found in this workspace")
			return
		}
		member, err := h.getWorkspaceMember(r.Context(), userID, uuidToString(wsUUID))
		if err != nil || !canManageSquad(member, squad) {
			writeError(w, http.StatusForbidden, "not allowed to manage this squad")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "target_type must be 'agent' or 'squad'")
		return
	}
	initiatorUUID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}

	res, err := h.LarkRegistration.BeginInstall(r.Context(), lark.BeginInstallParams{
		WorkspaceID: wsUUID,
		AgentID:     agentUUID,
		TargetType:  targetType,
		TargetID:    targetUUID,
		InitiatorID: initiatorUUID,
		Region:      lark.Region(regionParam),
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "failed to start install: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, BeginLarkInstallResponse{
		SessionID:           res.SessionID,
		QRCodeURL:           res.QRCodeURL,
		ExpiresInSeconds:    res.ExpiresInSeconds,
		PollIntervalSeconds: res.PollIntervalSeconds,
	})
}

// LarkInstallStatusResponse is the polling payload. `status` is one
// of "pending" | "success" | "error"; on success `installation_id`
// is populated, on error `error_reason` is a stable code (see
// lark.RegistrationReason*).
type LarkInstallStatusResponse struct {
	Status         string `json:"status"`
	InstallationID string `json:"installation_id,omitempty"`
	ErrorReason    string `json:"error_reason,omitempty"`
	ErrorMessage   string `json:"error_message,omitempty"`
}

// GetLarkInstallStatus (GET /api/workspaces/{id}/lark/install/{sessionId}/status)
// returns the current state of an in-flight install session. The router
// only requires workspace membership; this handler scopes the read to
// the session's initiator OR a workspace owner/admin, so a member who
// began an install (as its agent's owner) can poll their own session
// without exposing it to unrelated members (MUL-4213). Unknown /
// cross-workspace / GC'd sessions — and sessions the caller may not read
// — return 404, which the frontend treats as "session lost, please
// restart".
//
// On success this handler does NOT clean up the session — the
// frontend may poll once more after the dialog closes to confirm
// before the in-process GC sweep retires the entry; reading is
// idempotent.
func (h *Handler) GetLarkInstallStatus(w http.ResponseWriter, r *http.Request) {
	if h.LarkRegistration == nil {
		writeFeatureDisabled(w, "lark_not_configured", "lark install not configured")
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "workspace id")
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(chi.URLParam(r, "sessionId"))
	if sessionID == "" {
		writeError(w, http.StatusBadRequest, "session id is required")
		return
	}
	state, err := h.LarkRegistration.GetSession(r.Context(), wsUUID, sessionID)
	if err != nil {
		if errors.Is(err, lark.ErrRegistrationSessionNotFound) {
			writeError(w, http.StatusNotFound, "install session not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load install session")
		return
	}
	// Only the initiator or a workspace owner/admin may read the
	// session. The session id is handed back only to the initiator, so
	// treating anyone else as "session lost" (404, no existence leak) is
	// consistent with the cross-workspace case above.
	if uuidToString(state.InitiatorID) != userID {
		member, mErr := h.getWorkspaceMember(r.Context(), userID, uuidToString(wsUUID))
		if mErr != nil || !roleAllowed(member.Role, "owner", "admin") {
			writeError(w, http.StatusNotFound, "install session not found")
			return
		}
	}
	resp := LarkInstallStatusResponse{
		Status:       string(state.Status),
		ErrorReason:  state.ErrorReason,
		ErrorMessage: state.ErrorMessage,
	}
	if state.InstallationID.Valid {
		resp.InstallationID = uuidToString(state.InstallationID)
		// The lark_installation:created event is published by the
		// RegistrationService at the row-commit point (see
		// registration_service.go finishSuccess), not here — that keeps
		// the connection-badge refresh independent of whether any browser
		// polls this status endpoint to success.
	}
	writeJSON(w, http.StatusOK, resp)
}

type createLarkDeliveryRequest struct {
	Event          string          `json:"event,omitempty"`
	InstallationID string          `json:"installation_id"`
	IssueID        string          `json:"issue_id,omitempty"`
	ParentID       string          `json:"parent_id,omitempty"`
	CommentID      string          `json:"comment_id,omitempty"`
	Content        string          `json:"content"`
	Post           json.RawMessage `json:"post,omitempty"`
	IdempotencyKey string          `json:"idempotency_key"`
	ReplyPolicy    string          `json:"reply_policy,omitempty"`
}

// CreateLarkDelivery is intentionally agent-authenticated: resolveActor only
// accepts a task-token identity or a verified X-Agent-ID/X-Task-ID pair. The
// service then applies the workspace and squad boundary again before sending.
func (h *Handler) CreateLarkDelivery(w http.ResponseWriter, r *http.Request) {
	if h.LarkDelivery == nil {
		writeError(w, http.StatusServiceUnavailable, "lark delivery not configured")
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	workspaceID := chi.URLParam(r, "id")
	workspaceUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	actorType, actorID := h.resolveActor(r, userID, workspaceID)
	if actorType != "agent" {
		writeError(w, http.StatusForbidden, "only an authenticated agent task can push a Feishu message")
		return
	}
	agentID := parseUUID(actorID)
	if !agentID.Valid {
		writeError(w, http.StatusBadRequest, "invalid agent id")
		return
	}
	var body createLarkDeliveryRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var installationID pgtype.UUID
	if strings.TrimSpace(body.InstallationID) != "" {
		installationID, ok = parseUUIDOrBadRequest(w, body.InstallationID, "installation id")
		if !ok {
			return
		}
	}
	var issueID pgtype.UUID
	if strings.TrimSpace(body.IssueID) != "" {
		issueID, ok = parseUUIDOrBadRequest(w, body.IssueID, "issue id")
		if !ok {
			return
		}
	}
	var sourceTaskID, parentCommentID, commentID pgtype.UUID
	task, found := h.taskFromRequestHeader(r)
	if !issueID.Valid && found {
		// The push named no issue. The task it ran under still knows: an issue
		// task carries the issue, and a chat task that opened an issue is
		// recorded as that issue's origin. Without this the push is filed as a
		// plain chat message and lands in the owner's main window instead of
		// the issue's topic.
		issueID = lark.IssueForPush(r.Context(), h.Queries, workspaceUUID, task)
	}
	if issueID.Valid && found {
		sourceTaskID, parentCommentID = proactiveCommentLineage(task, issueID, agentID)
	}
	if strings.TrimSpace(body.CommentID) != "" {
		commentID, ok = parseUUIDOrBadRequest(w, body.CommentID, "comment id")
		if !ok {
			return
		}
		if !sourceTaskID.Valid || body.ParentID != "" {
			writeError(w, http.StatusBadRequest, "comment_id requires the current task's issue and excludes parent_id")
			return
		}
		parentCommentID = pgtype.UUID{}
	}
	if strings.TrimSpace(body.ParentID) != "" {
		parentCommentID, ok = parseUUIDOrBadRequest(w, body.ParentID, "parent id")
		if !ok {
			return
		}
		if !issueID.Valid || !sourceTaskID.Valid {
			writeError(w, http.StatusBadRequest, "parent_id requires the current task's issue")
			return
		}
		parent, err := h.Queries.GetCommentInWorkspace(r.Context(), db.GetCommentInWorkspaceParams{ID: parentCommentID, WorkspaceID: workspaceUUID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "failed to validate reply source")
			return
		}
		if errors.Is(err, pgx.ErrNoRows) || parent.IssueID != issueID {
			writeError(w, http.StatusBadRequest, "parent comment does not belong to this issue")
			return
		}
		if !taskCoversReplyParent(task, parentCommentID) {
			allowed, err := h.Queries.TaskCanReplyToLiveInput(r.Context(), db.TaskCanReplyToLiveInputParams{TaskID: sourceTaskID, CommentID: parentCommentID})
			if err != nil {
				writeError(w, http.StatusInternalServerError, "failed to validate reply source")
				return
			}
			if !allowed {
				writeError(w, http.StatusConflict, "parent_id is not a comment this task may reply under")
				return
			}
		}
	}
	result, err := h.LarkDelivery.Push(r.Context(), lark.ProactivePushParams{
		WorkspaceID: workspaceUUID, InstallationID: installationID, AgentID: agentID,
		IssueID: issueID, SourceTaskID: sourceTaskID, ParentCommentID: parentCommentID, CommentID: commentID,
		Content: body.Content, Post: body.Post, IdempotencyKey: body.IdempotencyKey,
		ReplyPolicy: body.ReplyPolicy, Event: body.Event,
	})
	if err != nil {
		slog.Warn("lark proactive delivery rejected", "workspace_id", workspaceID, "agent_id", actorID, "error", err)
		if errors.Is(err, lark.ErrNotificationDeliveryFailed) {
			writeError(w, http.StatusBadGateway, "Feishu delivery is unconfirmed; retry the same request")
			return
		}
		if errors.Is(err, lark.ErrNoAccessibleInstallation) || errors.Is(err, lark.ErrAmbiguousInstallations) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if errors.Is(err, lark.ErrInternalIssueComment) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "Feishu delivery was rejected by workspace or squad policy")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"installation_id": uuidToString(result.InstallationID),
		"delivery_id":     uuidToString(result.DeliveryID), "message_id": result.MessageID,
		"duplicate": result.Duplicate,
	})
}

func proactiveCommentLineage(task db.AgentTaskQueue, issueID, agentID pgtype.UUID) (pgtype.UUID, pgtype.UUID) {
	if !task.IssueID.Valid || task.IssueID != issueID || task.AgentID != agentID {
		return pgtype.UUID{}, pgtype.UUID{}
	}
	return task.ID, task.TriggerCommentID
}
