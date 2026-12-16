package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/middleware"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

func TestWorkspaceSharedMemoryLifecycle(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Shared memory", "shared-memory-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "owner")
	runtimeID := fx.Runtime(t, "Memory runtime")
	enableTestMemory(t, fx, ws, runtimeID)
	sourceAgent := fx.Agent(t, "Source Agent", runtimeID)
	p1, p2 := fx.Project(t, "First"), fx.Project(t, "Second")
	q, svc := testHandler.Queries, testHandler.TaskService
	t.Cleanup(func() {
		_ = q.DeleteWorkspaceMemoryData(ctx, parseUUID(ws))
		_, _ = fx.Pool.Exec(ctx, "DELETE FROM agent_task_queue WHERE agent_id IN (SELECT id FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager')", ws)
		_, _ = fx.Pool.Exec(ctx, "DELETE FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager'", ws)
	})
	request := func(method, suffix string, body any) *http.Request {
		r := withURLParams(newRequest(method, "/api/workspaces/"+ws+"/shared-memories"+suffix, body), "id", ws)
		r.Header.Set("X-Workspace-ID", ws)
		return r
	}
	save := testHandler.SharedMemory(testHandler.SaveProjectMemory)
	body := projectmemory.Write{Key: "browser", Title: "Browser", Content: "Use the signed-in browser for testing in all projects.", Summary: "Use MCP", State: "active"}
	var entry projectmemory.Entry
	testutil.Call(t, save, request("POST", "", body)).Want(200).JSON(&entry)
	if entry.Scope != "workspace" {
		t.Fatalf("wrong scope: %+v", entry)
	}
	testutil.Call(t, save, request("POST", "", body)).Want(409)
	for _, pid := range []string{p1, p2, ""} {
		var id pgtype.UUID
		if pid != "" {
			id = parseUUID(pid)
		}
		snap, err := svc.ProjectMemorySnapshot(ctx, parseUUID(ws), id, "browser")
		if err != nil || len(snap.Entries) != 1 || snap.Entries[0].Scope != "workspace" || snap.WorkspaceRevision != 1 {
			t.Fatalf("shared recall for %s: %+v %v", pid, snap, err)
		}
	}
	// A project override applies only in that project.
	local := body
	local.Content = "Use the dedicated test browser in First."
	pr := withURLParams(newRequest("POST", "/api/projects/"+p1+"/memories", local), "id", p1)
	pr.Header.Set("X-Workspace-ID", ws)
	testutil.Call(t, testHandler.SaveProjectMemory, pr).Want(200)
	snap, err := svc.ProjectMemorySnapshot(ctx, parseUUID(ws), parseUUID(p1), "browser")
	if err != nil || len(snap.Entries) != 1 || snap.Entries[0].Scope != "project" || strings.Contains(snap.Summary, "all projects") {
		t.Fatalf("project precedence: %+v %v", snap, err)
	}
	// Shared edits keep one canonical row and enforce optimistic concurrency.
	body.ExpectedRevision = entry.Revision
	body.Content = "Use MCP with the authenticated browser for all projects."
	update := withURLParams(request("PUT", "/"+entry.ID, body), "memoryId", entry.ID)
	testutil.Call(t, save, update).Want(200).JSON(&entry)
	testutil.Call(t, save, withURLParams(request("PUT", "/"+entry.ID, body), "memoryId", entry.ID)).Want(409)
	var list struct {
		Entries  []projectmemory.Entry `json:"entries"`
		Revision int64                 `json:"revision"`
	}
	testutil.Call(t, testHandler.SharedMemory(testHandler.ListProjectMemories), request("GET", "", nil)).Want(200).JSON(&list)
	if len(list.Entries) != 1 || list.Revision != 2 {
		t.Fatalf("shared versions: %+v", list)
	}
	// An unrelated workspace cannot read or edit an entry, even for a common member.
	other := dbfx.Workspace(t, "Other", "shared-other-"+time.Now().Format("150405.000000000"))
	fx.Member(t, other, testUserID, "member")
	foreign := withURLParams(request("GET", "/"+entry.ID, nil), "id", other, "memoryId", entry.ID)
	testutil.Call(t, testHandler.SharedMemory(testHandler.GetProjectMemory), foreign).Want(404)
	// Manual shared jobs use the same manager and no project or delivery target.
	var job db.ProjectMemoryJob
	testutil.Call(t, testHandler.SharedMemory(testHandler.RequestProjectMemory), request("POST", "/requests", map[string]string{"request": "All projects must retain the authenticated browser session"})).Want(202).JSON(&job)
	if job.ProjectID.Valid {
		t.Fatal("shared request acquired a project")
	}
	if err = svc.TickProjectMemory(ctx); err != nil {
		t.Fatal(err)
	}
	job, err = q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: job.ID})
	if err != nil || !job.TaskID.Valid {
		t.Fatalf("dispatch: %v %+v", err, job)
	}
	task, err := q.GetAgentTask(ctx, job.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.IssueID.Valid || task.ChatSessionID.Valid {
		t.Fatal("shared job has issue delivery")
	}
	run, ok := projectmemory.ParseRun(task.Context)
	if !ok || run.ProjectID != "" || run.WorkspaceID != ws {
		t.Fatalf("context: %+v", run)
	}
	runtime, err := q.GetAgentRuntime(ctx, parseUUID(runtimeID))
	if err != nil {
		t.Fatal(err)
	}
	claim := request("POST", "", nil)
	claim.Header.Set("X-Client-Capabilities", protocol.DaemonCapabilityProjectMemoryV1+","+protocol.DaemonCapabilityWorkspaceMemoryV1)
	response, _, _, _, _, failure := testHandler.buildClaimedTaskResponse(claim, &task, runtime, runtimeID, ws)
	if failure != nil || response.ProjectID != "" || response.MemoryJobID == "" || len(response.PluginHookTools) > 0 {
		t.Fatalf("shared claim: %+v %+v", response, failure)
	}
	token := func(r *http.Request) *http.Request {
		r.Header.Set("X-Actor-Source", "task_token")
		r.Header.Set("X-Task-ID", uuidToString(task.ID))
		r.Header.Set("X-Agent-ID", uuidToString(task.AgentID))
		return r
	}
	testutil.Call(t, testHandler.SharedMemory(testHandler.ProjectMemorySources), withURLParams(token(request("GET", "/jobs/"+run.JobID+"/sources", nil)), "jobId", run.JobID)).Want(200)
	body.Key = "shared-second"
	body.ExpectedRevision = 0
	body.Title = "Shared second"
	body.Sources = nil
	testutil.Call(t, save, token(request("POST", "", body))).Want(200)
	blocked := middleware.MemoryTaskAccess(q)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("out-of-scope handler reached") }))
	bad := token(request("POST", "", nil))
	bad.URL.Path = "/api/projects/" + p1 + "/memories"
	testutil.Call(t, blocked.ServeHTTP, bad).Want(403)
	bad = token(request("POST", "", nil))
	bad.URL.Path = "/api/workspaces/" + other + "/shared-memories"
	testutil.Call(t, blocked.ServeHTTP, bad).Want(403)
	// Ordinary task tokens cannot write shared memories.
	ordinary := fx.Task(t, sourceAgent, testutil.Cols{"runtime_id": runtimeID, "status": "running"})
	denied := token(request("POST", "", body))
	denied.Header.Set("X-Task-ID", ordinary)
	denied.Header.Set("X-Agent-ID", sourceAgent)
	testutil.Call(t, save, denied).Want(403)
	// Shared deletion does not delete the project override; clearing removes both.
	testutil.Call(t, testHandler.SharedMemory(testHandler.DeleteProjectMemory), withURLParams(request("DELETE", "/"+entry.ID+"?revision=2", nil), "memoryId", entry.ID)).Want(204)
	snap, err = svc.ProjectMemorySnapshot(ctx, parseUUID(ws), parseUUID(p1), "browser")
	if err != nil || snap.Entries[0].Scope != "project" {
		t.Fatalf("override deleted: %+v %v", snap, err)
	}
	testutil.Call(t, testHandler.ClearWorkspaceMemories, request("DELETE", "", nil)).Want(204)
	snap, err = svc.ProjectMemorySnapshot(ctx, parseUUID(ws), parseUUID(p2), "browser")
	if err != nil || len(snap.Entries) != 0 || snap.WorkspaceRevision != 5 {
		t.Fatalf("clear shared recall: %+v %v", snap, err)
	}
	denied = token(request("POST", "", body))
	testutil.Call(t, save, denied).Want(403)
}

func TestWorkspaceSharedMemoryRecallBudget(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Recall budget", "recall-budget-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	project := fx.Project(t, "Project")
	for i := 0; i < 9; i++ {
		fx.Insert(t, "project_memory", testutil.Cols{"workspace_id": ws, "project_id": project, "key": fmt.Sprintf("topic-%d", i), "title": "Project topic", "summary": "Local convention", "content": "Project detail", "curated": true, "updated_by": testUserID})
	}
	shared := fx.Insert(t, "project_memory", testutil.Cols{"workspace_id": ws, "key": "shared", "title": "Shared topic", "summary": "Workspace convention", "content": "Shared detail", "curated": true, "updated_by": testUserID})
	snapshot, err := testHandler.TaskService.ProjectMemorySnapshot(ctx, parseUUID(ws), parseUUID(project), "topic")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range snapshot.Entries {
		if entry.ID == shared {
			found = true
		}
	}
	if !found || len(snapshot.Entries) > 8 {
		t.Fatalf("shared memory crowded out: %+v", snapshot)
	}
}
