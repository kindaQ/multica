package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func (h *Handler) validateWorkflowAssignee(ctx context.Context, r *http.Request, ws pgtype.UUID, kind string, id pgtype.UUID, actorType, actorID string) (int, string) {
	if h.WorkflowService == nil {
		return 0, ""
	}
	user, err := util.ParseUUID(h.invokeOriginatorFromRequest(r, actorType, actorID))
	if err != nil {
		user = pgtype.UUID{}
	}
	if err = h.WorkflowService.ValidateAssignee(ctx, ws, kind, id, user); err != nil {
		if errors.Is(err, service.ErrWorkflowForbidden) {
			return http.StatusForbidden, "you do not have permission to invoke the workflow squad roles"
		}
		return http.StatusConflict, err.Error()
	}
	return 0, ""
}

func (h *Handler) allowWorkflowIssueDelete(w http.ResponseWriter, ctx context.Context, issue db.Issue) bool {
	rows, err := h.Queries.ListWorkflowInstancesForIssue(ctx, db.ListWorkflowInstancesForIssueParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID})
	if err != nil {
		workflowError(w, err)
		return false
	}
	for _, row := range rows {
		if row.Status != "completed" && row.Status != "cancelled" {
			writeError(w, http.StatusConflict, "cancel the active workflow before deleting its issue")
			return false
		}
	}
	return true
}

func (h *Handler) allowWorkflowIssueMutation(w http.ResponseWriter, r *http.Request, issue db.Issue, fields map[string]json.RawMessage) bool {
	if !isMachineCredentialActor(r) {
		return true
	}
	controlled := false
	for _, name := range []string{"status", "assignee_type", "assignee_id", "parent_issue_id", "stage"} {
		if _, exists := fields[name]; exists {
			controlled = true
			break
		}
	}
	if !controlled {
		return true
	}
	if _, err := h.Queries.GetEnabledWorkflowRelease(r.Context(), issue.WorkspaceID); err == nil {
		writeError(w, http.StatusConflict, "YAML workspace lifecycle is server-controlled; create a squad-assigned requirement or submit a workflow result/human-response")
		return false
	} else if !errors.Is(err, pgx.ErrNoRows) {
		workflowError(w, err)
		return false
	}
	rows, err := h.Queries.ListWorkflowInstancesForIssue(r.Context(), db.ListWorkflowInstancesForIssueParams{WorkspaceID: issue.WorkspaceID, IssueID: issue.ID})
	if err != nil {
		workflowError(w, err)
		return false
	}
	for _, row := range rows {
		if row.Status != "completed" && row.Status != "cancelled" {
			writeError(w, http.StatusConflict, "workflow controls issue lifecycle; submit a workflow result or human-response instead")
			return false
		}
	}
	return true
}

// applyWorkspaceWorkflowEntry prevents claims from reviving old orchestration
// after cutover, including tasks inserted through native retry/transaction paths.
func (h *Handler) applyWorkspaceWorkflowEntry(ctx context.Context, ws pgtype.UUID, task db.AgentTaskQueue, agent *TaskAgentData) (bool, error) {
	row, err := h.Queries.GetEnabledWorkflowRelease(ctx, ws)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return true, err
	}
	var release wf.Release
	if err := json.Unmarshal(row.Snapshot, &release); err != nil {
		return true, err
	}
	if task.IssueID.Valid {
		instances, err := h.Queries.ListWorkflowInstancesForIssue(ctx, db.ListWorkflowInstancesForIssueParams{WorkspaceID: ws, IssueID: task.IssueID})
		if err != nil {
			return true, err
		}
		if len(instances) == 0 {
			return true, errors.New("workspace uses YAML workflows; this historical or unmanaged task cannot run the legacy workflow; assign the requirement to its squad to start a new delivery")
		}
		// Auxiliary work uses its pinned role instructions and native reply
		// transport. It never submits or advances a professional stage.
		for _, instance := range instances {
			pinned, err := h.Queries.GetWorkflowRelease(ctx, db.GetWorkflowReleaseParams{WorkspaceID: ws, ID: instance.ReleaseID})
			if err != nil {
				return true, err
			}
			var active wf.Release
			if err = json.Unmarshal(pinned.Snapshot, &active); err != nil {
				return true, err
			}
			members, err := h.Queries.ListSquadMembers(ctx, instance.SquadID)
			if err != nil {
				return true, err
			}
			for _, member := range members {
				if member.MemberID != task.AgentID || member.MemberType != "agent" {
					continue
				}
				if file := active.Definition.AuxiliaryRoles[member.Role]; file != "" {
					agent.Instructions = service.WorkflowRoleInstructions(active, member.Role)
					agent.Skills = h.TaskService.WorkflowBuiltinSkills("", false)
					agent.SkillRefs = nil
					return true, nil
				}
			}
		}

	}
	agent.Instructions = service.WorkspaceIntakeInstructions
	if file := release.Definition.ContextFile; file != "" {
		agent.Instructions += "\n\n" + release.Bundle.Files[file]
	}
	if file := release.Definition.RoleInstructions["leader"]; file != "" {
		agent.Instructions += "\n\n" + release.Bundle.Files[file]
	}
	agent.Skills = h.TaskService.WorkflowBuiltinSkills("", false)
	agent.SkillRefs = nil
	return true, nil
}

func (h *Handler) workflowWorkspace(w http.ResponseWriter, r *http.Request, admin bool) (pgtype.UUID, bool) {
	id := h.resolveWorkspaceID(r)
	uuid, ok := parseUUIDOrBadRequest(w, id, "workspace id")
	if !ok {
		return uuid, false
	}
	if admin {
		if isMachineCredentialActor(r) {
			writeError(w, http.StatusForbidden, "workflow publishing requires a human configuration credential")
			return uuid, false
		}
		_, ok = h.requireWorkspaceRole(w, r, id, "workspace not found", "owner", "admin")
	} else {
		_, ok = h.requireWorkspaceMember(w, r, id, "workspace not found")
	}
	return uuid, ok
}

func workflowRequest(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 6*1024*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		writeError(w, http.StatusBadRequest, "invalid workflow request: "+err.Error())
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeError(w, http.StatusBadRequest, "exactly one JSON object is required")
		return false
	}
	return true
}

func workflowError(w http.ResponseWriter, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "workflow resource not found")
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if errors.Is(err, service.ErrWorkflowConflict) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) {
		slog.Warn("workflow database operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "workflow database operation failed")
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

func (h *Handler) PublishWorkflowRelease(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, true)
	if !ok {
		return
	}
	var req struct {
		YAML    string            `json:"yaml"`
		Files   map[string]string `json:"files"`
		Enable  bool              `json:"enable"`
		Version string            `json:"version,omitempty"`
	}
	if !workflowRequest(w, r, &req) {
		return
	}
	user, ok := parseUUIDOrBadRequest(w, requestUserID(r), "user id")
	if !ok {
		return
	}
	row, err := h.WorkflowService.Publish(r.Context(), ws, user, wf.Bundle{YAML: req.YAML, Files: req.Files, Version: req.Version}, req.Enable)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, row)
}

func (h *Handler) GetTaskWorkflowActions(w http.ResponseWriter, r *http.Request) {
	task, ws, ok := h.requireDaemonTaskAccessWithWorkspace(w, r, chi.URLParam(r, "taskId"))
	if !ok {
		return
	}
	plan, err := h.WorkflowService.ActionPlan(r.Context(), parseUUID(ws), task.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, wf.ActionPlan{Jobs: []wf.ActionJob{}})
		return
	}
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (h *Handler) UpdateTaskWorkflowAction(w http.ResponseWriter, r *http.Request) {
	task, ws, ok := h.requireDaemonTaskAccessWithWorkspace(w, r, chi.URLParam(r, "taskId"))
	if !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "actionId"), "action id")
	if !ok {
		return
	}
	var request struct {
		Receipt *wf.ActionReceipt `json:"receipt"`
	}
	if !workflowRequest(w, r, &request) {
		return
	}
	action, err := h.WorkflowService.Act(r.Context(), parseUUID(ws), task.ID, id, request.Receipt)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, action)
}

func (h *Handler) ListWorkflowReleases(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	rows, err := h.Queries.ListWorkflowReleases(r.Context(), ws)
	if err != nil {
		workflowError(w, err)
		return
	}
	current, err := h.Queries.GetEnabledWorkflowRelease(r.Context(), ws)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		workflowError(w, err)
		return
	}
	type summary struct {
		db.ListWorkflowReleasesRow
		Enabled bool `json:"enabled"`
	}
	result := make([]summary, 0, len(rows)+1)
	found := false
	for _, row := range rows {
		enabled := current.ID.Valid && row.ID == current.ID
		found = found || enabled
		result = append(result, summary{row, enabled})
	}
	// The active release may be older than the bounded recent-release list.
	if current.ID.Valid && !found {
		result = append(result, summary{db.ListWorkflowReleasesRow{
			ID: current.ID, WorkspaceID: current.WorkspaceID, Name: current.Name,
			Version: current.Version, ContentHash: current.ContentHash,
			CreatedBy: current.CreatedBy, CreatedAt: current.CreatedAt,
		}, true})
	}
	writeJSON(w, http.StatusOK, result)
}

// WorkflowReleaseView exposes a published release together with its compiled
// definition so the UI can render the stage graph without re-parsing YAML.
// The bundle files stay out of the response; only the executable shape ships.
type WorkflowReleaseView struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Version     string        `json:"version"`
	ContentHash string        `json:"content_hash"`
	CreatedAt   time.Time     `json:"created_at"`
	Enabled     bool          `json:"enabled"`
	Definition  wf.Definition `json:"definition"`
	Files       []string      `json:"files"`
}

func (h *Handler) GetWorkflowRelease(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "releaseId"), "release id")
	if !ok {
		return
	}
	row, err := h.Queries.GetWorkflowRelease(r.Context(), db.GetWorkflowReleaseParams{WorkspaceID: ws, ID: id})
	if err != nil {
		workflowError(w, err)
		return
	}
	var release wf.Release
	if err = json.Unmarshal(row.Snapshot, &release); err != nil {
		slog.Warn("workflow release snapshot is unreadable", "release_id", row.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "workflow release snapshot is unreadable")
		return
	}
	enabled := false
	if current, err := h.Queries.GetEnabledWorkflowRelease(r.Context(), ws); err == nil {
		enabled = current.ID == row.ID
	} else if !errors.Is(err, pgx.ErrNoRows) {
		workflowError(w, err)
		return
	}
	files := make([]string, 0, len(release.Bundle.Files))
	for file := range release.Bundle.Files {
		files = append(files, file)
	}
	sort.Strings(files)
	writeJSON(w, http.StatusOK, WorkflowReleaseView{
		ID:          util.UUIDToString(row.ID),
		Name:        row.Name,
		Version:     row.Version,
		ContentHash: row.ContentHash,
		CreatedAt:   row.CreatedAt.Time,
		Enabled:     enabled,
		Definition:  release.Definition,
		Files:       files,
	})
}

func (h *Handler) EnableWorkflowRelease(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, true)
	if !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "releaseId"), "release id")
	if !ok {
		return
	}
	if _, err := h.Queries.GetWorkflowRelease(r.Context(), db.GetWorkflowReleaseParams{WorkspaceID: ws, ID: id}); err != nil {
		workflowError(w, err)
		return
	}
	row, err := h.WorkflowService.Enable(r.Context(), ws, id)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (h *Handler) StartWorkflow(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	var req struct {
		RootIssueID string     `json:"root_issue_id"`
		SquadID     string     `json:"squad_id"`
		Title       string     `json:"title"`
		RequestKey  string     `json:"request_key"`
		Options     wf.Options `json:"options"`
	}
	if !workflowRequest(w, r, &req) {
		return
	}
	root, ok := parseUUIDOrBadRequest(w, req.RootIssueID, "root issue id")
	if !ok {
		return
	}
	squad, ok := parseUUIDOrBadRequest(w, req.SquadID, "squad id")
	if !ok {
		return
	}
	user, ok := parseUUIDOrBadRequest(w, requestUserID(r), "user id")
	if !ok {
		return
	}
	view, err := h.WorkflowService.Start(r.Context(), ws, user, service.WorkflowStartParams{RootIssueID: root, SquadID: squad, Title: req.Title, RequestKey: req.RequestKey, Options: req.Options})
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) GetWorkflow(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "instanceId"), "workflow id")
	if !ok {
		return
	}
	view, err := h.WorkflowService.View(r.Context(), ws, id)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) ListWorkflows(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	rows, err := h.Queries.ListWorkflowInstances(r.Context(), ws)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

// Only the authentication middleware may establish an executing task identity.
func workflowTask(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	if r.Header.Get("X-Actor-Source") != "task_token" {
		writeError(w, http.StatusForbidden, "a task token is required")
		return pgtype.UUID{}, false
	}
	return parseUUIDOrBadRequest(w, r.Header.Get("X-Task-ID"), "task id")
}

func (h *Handler) GetWorkflowContext(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	task, ok := workflowTask(w, r)
	if !ok {
		return
	}
	context, err := h.WorkflowService.ContextForTask(r.Context(), ws, task, r.URL.Query().Get("include_files") == "true")
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, context)
}

func (h *Handler) ResolveWorkflowAction(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	if isMachineCredentialActor(r) {
		writeError(w, http.StatusForbidden, "action reconciliation requires a human credential")
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "instanceId"), "workflow id")
	if !ok {
		return
	}
	user, ok := parseUUIDOrBadRequest(w, requestUserID(r), "user id")
	if !ok {
		return
	}
	var body service.WorkflowActionResolution
	if !workflowRequest(w, r, &body) {
		return
	}
	view, err := h.WorkflowService.ResolveAction(r.Context(), ws, id, user, body)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) SubmitWorkflowResult(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	task, ok := workflowTask(w, r)
	if !ok {
		return
	}
	var req struct {
		StepID string    `json:"step_id"`
		Result wf.Result `json:"result"`
	}
	if !workflowRequest(w, r, &req) {
		return
	}
	step, ok := parseUUIDOrBadRequest(w, req.StepID, "step id")
	if !ok {
		return
	}
	view, err := h.WorkflowService.Submit(r.Context(), ws, task, step, req.Result)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) WorkflowHumanResponse(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "instanceId"), "workflow id")
	if !ok {
		return
	}
	var req struct {
		StepID              string `json:"step_id"`
		SourceCommentID     string `json:"source_comment_id"`
		SourceChatMessageID string `json:"source_chat_message_id,omitempty"`
		ExpectedVersion     string `json:"expected_version"`
		Intent              string `json:"intent"`
		TargetStage         string `json:"target_stage,omitempty"`
	}
	if !workflowRequest(w, r, &req) {
		return
	}
	step, ok := parseUUIDOrBadRequest(w, req.StepID, "step id")
	if !ok {
		return
	}
	var comment, chatMessage pgtype.UUID
	if req.SourceCommentID != "" {
		comment, ok = parseUUIDOrBadRequest(w, req.SourceCommentID, "source comment id")
		if !ok {
			return
		}
	}
	if req.SourceChatMessageID != "" {
		chatMessage, ok = parseUUIDOrBadRequest(w, req.SourceChatMessageID, "source chat message id")
		if !ok {
			return
		}
	}
	var task pgtype.UUID
	if r.Header.Get("X-Actor-Source") == "task_token" {
		task, ok = workflowTask(w, r)
		if !ok {
			return
		}
	}
	user, ok := parseUUIDOrBadRequest(w, requestUserID(r), "user id")
	if !ok {
		return
	}
	view, err := h.WorkflowService.HumanResponse(r.Context(), ws, id, task, user, service.WorkflowHumanResponse{StepID: step, SourceCommentID: comment, SourceChatMessageID: chatMessage, ExpectedVersion: req.ExpectedVersion, Intent: req.Intent, TargetStage: req.TargetStage})
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) CancelWorkflow(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.workflowWorkspace(w, r, false)
	if !ok {
		return
	}
	if isMachineCredentialActor(r) {
		writeError(w, http.StatusForbidden, "delivery cancellation requires a human credential")
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "instanceId"), "workflow id")
	if !ok {
		return
	}
	user, ok := parseUUIDOrBadRequest(w, requestUserID(r), "user id")
	if !ok {
		return
	}
	view, err := h.WorkflowService.Cancel(r.Context(), ws, id, user)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// SubmitTaskWorkflowResult accepts result transport from the task's owning
// daemon. WorkflowService still verifies the active task and stage identities.
func (h *Handler) SubmitTaskWorkflowResult(w http.ResponseWriter, r *http.Request) {
	task, workspace, ok := h.requireDaemonTaskAccessWithWorkspace(w, r, chi.URLParam(r, "taskId"))
	if !ok {
		return
	}
	var body struct {
		StepID string    `json:"step_id"`
		Result wf.Result `json:"result"`
	}
	if !workflowRequest(w, r, &body) {
		return
	}
	step, ok := parseUUIDOrBadRequest(w, body.StepID, "step id")
	if !ok {
		return
	}
	view, err := h.WorkflowService.Submit(r.Context(), parseUUID(workspace), task.ID, step, body.Result)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) SubmitTaskWorkflowHumanResponse(w http.ResponseWriter, r *http.Request) {
	task, workspace, ok := h.requireDaemonTaskAccessWithWorkspace(w, r, chi.URLParam(r, "taskId"))
	if !ok {
		return
	}
	var body service.WorkflowHumanResponse
	if !workflowRequest(w, r, &body) {
		return
	}
	step, err := h.Queries.GetWorkflowStep(r.Context(), db.GetWorkflowStepParams{WorkspaceID: parseUUID(workspace), ID: body.StepID})
	if err != nil {
		workflowError(w, err)
		return
	}
	// Resolve the submitted step so a lost acknowledgement can be replayed
	// after advancement. HumanResponse verifies the task and actual source.
	view, err := h.WorkflowService.HumanResponse(r.Context(), parseUUID(workspace), step.InstanceID, task.ID, pgtype.UUID{}, body)
	if err != nil {
		workflowError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
