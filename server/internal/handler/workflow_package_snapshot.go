package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/multica-ai/multica/server/internal/issuestatus"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

var workflowPackageColorPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// WorkflowPackageSnapshot is a complete, server-side workflow configuration
// version: role instructions, Skill bodies and supporting files, plus the
// workflow steps and status catalog that define the board columns.
type WorkflowPackageSnapshot struct {
	Version       string          `json:"version"`
	Description   string          `json:"description"`
	Ref           string          `json:"ref"`
	Commit        string          `json:"commit"`
	SyncedAt      *string         `json:"synced_at,omitempty"`
	Agents        json.RawMessage `json:"agents"`
	Skills        json.RawMessage `json:"skills"`
	WorkflowSteps json.RawMessage `json:"workflow_steps"`
	Statuses      json.RawMessage `json:"statuses"`
}

type workflowPackageSummary struct {
	Version          string  `json:"version"`
	Description      string  `json:"description"`
	Ref              string  `json:"ref"`
	Commit           string  `json:"commit"`
	SyncedAt         *string `json:"synced_at,omitempty"`
	Active           bool    `json:"active"`
	Shared           bool    `json:"shared"`
	Hidden           bool    `json:"hidden"`
	OwnerWorkspaceID string  `json:"owner_workspace_id"`
	CreatedAt        string  `json:"created_at"`
}

type createWorkflowPackageRequest struct {
	Version       string          `json:"version"`
	Description   string          `json:"description"`
	Ref           string          `json:"ref"`
	Commit        string          `json:"commit"`
	SyncedAt      *string         `json:"synced_at"`
	Agents        json.RawMessage `json:"agents"`
	Skills        json.RawMessage `json:"skills"`
	WorkflowSteps json.RawMessage `json:"workflow_steps"`
	Statuses      json.RawMessage `json:"statuses"`
	Activate      bool            `json:"activate"`
	Shared        bool            `json:"shared"`
}

type workflowPackageVisibilityRequest struct {
	Hidden bool `json:"hidden"`
}

type workflowPackageShareRequest struct {
	Shared bool `json:"shared"`
}

type workflowPackageStatus struct {
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Category    string  `json:"category"`
	Color       string  `json:"color"`
	Position    float64 `json:"position"`
	Icon        string  `json:"icon"`
}

type workflowStepKey struct {
	StatusKey string `json:"status_key"`
}

func (h *Handler) workspaceActiveWorkflowVersion(ctx context.Context, workspaceID string) (string, error) {
	row := h.DB.QueryRow(ctx, `SELECT settings->'workflow_package'->>'version' FROM workspace WHERE id=$1`, workspaceID)
	var version *string
	if err := row.Scan(&version); err != nil {
		return "", err
	}
	if version == nil {
		return "", nil
	}
	return strings.TrimSpace(*version), nil
}

func (h *Handler) setWorkspaceActiveWorkflowPackage(ctx context.Context, workspaceID string, pkg map[string]any) error {
	raw, err := json.Marshal(pkg)
	if err != nil {
		return err
	}
	_, err = h.DB.Exec(ctx, `UPDATE workspace SET settings=jsonb_set(settings, '{workflow_package}', $1::jsonb), updated_at=now() WHERE id=$2`, string(raw), workspaceID)
	return err
}

func parseWorkflowPackageJSON(raw json.RawMessage, field string) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, writeFieldError(field, "must be a JSON object")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil || obj == nil {
		return nil, writeFieldError(field, "must be a JSON object")
	}
	return json.RawMessage(trimmed), nil
}

func writeFieldError(field, message string) error {
	return errors.New(field + " " + message)
}

func parseWorkflowPackageArray(raw json.RawMessage, field string) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return json.RawMessage("[]"), nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
		return nil, writeFieldError(field, "must be a JSON array")
	}
	return json.RawMessage(trimmed), nil
}

func (h *Handler) ListWorkflowPackages(w http.ResponseWriter, r *http.Request) {
	workspaceID := workspaceIDFromURL(r, "id")
	if _, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id"); !ok {
		return
	}
	active, err := h.workspaceActiveWorkflowVersion(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read active workflow package")
		return
	}
	includeHidden := r.URL.Query().Get("include_hidden") == "true"
	rows, err := h.DB.Query(r.Context(), `
		SELECT s.version, s.description, s.ref, s.commit_sha, s.synced_at, s.created_at, s.shared, s.workspace_id,
		  EXISTS (
		    SELECT 1 FROM workflow_package_hidden h
		    WHERE h.workspace_id = $1 AND h.version = s.version
		  )
		FROM workflow_package_snapshot s
		WHERE (s.shared = true OR s.workspace_id = $1)
		  AND ($2::boolean = true OR NOT EXISTS (
		    SELECT 1 FROM workflow_package_hidden h
		    WHERE h.workspace_id = $1 AND h.version = s.version
		  ))
		ORDER BY s.created_at DESC`, workspaceID, includeHidden)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list workflow packages")
		return
	}
	defer rows.Close()
	items := make([]workflowPackageSummary, 0)
	for rows.Next() {
		var item workflowPackageSummary
		var syncedAt *time.Time
		var createdAt time.Time
		if err := rows.Scan(&item.Version, &item.Description, &item.Ref, &item.Commit, &syncedAt, &createdAt,
			&item.Shared, &item.OwnerWorkspaceID, &item.Hidden); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read workflow package")
			return
		}
		if syncedAt != nil {
			v := syncedAt.UTC().Format(time.RFC3339)
			item.SyncedAt = &v
		}
		item.Active = item.Version == active
		item.CreatedAt = createdAt.UTC().Format(time.RFC3339)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read workflow packages")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"packages": items, "active_version": nullString(active)})
}

type saveWorkflowPackageRequest struct {
	Version     string `json:"version"`
	Description string `json:"description"`
	Activate    bool   `json:"activate"`
}

func validateWorkflowPackageDescription(description string) (string, bool) {
	description = strings.TrimSpace(description)
	if len([]rune(description)) > 500 {
		return "", false
	}
	return description, true
}

// SaveWorkflowPackage snapshots the workspace's current role instructions and
// Skill set so members can share a version across the workspace without each
// runtime deploying its own copy.
func (h *Handler) SaveWorkflowPackage(w http.ResponseWriter, r *http.Request) {
	workspaceID := workspaceIDFromURL(r, "id")
	if _, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id"); !ok {
		return
	}
	var req saveWorkflowPackageRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	version := strings.TrimSpace(req.Version)
	if version == "" {
		version = "manual-" + time.Now().UTC().Format("20060102-150405")
	}
	description, ok := validateWorkflowPackageDescription(req.Description)
	if !ok {
		writeError(w, http.StatusBadRequest, "description must be at most 500 characters")
		return
	}

	agentRows, err := h.DB.Query(r.Context(), `SELECT name, instructions FROM agent WHERE workspace_id=$1 AND archived_at IS NULL ORDER BY name`, workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read workspace agents")
		return
	}
	agents := make(map[string]workflowPackageAgent)
	for agentRows.Next() {
		var name, instructions string
		if err := agentRows.Scan(&name, &instructions); err != nil {
			agentRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read workspace agents")
			return
		}
		agents[name] = workflowPackageAgent{Instructions: instructions, Skills: []string{}}
	}
	agentRows.Close()
	if err := agentRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read workspace agents")
		return
	}

	bindingRows, err := h.DB.Query(r.Context(), `
		SELECT a.name, s.name FROM agent_skill AS asl
		JOIN agent a ON a.id=asl.agent_id
		JOIN skill s ON s.id=asl.skill_id
		WHERE a.workspace_id=$1 AND asl.enabled AND a.archived_at IS NULL
		ORDER BY a.name, s.name`, workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read agent skills")
		return
	}
	for bindingRows.Next() {
		var agentName, skillName string
		if err := bindingRows.Scan(&agentName, &skillName); err != nil {
			bindingRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read agent skills")
			return
		}
		if entry, ok := agents[agentName]; ok {
			entry.Skills = append(entry.Skills, skillName)
			agents[agentName] = entry
		}
	}
	bindingRows.Close()
	if err := bindingRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read agent skills")
		return
	}

	skillRows, err := h.DB.Query(r.Context(), `
		SELECT s.name, s.description, s.content,
		       coalesce(jsonb_agg(jsonb_build_object('path', f.path, 'content', f.content) ORDER BY f.path)
		                FILTER (WHERE f.id IS NOT NULL), '[]'::jsonb)
		FROM skill s LEFT JOIN skill_file f ON f.skill_id=s.id
		WHERE s.workspace_id=$1
		GROUP BY s.id ORDER BY s.name`, workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read workspace skills")
		return
	}
	skills := make(map[string]workflowPackageSkill)
	for skillRows.Next() {
		var name, description, content string
		var files []byte
		if err := skillRows.Scan(&name, &description, &content, &files); err != nil {
			skillRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read workspace skills")
			return
		}
		var parsed workflowPackageSkill
		if err := json.Unmarshal(files, &parsed.Files); err != nil {
			skillRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read skill files")
			return
		}
		parsed.Description = description
		parsed.Content = content
		skills[name] = parsed
	}
	skillRows.Close()
	if err := skillRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read workspace skills")
		return
	}
	var stepsJSON []byte
	if err := h.DB.QueryRow(r.Context(), `
		SELECT steps FROM issue_workflow WHERE workspace_id=$1 AND is_default=true`, workspaceID).Scan(&stepsJSON); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read default workflow steps")
		return
	}
	var statusesJSON []byte
	if err := h.DB.QueryRow(r.Context(), `
		SELECT coalesce(jsonb_agg(jsonb_build_object(
			'key', key, 'name', name, 'description', description, 'category', category,
			'color', color, 'position', position, 'icon', icon) ORDER BY key), '[]'::jsonb)
		FROM issue_status WHERE workspace_id=$1`, workspaceID).Scan(&statusesJSON); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read workspace statuses")
		return
	}
	agentsJSON, _ := json.Marshal(agents)
	skillsJSON, _ := json.Marshal(skills)
	activePkg, err := h.loadActiveWorkflowPackage(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read active workflow package")
		return
	}
	if activePkg != nil {
		activeAgents, errA := canonicalWorkflowJSON(activePkg.Agents)
		activeSkills, errS := canonicalWorkflowJSON(activePkg.Skills)
		activeSteps, errW := canonicalWorkflowJSON(activePkg.WorkflowSteps)
		activeStatuses, errT := canonicalWorkflowJSON(activePkg.Statuses)
		nextAgents, errB := canonicalWorkflowJSON(agentsJSON)
		nextSkills, errC := canonicalWorkflowJSON(skillsJSON)
		nextSteps, errD := canonicalWorkflowJSON(stepsJSON)
		nextStatuses, errE := canonicalWorkflowJSON(statusesJSON)
		if errA != nil || errS != nil || errW != nil || errT != nil || errB != nil || errC != nil || errD != nil || errE != nil {
			writeError(w, http.StatusInternalServerError, "failed to compare workflow package")
			return
		}
		if activeAgents == nextAgents && activeSkills == nextSkills && activeSteps == nextSteps && activeStatuses == nextStatuses {
			writeErrorCode(w, http.StatusConflict, "workflow_package_no_changes", "no changes from the active workflow package version")
			return
		}
	}
	createdBy := parseUUID(requestUserID(r))
	now := time.Now().UTC()
	_, err = h.DB.Exec(r.Context(), `
		INSERT INTO workflow_package_snapshot (workspace_id, version, description, ref, commit_sha, synced_at, agents, skills, workflow_steps, statuses, created_by, shared)
		VALUES ($1, $2, $3, 'manual', '', $4, $5::jsonb, $6::jsonb, $7::jsonb, $8::jsonb, $9, false)`,
		workspaceID, version, description, now, string(agentsJSON), string(skillsJSON), string(stepsJSON), string(statusesJSON), createdBy)
	if err != nil {
		writeError(w, http.StatusConflict, "workflow package version already exists")
		return
	}
	active := req.Activate
	if active {
		if err := h.restoreWorkflowPackageFlow(r.Context(), workspaceID, stepsJSON, statusesJSON); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to restore workflow package flow")
			return
		}
		if err := h.setWorkspaceActiveWorkflowPackage(r.Context(), workspaceID, map[string]any{
			"version": version, "ref": "manual", "commit": "", "synced_at": now.Format(time.RFC3339),
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to activate workflow package")
			return
		}
		h.publish(protocol.EventIssueWorkflowChanged, workspaceID, "member", requestUserID(r), map[string]any{"action": "activated"})
	}
	synced := now.Format(time.RFC3339)
	writeJSON(w, http.StatusCreated, workflowPackageSummary{
		Version: version, Description: description, Ref: "manual", Commit: "", SyncedAt: &synced,
		Active: active, Shared: false, OwnerWorkspaceID: workspaceID, CreatedAt: synced,
	})
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type workflowPackageAgent struct {
	Instructions string   `json:"instructions"`
	Skills       []string `json:"skills"`
}

type workflowPackageSkill struct {
	Description string `json:"description"`
	Content     string `json:"content"`
	Files       []struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	} `json:"files"`
}

// snapshotAgent resolves the agent's instructions and Skill bodies from the
// active package snapshot. ok=false means the snapshot has no entry for this
// agent, so the caller falls back to the live agent/skill tables.
func (p *WorkflowPackageSnapshot) snapshotAgent(agentName string) (string, []service.AgentSkillData, bool, error) {
	var agents map[string]workflowPackageAgent
	if err := json.Unmarshal(p.Agents, &agents); err != nil {
		return "", nil, false, err
	}
	entry, ok := agents[agentName]
	if !ok {
		return "", nil, false, nil
	}
	var skills map[string]workflowPackageSkill
	if err := json.Unmarshal(p.Skills, &skills); err != nil {
		return "", nil, false, err
	}
	result := make([]service.AgentSkillData, 0, len(entry.Skills))
	for _, name := range entry.Skills {
		sk, found := skills[name]
		if !found {
			continue
		}
		files := make([]service.AgentSkillFileData, 0, len(sk.Files))
		for _, f := range sk.Files {
			files = append(files, service.AgentSkillFileData{Path: f.Path, Content: f.Content})
		}
		result = append(result, service.AgentSkillData{
			ID:          name,
			Source:      "workspace",
			Name:        name,
			Description: sk.Description,
			Content:     sk.Content,
			Files:       files,
		})
	}
	return entry.Instructions, result, true, nil
}

func canonicalWorkflowJSON(raw []byte) (string, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(normalized), nil
}

// restoreWorkflowPackageFlow applies the workflow steps and status catalog
// carried by a package snapshot to the workspace's default workflow. Snapshots
// created before steps were recorded carry an empty workflow_steps array and
// keep the legacy behavior of switching only agent instructions and skills.
func (h *Handler) restoreWorkflowPackageFlow(ctx context.Context, workspaceID string, steps, statuses json.RawMessage) error {
	trimmed := strings.TrimSpace(string(steps))
	if trimmed == "" || trimmed == "null" || trimmed == "[]" {
		return nil
	}
	var stepKeys []workflowStepKey
	if err := json.Unmarshal([]byte(trimmed), &stepKeys); err != nil {
		return err
	}
	keys := make([]string, 0, len(stepKeys))
	keySet := make(map[string]bool, len(stepKeys))
	for _, step := range stepKeys {
		key := strings.TrimSpace(step.StatusKey)
		if key == "" || keySet[key] {
			continue
		}
		keys = append(keys, key)
		keySet[key] = true
	}
	if len(keys) == 0 {
		return nil
	}
	var entries []workflowPackageStatus
	if raw := strings.TrimSpace(string(statuses)); raw != "" && raw != "null" && raw != "[]" {
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			return err
		}
	}
	tx, err := h.TxStarter.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if len(entries) > 0 {
		packageKeys := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.Key != "" {
				packageKeys = append(packageKeys, entry.Key)
			}
		}
		customKeys := make([]string, 0)
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(array_agg(DISTINCT elem->>'status_key'), '{}'::text[])
			FROM issue_workflow wf, jsonb_array_elements(wf.steps) elem
			WHERE wf.workspace_id=$1 AND wf.is_default=false`, workspaceID).Scan(&customKeys); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE issue_status SET archived_at=now(), updated_at=now()
			WHERE workspace_id=$1 AND is_system=false AND archived_at IS NULL
			  AND NOT (key = ANY($2::text[]))
			  AND NOT (key = ANY($3::text[]))`, workspaceID, packageKeys, customKeys); err != nil {
			return err
		}
		for position, entry := range entries {
			if entry.Key == "" || entry.Name == "" || issuestatus.IsBuiltIn(entry.Key) {
				continue
			}
			category := entry.Category
			if category != "unstarted" && category != "started" && category != "done" && category != "closed" {
				category = "started"
			}
			color := entry.Color
			if !workflowPackageColorPattern.MatchString(color) {
				color = "#f59e0b"
			}
			pos := entry.Position
			if pos == 0 {
				pos = float64(position)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO issue_status (workspace_id, key, name, description, category, color, position, icon)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (workspace_id, key) DO UPDATE SET
				  name=EXCLUDED.name, description=EXCLUDED.description,
				  category=EXCLUDED.category, color=EXCLUDED.color,
				  position=EXCLUDED.position, icon=EXCLUDED.icon,
				  archived_at=NULL, updated_at=now()
				WHERE issue_status.is_system = false`,
				workspaceID, entry.Key, entry.Name, entry.Description, category, color, pos, entry.Icon); err != nil {
				return err
			}
		}
	} else {
		// Older snapshots without a status catalog still need every step's
		// status key present before the workflow can reference it.
		for position, key := range keys {
			if _, err := tx.Exec(ctx, `
				INSERT INTO issue_status (workspace_id, key, name, description, category, color, position)
				VALUES ($1, $2, $3, '', 'started', '#f59e0b', $4)
				ON CONFLICT (workspace_id, key) DO NOTHING`,
				workspaceID, key, key, float64(position)); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE issue_workflow SET steps=$2::jsonb, updated_at=now()
		WHERE workspace_id=$1 AND is_default=true`, workspaceID, trimmed); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (h *Handler) CreateWorkflowPackage(w http.ResponseWriter, r *http.Request) {
	workspaceID := workspaceIDFromURL(r, "id")
	if _, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id"); !ok {
		return
	}
	var req createWorkflowPackageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Version = strings.TrimSpace(req.Version)
	if req.Version == "" {
		writeError(w, http.StatusBadRequest, "version is required")
		return
	}
	description, ok := validateWorkflowPackageDescription(req.Description)
	if !ok {
		writeError(w, http.StatusBadRequest, "description must be at most 500 characters")
		return
	}
	agents, err := parseWorkflowPackageJSON(req.Agents, "agents")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	skills, err := parseWorkflowPackageJSON(req.Skills, "skills")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	workflowSteps, err := parseWorkflowPackageArray(req.WorkflowSteps, "workflow_steps")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	statuses, err := parseWorkflowPackageArray(req.Statuses, "statuses")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	createdBy := parseUUID(requestUserID(r))
	var syncedAt *time.Time
	var syncedValue any
	if req.SyncedAt != nil {
		parsed, err := time.Parse(time.RFC3339, *req.SyncedAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "synced_at must be RFC3339")
			return
		}
		syncedAt = &parsed
		syncedValue = parsed.UTC().Format(time.RFC3339)
	}
	_, err = h.DB.Exec(r.Context(), `
		INSERT INTO workflow_package_snapshot (workspace_id, version, description, ref, commit_sha, synced_at, agents, skills, workflow_steps, statuses, created_by, shared)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9::jsonb, $10::jsonb, $11, $12)`,
		workspaceID, req.Version, description, strings.TrimSpace(req.Ref), strings.TrimSpace(req.Commit), syncedAt,
		string(agents), string(skills), string(workflowSteps), string(statuses), createdBy, req.Shared)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "workflow package version already exists")
			return
		}
		slog.Error("create workflow package snapshot failed", "workspace_id", workspaceID, "version", req.Version, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create workflow package")
		return
	}
	if req.Activate {
		if err := h.restoreWorkflowPackageFlow(r.Context(), workspaceID, workflowSteps, statuses); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to restore workflow package flow")
			return
		}
		if err := h.setWorkspaceActiveWorkflowPackage(r.Context(), workspaceID, map[string]any{
			"version": req.Version, "ref": strings.TrimSpace(req.Ref), "commit": strings.TrimSpace(req.Commit),
			"synced_at": syncedValue,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to activate workflow package")
			return
		}
		h.publish(protocol.EventIssueWorkflowChanged, workspaceID, "member", requestUserID(r), map[string]any{"action": "activated"})
	}
	writeJSON(w, http.StatusCreated, workflowPackageSummary{
		Version: req.Version, Description: description, Ref: strings.TrimSpace(req.Ref), Commit: strings.TrimSpace(req.Commit),
		SyncedAt: req.SyncedAt, Active: req.Activate, Shared: req.Shared, OwnerWorkspaceID: workspaceID,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *Handler) ActivateWorkflowPackage(w http.ResponseWriter, r *http.Request) {
	workspaceID := workspaceIDFromURL(r, "id")
	if _, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id"); !ok {
		return
	}
	version := strings.TrimSpace(chi.URLParam(r, "version"))
	if version == "" {
		writeError(w, http.StatusBadRequest, "version is required")
		return
	}
	var ref, commit, ownerWorkspaceID string
	var shared bool
	var syncedAt *time.Time
	var steps, statuses []byte
	err := h.DB.QueryRow(r.Context(), `
		SELECT s.ref, s.commit_sha, s.synced_at, s.workflow_steps, s.statuses, s.shared, s.workspace_id
		FROM workflow_package_snapshot s
		WHERE s.version = $1
		  AND (s.shared = true OR s.workspace_id = $2)
		  AND NOT EXISTS (
		    SELECT 1 FROM workflow_package_hidden h
		    WHERE h.workspace_id = $2 AND h.version = s.version
		  )`,
		version, workspaceID).Scan(&ref, &commit, &syncedAt, &steps, &statuses, &shared, &ownerWorkspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "workflow package version not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read workflow package")
		return
	}
	if err := h.restoreWorkflowPackageFlow(r.Context(), workspaceID, steps, statuses); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to restore workflow package flow")
		return
	}
	var syncedValue any
	var syncedString *string
	if syncedAt != nil {
		v := syncedAt.UTC().Format(time.RFC3339)
		syncedValue = v
		syncedString = &v
	}
	if err := h.setWorkspaceActiveWorkflowPackage(r.Context(), workspaceID, map[string]any{
		"version": version, "ref": ref, "commit": commit, "synced_at": syncedValue,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to activate workflow package")
		return
	}
	h.publish(protocol.EventIssueWorkflowChanged, workspaceID, "member", requestUserID(r), map[string]any{"action": "activated"})
	writeJSON(w, http.StatusOK, workflowPackageSummary{
		Version: version, Ref: ref, Commit: commit, SyncedAt: syncedString,
		Active: true, Shared: shared, OwnerWorkspaceID: ownerWorkspaceID,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	})
}

func (h *Handler) SetWorkflowPackageShared(w http.ResponseWriter, r *http.Request) {
	workspaceID := workspaceIDFromURL(r, "id")
	if _, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id"); !ok {
		return
	}
	version := strings.TrimSpace(chi.URLParam(r, "version"))
	if version == "" {
		writeError(w, http.StatusBadRequest, "version is required")
		return
	}
	var req workflowPackageShareRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE workflow_package_snapshot SET shared=$3
		WHERE version=$1 AND workspace_id=$2`, version, workspaceID, req.Shared)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update workflow package sharing")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusForbidden, "only the owning workspace can change sharing")
		return
	}
	writeJSON(w, http.StatusOK, workflowPackageShareRequest{Shared: req.Shared})
}

func (h *Handler) SetWorkflowPackageHidden(w http.ResponseWriter, r *http.Request) {
	workspaceID := workspaceIDFromURL(r, "id")
	if _, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id"); !ok {
		return
	}
	version := strings.TrimSpace(chi.URLParam(r, "version"))
	if version == "" {
		writeError(w, http.StatusBadRequest, "version is required")
		return
	}
	var req workflowPackageVisibilityRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	if req.Hidden {
		var shared bool
		var ownerWorkspaceID string
		err := h.DB.QueryRow(r.Context(), `
			SELECT shared, workspace_id FROM workflow_package_snapshot WHERE version=$1`,
			version).Scan(&shared, &ownerWorkspaceID)
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "workflow package version not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read workflow package")
			return
		}
		if !shared && ownerWorkspaceID != workspaceID {
			writeError(w, http.StatusNotFound, "workflow package version not found")
			return
		}
		active, err := h.workspaceActiveWorkflowVersion(r.Context(), workspaceID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read active workflow package")
			return
		}
		if active == version {
			writeErrorCode(w, http.StatusConflict, "workflow_package_active", "switch away before hiding the active workflow package")
			return
		}
		_, err = h.DB.Exec(r.Context(), `
			INSERT INTO workflow_package_hidden (workspace_id, version) VALUES ($1, $2)
			ON CONFLICT (workspace_id, version) DO NOTHING`, workspaceID, version)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to hide workflow package")
			return
		}
	} else {
		_, err := h.DB.Exec(r.Context(), `
			DELETE FROM workflow_package_hidden WHERE workspace_id=$1 AND version=$2`, workspaceID, version)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to restore workflow package")
			return
		}
	}
	writeJSON(w, http.StatusOK, workflowPackageVisibilityRequest{Hidden: req.Hidden})
}

// loadActiveWorkflowPackage resolves the complete server-side snapshot used to
// build daemon claim payloads. A workspace without an active snapshot returns
// nil so the live agent/skill tables remain the source of truth.
func (h *Handler) loadActiveWorkflowPackage(ctx context.Context, workspaceID string) (*WorkflowPackageSnapshot, error) {
	version, err := h.workspaceActiveWorkflowVersion(ctx, workspaceID)
	if err != nil || version == "" {
		return nil, err
	}
	var pkg WorkflowPackageSnapshot
	var agents, skills, steps, statuses []byte
	var syncedAt *time.Time
	err = h.DB.QueryRow(ctx, `
		SELECT version, description, ref, commit_sha, synced_at, agents, skills, workflow_steps, statuses
		FROM workflow_package_snapshot WHERE version=$1`,
		version).Scan(&pkg.Version, &pkg.Description, &pkg.Ref, &pkg.Commit, &syncedAt, &agents, &skills, &steps, &statuses)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if syncedAt != nil {
		v := syncedAt.UTC().Format(time.RFC3339)
		pkg.SyncedAt = &v
	}
	pkg.Agents = json.RawMessage(agents)
	pkg.Skills = json.RawMessage(skills)
	pkg.WorkflowSteps = json.RawMessage(steps)
	pkg.Statuses = json.RawMessage(statuses)
	return &pkg, nil
}

