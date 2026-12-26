package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/service"
)

// WorkflowPackageSnapshot is a complete, server-side workflow configuration
// version: role instructions plus every Skill body and supporting file.
type WorkflowPackageSnapshot struct {
	Version  string          `json:"version"`
	Ref      string          `json:"ref"`
	Commit   string          `json:"commit"`
	SyncedAt *string         `json:"synced_at,omitempty"`
	Agents   json.RawMessage `json:"agents"`
	Skills   json.RawMessage `json:"skills"`
}

type workflowPackageSummary struct {
	Version   string  `json:"version"`
	Ref       string  `json:"ref"`
	Commit    string  `json:"commit"`
	SyncedAt  *string `json:"synced_at,omitempty"`
	Active    bool    `json:"active"`
	CreatedAt string  `json:"created_at"`
}

type createWorkflowPackageRequest struct {
	Version  string          `json:"version"`
	Ref      string          `json:"ref"`
	Commit   string          `json:"commit"`
	SyncedAt *string         `json:"synced_at"`
	Agents   json.RawMessage `json:"agents"`
	Skills   json.RawMessage `json:"skills"`
	Activate bool            `json:"activate"`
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
	rows, err := h.DB.Query(r.Context(), `
		SELECT version, ref, commit_sha, synced_at, created_at
		FROM workflow_package_snapshot
		WHERE workspace_id=$1
		ORDER BY created_at DESC`, workspaceID)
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
		if err := rows.Scan(&item.Version, &item.Ref, &item.Commit, &syncedAt, &createdAt); err != nil {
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
	Version  string `json:"version"`
	Activate bool   `json:"activate"`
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
		nextAgents, errB := canonicalWorkflowJSON(agentsJSON)
		nextSkills, errC := canonicalWorkflowJSON(skillsJSON)
		if errA != nil || errS != nil || errB != nil || errC != nil {
			writeError(w, http.StatusInternalServerError, "failed to compare workflow package")
			return
		}
		if activeAgents == nextAgents && activeSkills == nextSkills {
			writeErrorCode(w, http.StatusConflict, "workflow_package_no_changes", "no changes from the active workflow package version")
			return
		}
	}
	createdBy := parseUUID(requestUserID(r))
	now := time.Now().UTC()
	_, err = h.DB.Exec(r.Context(), `
		INSERT INTO workflow_package_snapshot (workspace_id, version, ref, commit_sha, synced_at, agents, skills, created_by)
		VALUES ($1, $2, 'manual', '', $3, $4::jsonb, $5::jsonb, $6)`,
		workspaceID, version, now, string(agentsJSON), string(skillsJSON), createdBy)
	if err != nil {
		writeError(w, http.StatusConflict, "workflow package version already exists")
		return
	}
	active := req.Activate
	if active {
		if err := h.setWorkspaceActiveWorkflowPackage(r.Context(), workspaceID, map[string]any{
			"version": version, "ref": "manual", "commit": "", "synced_at": now.Format(time.RFC3339),
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to activate workflow package")
			return
		}
	}
	synced := now.Format(time.RFC3339)
	writeJSON(w, http.StatusCreated, workflowPackageSummary{
		Version: version, Ref: "manual", Commit: "", SyncedAt: &synced,
		Active: active, CreatedAt: synced,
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
		INSERT INTO workflow_package_snapshot (workspace_id, version, ref, commit_sha, synced_at, agents, skills, created_by)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8)`,
		workspaceID, req.Version, strings.TrimSpace(req.Ref), strings.TrimSpace(req.Commit), syncedAt, string(agents), string(skills), createdBy)
	if err != nil {
		writeError(w, http.StatusConflict, "workflow package version already exists")
		return
	}
	if req.Activate {
		if err := h.setWorkspaceActiveWorkflowPackage(r.Context(), workspaceID, map[string]any{
			"version": req.Version, "ref": strings.TrimSpace(req.Ref), "commit": strings.TrimSpace(req.Commit),
			"synced_at": syncedValue,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to activate workflow package")
			return
		}
	}
	writeJSON(w, http.StatusCreated, workflowPackageSummary{
		Version: req.Version, Ref: strings.TrimSpace(req.Ref), Commit: strings.TrimSpace(req.Commit),
		SyncedAt: req.SyncedAt, Active: req.Activate, CreatedAt: time.Now().UTC().Format(time.RFC3339),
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
	var ref, commit string
	var syncedAt *time.Time
	err := h.DB.QueryRow(r.Context(), `
		SELECT ref, commit_sha, synced_at FROM workflow_package_snapshot WHERE workspace_id=$1 AND version=$2`,
		workspaceID, version).Scan(&ref, &commit, &syncedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "workflow package version not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read workflow package")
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
	writeJSON(w, http.StatusOK, workflowPackageSummary{
		Version: version, Ref: ref, Commit: commit, SyncedAt: syncedString,
		Active: true, CreatedAt: time.Now().UTC().Format(time.RFC3339),
	})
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
	var agents, skills []byte
	var syncedAt *time.Time
	err = h.DB.QueryRow(ctx, `
		SELECT version, ref, commit_sha, synced_at, agents, skills
		FROM workflow_package_snapshot WHERE workspace_id=$1 AND version=$2`,
		workspaceID, version).Scan(&pkg.Version, &pkg.Ref, &pkg.Commit, &syncedAt, &agents, &skills)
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
	return &pkg, nil
}

