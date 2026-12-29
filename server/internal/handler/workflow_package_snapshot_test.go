package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/multica-ai/multica/server/internal/testutil"
)

// TestWorkflowPackageActivationRestoresWorkflowAndStatuses verifies that
// activating a package snapshot switches the default workflow's board columns
// and status catalog together with agent instructions and skills.
func TestWorkflowPackageActivationRestoresWorkflowAndStatuses(t *testing.T) {
	ctx := context.Background()
	var originalSteps []byte
	createdDefault := false
	err := testPool.QueryRow(ctx, `SELECT steps FROM issue_workflow WHERE workspace_id=$1 AND is_default`, testWorkspaceID).Scan(&originalSteps)
	if errors.Is(err, pgx.ErrNoRows) {
		createdDefault = true
		originalSteps = []byte(`[{"status_key":"todo","handler":{"type":"none"}},{"status_key":"in_progress","handler":{"type":"none"}},{"status_key":"in_review","handler":{"type":"none"}},{"status_key":"done","handler":{"type":"none"}}]`)
		if _, err := testPool.Exec(ctx, `INSERT INTO issue_workflow (workspace_id, name, initial_status_key, steps, is_default) VALUES ($1,'Default','todo',$2::jsonb,true)`, testWorkspaceID, string(originalSteps)); err != nil {
			t.Fatalf("seed default workflow: %v", err)
		}
	} else if err != nil {
		t.Fatalf("read original default workflow: %v", err)
	}
	var originalPackage []byte
	if err := testPool.QueryRow(ctx, `SELECT settings->'workflow_package' FROM workspace WHERE id=$1`, testWorkspaceID).Scan(&originalPackage); err != nil {
		t.Fatalf("read original workspace package: %v", err)
	}
	var originalBacklogName string
	seededBacklog := false
	err = testPool.QueryRow(ctx, `SELECT name FROM issue_status WHERE workspace_id=$1 AND key='backlog'`, testWorkspaceID).Scan(&originalBacklogName)
	if errors.Is(err, pgx.ErrNoRows) {
		seededBacklog = true
		originalBacklogName = "Backlog"
		if _, err := testPool.Exec(ctx, `INSERT INTO issue_status (workspace_id, key, name, category, color, is_system, position) VALUES ($1,'backlog','Backlog','unstarted','#6b7280',true,0)`, testWorkspaceID); err != nil {
			t.Fatalf("seed backlog status: %v", err)
		}
	} else if err != nil {
		t.Fatalf("read backlog status: %v", err)
	}
	customSteps := `[{"status_key":"todo","handler":{"type":"none"}},{"status_key":"pkg_test_custom_status","handler":{"type":"none"}}]`
	if _, err := testPool.Exec(ctx, `INSERT INTO issue_workflow (workspace_id, name, initial_status_key, steps, is_default) VALUES ($1,'Custom Test Workflow','todo',$2::jsonb,false)`, testWorkspaceID, customSteps); err != nil {
		t.Fatalf("seed custom workflow: %v", err)
	}
	if _, err := testPool.Exec(ctx, `INSERT INTO issue_status (workspace_id, key, name, category, color, position) VALUES ($1,'pkg_test_custom_status','Custom Only','started','#3b82f6',99)`, testWorkspaceID); err != nil {
		t.Fatalf("seed custom status: %v", err)
	}
	testPool.Exec(ctx, `DELETE FROM workflow_package_snapshot WHERE version LIKE 'pkg-test-%'`)
	t.Cleanup(func() {
		testPool.Exec(ctx, `DELETE FROM issue_workflow WHERE workspace_id=$1 AND name='Custom Test Workflow' AND is_default=false`, testWorkspaceID)
		testPool.Exec(ctx, `DELETE FROM issue_status WHERE workspace_id=$1 AND key='pkg_test_custom_status'`, testWorkspaceID)
		if seededBacklog {
			testPool.Exec(ctx, `DELETE FROM issue_status WHERE workspace_id=$1 AND key='backlog'`, testWorkspaceID)
		} else {
			testPool.Exec(ctx, `UPDATE issue_status SET name=$2 WHERE workspace_id=$1 AND key='backlog'`, testWorkspaceID, originalBacklogName)
		}
		testPool.Exec(ctx, `DELETE FROM workflow_package_snapshot WHERE version LIKE 'pkg-test-%'`)
		if createdDefault {
			testPool.Exec(ctx, `DELETE FROM issue_workflow WHERE workspace_id=$1 AND is_default`, testWorkspaceID)
		} else {
			testPool.Exec(ctx, `UPDATE issue_workflow SET steps=$2::jsonb WHERE workspace_id=$1 AND is_default`, testWorkspaceID, string(originalSteps))
		}
		testPool.Exec(ctx, `UPDATE issue_status SET archived_at=NULL WHERE workspace_id=$1 AND key LIKE 'pkg_test_%'`, testWorkspaceID)
		testPool.Exec(ctx, `DELETE FROM issue_status WHERE workspace_id=$1 AND key LIKE 'pkg_test_%'`, testWorkspaceID)
		if len(originalPackage) > 0 && string(originalPackage) != "null" {
			testPool.Exec(ctx, `UPDATE workspace SET settings=jsonb_set(settings, '{workflow_package}', $2::jsonb) WHERE id=$1`, testWorkspaceID, string(originalPackage))
		}
	})

	agents := map[string]any{"planner": map[string]any{"instructions": "instructions", "skills": []string{}}}
	skills := map[string]any{}
	packageSteps := func(key string) []map[string]any {
		return []map[string]any{
			{"status_key": "todo", "handler": map[string]any{"type": "none"}},
			{"status_key": key, "handler": map[string]any{"type": "none"}},
			{"status_key": "done", "handler": map[string]any{"type": "none"}},
		}
	}
	packageStatuses := func(key, name string) []map[string]any {
		return []map[string]any{
			{"key": "backlog", "name": "Overridden", "category": "started", "color": "#f59e0b", "position": 0},
			{"key": "todo", "name": "Todo", "category": "unstarted", "color": "#f59e0b", "position": 1},
			{"key": key, "name": name, "category": "started", "color": "#f59e0b", "position": 2},
			{"key": "done", "name": "Done", "category": "done", "color": "#22c55e", "position": 3},
		}
	}
	create := func(version, key, name string, activate bool) {
		body := map[string]any{
			"version": version, "ref": "test", "commit": "test",
			"agents": agents, "skills": skills,
			"activate": activate,
		}
		if key != "" {
			body["workflow_steps"] = packageSteps(key)
			body["statuses"] = packageStatuses(key, name)
		}
		req := newRequest("POST", "/api/workspaces/"+testWorkspaceID+"/workflow-packages", body)
		testutil.Call(t, testHandler.CreateWorkflowPackage, withURLParam(req, "id", testWorkspaceID)).Want(http.StatusCreated)
	}
	activate := func(version string) {
		req := newRequest("POST", "/api/workspaces/"+testWorkspaceID+"/workflow-packages/"+version+"/activate", nil)
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("id", testWorkspaceID)
		rctx.URLParams.Add("version", version)
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
		testutil.Call(t, testHandler.ActivateWorkflowPackage, req).Want(http.StatusOK)
	}
	stepsOf := func() []string {
		var raw []byte
		if err := testPool.QueryRow(ctx, `SELECT steps FROM issue_workflow WHERE workspace_id=$1 AND is_default`, testWorkspaceID).Scan(&raw); err != nil {
			t.Fatalf("read default workflow steps: %v", err)
		}
		var steps []workflowStepKey
		if err := json.Unmarshal(raw, &steps); err != nil {
			t.Fatalf("decode default workflow steps: %v", err)
		}
		keys := make([]string, 0, len(steps))
		for _, step := range steps {
			keys = append(keys, step.StatusKey)
		}
		return keys
	}
	statusArchived := func(key string) bool {
		var archived *string
		if err := testPool.QueryRow(ctx, `SELECT archived_at::text FROM issue_status WHERE workspace_id=$1 AND key=$2`, testWorkspaceID, key).Scan(&archived); err != nil {
			t.Fatalf("read status %s: %v", key, err)
		}
		return archived != nil
	}

	create("pkg-test-a", "pkg_test_a_review", "Package A Review", false)
	create("pkg-test-b", "pkg_test_b_review", "Package B Review", true)
	if got := strings.Join(stepsOf(), ","); got != "todo,pkg_test_b_review,done" {
		t.Fatalf("activating B steps = %q", got)
	}
	if statusArchived("pkg_test_b_review") {
		t.Fatal("B status is archived after activating B")
	}
	var backlogName string
	if err := testPool.QueryRow(ctx, `SELECT name FROM issue_status WHERE workspace_id=$1 AND key='backlog'`, testWorkspaceID).Scan(&backlogName); err != nil || backlogName == "Overridden" {
		t.Fatalf("system status was modified by snapshot: name=%q err=%v", backlogName, err)
	}

	activate("pkg-test-a")
	if got := strings.Join(stepsOf(), ","); got != "todo,pkg_test_a_review,done" {
		t.Fatalf("activating A steps = %q", got)
	}
	if !statusArchived("pkg_test_b_review") {
		t.Fatal("B status was not archived after switching to A")
	}
	if statusArchived("pkg_test_a_review") {
		t.Fatal("A status is archived after activating A")
	}
	var customStepsAfter []byte
	if err := testPool.QueryRow(ctx, `SELECT steps FROM issue_workflow WHERE workspace_id=$1 AND name='Custom Test Workflow' AND is_default=false`, testWorkspaceID).Scan(&customStepsAfter); err != nil {
		t.Fatalf("read custom workflow steps: %v", err)
	}
	var customKeys []workflowStepKey
	if err := json.Unmarshal(customStepsAfter, &customKeys); err != nil {
		t.Fatalf("decode custom workflow steps: %v", err)
	}
	if len(customKeys) != 2 || customKeys[0].StatusKey != "todo" || customKeys[1].StatusKey != "pkg_test_custom_status" {
		t.Fatalf("custom workflow changed: %s", customStepsAfter)
	}
	if statusArchived("pkg_test_custom_status") {
		t.Fatal("custom workflow status was archived on package activation")
	}

	// Legacy snapshots without workflow_steps keep the current board layout.
	create("pkg-test-legacy", "", "", false)
	activate("pkg-test-legacy")
	if got := strings.Join(stepsOf(), ","); got != "todo,pkg_test_a_review,done" {
		t.Fatalf("legacy activation changed steps = %q", got)
	}
}

func TestWorkflowPackagesSharedAcrossWorkspaces(t *testing.T) {
	ctx := context.Background()
	const version = "pkg-test-shared-version"
	const slug = "pkg-share-test-ws"
	testPool.Exec(ctx, `DELETE FROM workflow_package_snapshot WHERE version=$1`, version)
	testPool.Exec(ctx, `DELETE FROM workflow_package_hidden WHERE version=$1`, version)
	testPool.Exec(ctx, `DELETE FROM workspace WHERE slug=$1`, slug)
	var secondID string
	if err := testPool.QueryRow(ctx, `INSERT INTO workspace (name, slug) VALUES ('Package Share Test', $1) RETURNING id`, slug).Scan(&secondID); err != nil {
		t.Fatalf("seed second workspace: %v", err)
	}
	t.Cleanup(func() {
		testPool.Exec(ctx, `DELETE FROM workflow_package_hidden WHERE version=$1`, version)
		testPool.Exec(ctx, `DELETE FROM workflow_package_snapshot WHERE version=$1`, version)
		testPool.Exec(ctx, `DELETE FROM workspace WHERE id=$1`, secondID)
	})

	body := map[string]any{
		"version": version, "ref": "test", "commit": "test",
		"agents": map[string]any{}, "skills": map[string]any{},
		"workflow_steps": []map[string]any{
			{"status_key": "todo", "handler": map[string]any{"type": "none"}},
			{"status_key": "done", "handler": map[string]any{"type": "none"}},
		},
		"statuses": []map[string]any{},
		"activate": false,
	}
	createReq := newRequest("POST", "/api/workspaces/"+testWorkspaceID+"/workflow-packages", body)
	testutil.Call(t, testHandler.CreateWorkflowPackage, withURLParam(createReq, "id", testWorkspaceID)).Want(http.StatusCreated)

	withParams := func(req *http.Request, wsID string, params map[string]string) *http.Request {
		rctx := chi.NewRouteContext()
		for key, value := range params {
			rctx.URLParams.Add(key, value)
		}
		return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	}
	listVersions := func(wsID string) map[string]bool {
		req := newRequest("GET", "/api/workspaces/"+wsID+"/workflow-packages", nil)
		rec := testutil.Call(t, testHandler.ListWorkflowPackages, withParams(req, wsID, map[string]string{"id": wsID})).Want(http.StatusOK)
		var result struct {
			Packages []struct {
				Version string `json:"version"`
				Active  bool   `json:"active"`
			} `json:"packages"`
		}
		if err := json.NewDecoder(rec.Body).Decode(&result); err != nil {
			t.Fatalf("decode package list: %v", err)
		}
		versions := make(map[string]bool)
		for _, pkg := range result.Packages {
			versions[pkg.Version] = pkg.Active
		}
		return versions
	}
	callShare := func(wsID string, shared bool, want int) {
		req := newRequest("POST", "/api/workspaces/"+wsID+"/workflow-packages/"+version+"/share", map[string]any{"shared": shared})
		testutil.Call(t, testHandler.SetWorkflowPackageShared, withParams(req, wsID,
			map[string]string{"id": wsID, "version": version})).Want(want)
	}
	callVisibility := func(wsID string, hidden bool, want int) {
		req := newRequest("POST", "/api/workspaces/"+wsID+"/workflow-packages/"+version+"/visibility", map[string]any{"hidden": hidden})
		testutil.Call(t, testHandler.SetWorkflowPackageHidden, withParams(req, wsID,
			map[string]string{"id": wsID, "version": version})).Want(want)
	}
	callActivate := func(wsID string, want int) {
		req := newRequest("POST", "/api/workspaces/"+wsID+"/workflow-packages/"+version+"/activate", nil)
		testutil.Call(t, testHandler.ActivateWorkflowPackage, withParams(req, wsID,
			map[string]string{"id": wsID, "version": version})).Want(want)
	}

	if _, ok := listVersions(secondID)[version]; ok {
		t.Fatal("private package must not be visible in another workspace")
	}
	callActivate(secondID, http.StatusNotFound)
	callShare(secondID, true, http.StatusForbidden)
	callShare(testWorkspaceID, true, http.StatusOK)
	if active, ok := listVersions(secondID)[version]; !ok || active {
		t.Fatal("shared package must be visible and inactive in another workspace")
	}

	callVisibility(secondID, true, http.StatusOK)
	if _, ok := listVersions(secondID)[version]; ok {
		t.Fatal("hidden package must disappear from the hiding workspace")
	}
	callActivate(secondID, http.StatusNotFound)
	callVisibility(secondID, false, http.StatusOK)
	if _, ok := listVersions(secondID)[version]; !ok {
		t.Fatal("restored package must be visible again")
	}

	var firstActiveBefore []byte
	if err := testPool.QueryRow(ctx, `SELECT settings->'workflow_package'->>'version' FROM workspace WHERE id=$1`, testWorkspaceID).Scan(&firstActiveBefore); err != nil {
		t.Fatalf("read first workspace active version: %v", err)
	}
	callActivate(secondID, http.StatusOK)
	callVisibility(secondID, true, http.StatusConflict)

	var secondActive, firstActive []byte
	if err := testPool.QueryRow(ctx, `SELECT settings->'workflow_package'->>'version' FROM workspace WHERE id=$1`, secondID).Scan(&secondActive); err != nil || string(secondActive) != version {
		t.Fatalf("second workspace active version = %q, err=%v", secondActive, err)
	}
	if err := testPool.QueryRow(ctx, `SELECT settings->'workflow_package'->>'version' FROM workspace WHERE id=$1`, testWorkspaceID).Scan(&firstActive); err != nil || string(firstActive) != string(firstActiveBefore) {
		t.Fatalf("first workspace active version changed unexpectedly: before=%q after=%q err=%v", firstActiveBefore, firstActive, err)
	}

	callVisibility(testWorkspaceID, true, http.StatusOK)
	if _, ok := listVersions(secondID)[version]; !ok {
		t.Fatal("hiding in one workspace must not affect another workspace")
	}
}
