package handler

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

func TestWorkspaceMemorySettingsAndClear(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Memory settings", "memory-settings-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "owner")
	runtimeID := fx.Runtime(t, "Memory runtime")
	fx.Exec(t, "UPDATE workspace SET settings = COALESCE(settings,'{}'::jsonb) || jsonb_build_object('project_memory_enabled', true, 'memory_manager_runtime_id', $2::text) WHERE id=$1", ws, runtimeID)
	sourceAgent := fx.Agent(t, "Source agent", runtimeID)
	p1, p2 := fx.Project(t, "First"), fx.Project(t, "Second")
	issue := fx.Issue(t, "Experience", testutil.Cols{"project_id": p1})
	q, svc := testHandler.Queries, testHandler.TaskService
	t.Cleanup(func() {
		_ = q.DeleteWorkspaceMemoryData(ctx, parseUUID(ws))
		_, _ = fx.Pool.Exec(ctx, "DELETE FROM agent_task_queue WHERE agent_id IN (SELECT id FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager')", ws)
		_, _ = fx.Pool.Exec(ctx, "DELETE FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager'", ws)
	})
	manager, err := svc.EnsureMemoryManager(ctx, parseUUID(ws))
	if err != nil {
		t.Fatal(err)
	}
	complete := func() string {
		id := fx.Task(t, sourceAgent, testutil.Cols{"runtime_id": runtimeID, "issue_id": issue, "status": "completed", "originator_user_id": testUserID, "accountable_user_id": testUserID})
		task, err := q.GetAgentTask(ctx, parseUUID(id))
		if err != nil {
			t.Fatal(err)
		}
		if err := service.SettleTerminalTaskState(ctx, q, task); err != nil {
			t.Fatal(err)
		}
		if err := svc.ScanIdleMemories(ctx); err != nil {
			t.Fatal(err)
		}
		return id
	}
	request := func(method string, body any) *http.Request {
		r := withURLParams(newRequest(method, "/api/workspaces/"+ws, body), "id", ws)
		r.Header.Set("X-Workspace-ID", ws)
		return r
	}
	setEnabled := func(enabled bool) {
		testutil.Call(t, testHandler.UpdateWorkspace, request("PATCH", map[string]any{"settings": map[string]any{
			"project_memory_enabled": enabled, "memory_manager_runtime_id": runtimeID,
		}})).Want(200)
	}
	complete()
	ageMemoryEvidence(t, fx, ws)
	if err := svc.ScanIdleMemories(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.TickProjectMemory(ctx); err != nil {
		t.Fatal(err)
	}
	var auto db.ProjectMemoryJob
	fx.QueryRow(t, "SELECT id FROM project_memory_job WHERE workspace_id=$1 AND request=''", ws).Scan(&auto.ID)
	auto, err = q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: auto.ID})
	if err != nil || auto.State != "running" {
		t.Fatalf("default-on extraction: %v %+v", err, auto)
	}
	manual, err := q.CreateManualMemoryJob(ctx, db.CreateManualMemoryJobParams{WorkspaceID: parseUUID(ws), ProjectID: parseUUID(p1), RequestedBy: parseUUID(testUserID), Request: "Remember browser preference"})
	if err != nil {
		t.Fatal(err)
	}
	setEnabled(false)
	task, _ := q.GetAgentTask(ctx, auto.TaskID)
	auto, _ = q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: auto.ID})
	if task.Status != "cancelled" || auto.State != "cancelled" {
		t.Fatalf("automatic review still active: %s %s", task.Status, auto.State)
	}
	complete()
	var count int
	fx.QueryRow(t, "SELECT count(*) FROM project_memory_job WHERE workspace_id=$1 AND interaction_id IS NOT NULL AND state='waiting_idle'", ws).Scan(&count)
	if count != 0 {
		t.Fatal("disabled workspace recorded automatic review")
	}
	if err := svc.TickProjectMemory(ctx); err != nil {
		t.Fatal(err)
	}
	manual, _ = q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: manual.ID})
	if manual.State != "running" {
		t.Fatalf("manual review unavailable when disabled: %s", manual.State)
	}
	body := projectmemory.Write{Key: "preference", Title: "Browser testing", Summary: "Use MCP", Content: "Use the signed-in browser through MCP", State: "active"}
	var first projectmemory.Entry
	for _, pid := range []string{p1, p2} {
		r := withURLParams(newRequest("POST", "/api/projects/"+pid+"/memories", body), "id", pid)
		r.Header.Set("X-Workspace-ID", ws)
		testutil.Call(t, testHandler.SaveProjectMemory, r).Want(200).JSON(&first)
	}
	snap, err := svc.ProjectMemorySnapshot(ctx, parseUUID(ws), parseUUID(p1), "Browser")
	if err != nil || len(snap.Entries) != 1 {
		t.Fatalf("disabled workspace lost recall: %v %+v", err, snap)
	}
	setEnabled(true)
	complete()
	fx.QueryRow(t, "SELECT count(*) FROM project_memory_job WHERE workspace_id=$1 AND interaction_id IS NOT NULL AND state='waiting_idle'", ws).Scan(&count)
	if count != 1 {
		t.Fatal("reenabling did not resume extraction")
	}
	testutil.Call(t, testHandler.UpdateWorkspace, request("PATCH", map[string]any{"settings": map[string]any{"project_memory_enabled": "false"}})).Want(400)
	for _, value := range []any{0, 49, 2.5, "3", nil} {
		testutil.Call(t, testHandler.UpdateWorkspace, request("PATCH", map[string]any{"settings": map[string]any{"memory_idle_hours": value}})).Want(400)
	}
	// A separate workspace's entries and revisions must survive clearing.
	other := dbfx.Project(t, "Other workspace memory")
	otherMemory := dbfx.Insert(t, "project_memory", testutil.Cols{"workspace_id": testWorkspaceID, "project_id": other, "key": "other", "title": "Other", "summary": "Other", "content": "Keep this", "updated_by": testUserID})
	dbfx.Exec(t, `INSERT INTO project_memory_revision(memory_id,revision,snapshot) VALUES ($1,1,'{"content":"Keep this"}')`, otherMemory)
	dbfx.Cleanup(t, "DELETE FROM project_memory_revision WHERE memory_id=$1", otherMemory)
	testutil.Call(t, testHandler.ClearWorkspaceMemories, request("DELETE", nil)).Want(204)
	for _, table := range []string{"project_memory", "project_memory_job"} {
		fx.QueryRow(t, "SELECT count(*) FROM "+table+" WHERE workspace_id=$1", ws).Scan(&count)
		if count != 0 {
			t.Fatalf("%s not cleared", table)
		}
	}
	fx.QueryRow(t, "SELECT count(*) FROM project_memory_revision WHERE memory_id=$1", first.ID).Scan(&count)
	if count != 0 {
		t.Fatal("revision history not cleared")
	}
	fx.QueryRow(t, "SELECT count(*) FROM project_memory_revision WHERE memory_id=$1", otherMemory).Scan(&count)
	if count != 1 {
		t.Fatal("other workspace history changed")
	}
	fx.QueryRow(t, "SELECT count(*) FROM project_memory WHERE id=$1 AND content='Keep this'", otherMemory).Scan(&count)
	if count != 1 {
		t.Fatal("other workspace memory changed")
	}
	for _, pid := range []string{p1, p2} {
		snap, err = svc.ProjectMemorySnapshot(ctx, parseUUID(ws), parseUUID(pid), "Browser")
		if err != nil || len(snap.Entries) != 0 || snap.Revision != 2 {
			t.Fatalf("cleared snapshot: %v %+v", err, snap)
		}
	}
	task, _ = q.GetAgentTask(ctx, manual.TaskID)
	if task.Status != "cancelled" {
		t.Fatal("manual review not cancelled by clear")
	}
	stale := withURLParams(newRequest("POST", "/api/projects/"+p1+"/memories", body), "id", p1)
	stale.Header.Set("X-Workspace-ID", ws)
	stale.Header.Set("X-Actor-Source", "task_token")
	stale.Header.Set("X-Agent-ID", uuidToString(manager.ID))
	stale.Header.Set("X-Task-ID", uuidToString(manual.TaskID))
	testutil.Call(t, testHandler.SaveProjectMemory, stale).Want(403)
	// Cleanup is idempotent; future runs can still extract when enabled.
	testutil.Call(t, testHandler.ClearWorkspaceMemories, request("DELETE", nil)).Want(204)
	complete()
	fx.QueryRow(t, "SELECT count(*) FROM project_memory_job WHERE workspace_id=$1 AND interaction_id IS NOT NULL AND state='waiting_idle'", ws).Scan(&count)
	if count != 1 {
		t.Fatal("clear unexpectedly disabled extraction")
	}
}

func TestWorkspaceMemoryClearRequiresAdmin(t *testing.T) {
	ws := dbfx.Workspace(t, "Restricted memory", "memory-role-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "member")
	req := withURLParams(newRequest("DELETE", "/api/workspaces/"+ws+"/memories", nil), "id", ws)
	testutil.Call(t, testHandler.ClearWorkspaceMemories, req).Want(403)
	fx.Exec(t, "UPDATE member SET role='admin' WHERE workspace_id=$1 AND user_id=$2", ws, testUserID)
	req = withURLParams(newRequest("DELETE", "/api/workspaces/"+ws+"/memories", nil), "id", ws)
	testutil.Call(t, testHandler.ClearWorkspaceMemories, req).Want(204)
}
