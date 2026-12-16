package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/middleware"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

func TestProjectMemoryLifecycle(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Memory tests", "memory-test-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "owner")
	runtimeID := fx.Runtime(t, "Memory runtime")
	fx.Exec(t, "UPDATE workspace SET settings = COALESCE(settings,'{}'::jsonb) || jsonb_build_object('project_memory_enabled', true, 'memory_manager_runtime_id', $2::text) WHERE id=$1", ws, runtimeID)
	sourceAgentID := fx.Agent(t, "Source agent", runtimeID, testutil.Cols{"model": "memory-test-model"})
	pid := fx.Project(t, "Memory project")
	issueID := fx.Issue(t, "Database lookup", testutil.Cols{"project_id": pid})
	source := fx.Task(t, sourceAgentID, testutil.Cols{"runtime_id": runtimeID, "issue_id": issueID, "status": "completed", "originator_user_id": testUserID, "accountable_user_id": testUserID, "result": `{"output":"Verified parameterized database query"}`})
	messageID := fx.Insert(t, "task_message", testutil.Cols{"task_id": source, "seq": 1, "type": "tool_call", "tool": "database_query", "input": `{"sql":"SELECT id FROM records WHERE id = :id","password":"secret-value"}`, "output": "id=42"})
	svc := testHandler.TaskService
	q := testHandler.Queries
	// Rows created by the product are cleaned up before fixture owner rows.
	t.Cleanup(func() {
		_, _ = fx.Pool.Exec(ctx, "DELETE FROM task_message WHERE task_id IN (SELECT id FROM agent_task_queue WHERE agent_id IN (SELECT id FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager'))", ws)
		_, _ = fx.Pool.Exec(ctx, "DELETE FROM agent_task_queue WHERE agent_id IN (SELECT id FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager')", ws)
		_ = q.DeleteWorkspaceMemoryData(ctx, parseUUID(ws))
		_, _ = fx.Pool.Exec(ctx, "DELETE FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager'", ws)
	})
	manager, err := svc.EnsureMemoryManager(ctx, parseUUID(ws))
	if err != nil {
		t.Fatal(err)
	}
	if !manager.ID.Valid || manager.RuntimeID != parseUUID(runtimeID) {
		t.Fatalf("manager did not bind the selected runtime: %+v", manager)
	}
	if manager.Model.String != "" || manager.Name != "Memory Manager" || manager.SystemKey.String != "project_memory_manager" {
		t.Fatalf("manager must use built-in defaults, not copied agent config: %+v", manager)
	}
	again, err := svc.EnsureMemoryManager(ctx, parseUUID(ws))
	if err != nil || again.ID != manager.ID || again.RuntimeID != parseUUID(runtimeID) {
		t.Fatalf("stable manager identity: %v %+v", err, again)
	}
	sourceTask, err := q.GetAgentTask(ctx, parseUUID(source))
	if err != nil {
		t.Fatal(err)
	}
	if err = service.SettleTerminalTaskState(ctx, q, sourceTask, sourceTask); err != nil {
		t.Fatal(err)
	}
	var count int
	fx.QueryRow(t, "SELECT count(*) FROM project_memory_job WHERE source_task_id=$1", source).Scan(&count)
	if count != 0 {
		t.Fatalf("task completion created a review: %d", count)
	}
	ageMemoryEvidence(t, fx, ws)
	if err = svc.ScanIdleMemories(ctx); err != nil {
		t.Fatal(err)
	}
	if err = svc.ScanIdleMemories(ctx); err != nil {
		t.Fatal(err)
	}
	fx.QueryRow(t, "SELECT count(*) FROM project_memory_job WHERE workspace_id=$1", ws).Scan(&count)
	if count != 1 {
		t.Fatalf("interaction coalescing: %d", count)
	}
	param := func(r *http.Request, name, value string) *http.Request {
		return withURLParams(r, "id", pid, name, value)
	}
	request := func(method, path string, body any) *http.Request {
		r := newRequest(method, path, body)
		r.Header.Set("X-Workspace-ID", ws)
		return param(r, "id", pid)
	}
	base := "/api/projects/" + pid + "/memories"
	var manual db.ProjectMemoryJob
	testutil.Call(t, testHandler.RequestProjectMemory, request("POST", base+"/requests", map[string]string{"request": "Remember to test using MCP in the signed-in browser"})).Want(202).JSON(&manual)
	if err = svc.TickProjectMemory(ctx); err != nil {
		t.Fatal(err)
	}
	manual, err = q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: manual.ID})
	if err != nil || !manual.TaskID.Valid {
		t.Fatalf("manual request not prioritized: %v %+v", err, manual)
	}
	task, err := q.GetAgentTask(ctx, manual.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.IssueID.Valid || task.ChatSessionID.Valid || task.AutopilotRunID.Valid {
		t.Fatal("memory review has a delivery target")
	}
	if err = svc.TickProjectMemory(ctx); err != nil {
		t.Fatal(err)
	}
	fx.QueryRow(t, "SELECT count(*) FROM agent_task_queue WHERE agent_id=$1", manager.ID).Scan(&count)
	if count != 1 {
		t.Fatalf("duplicate dispatch: %d", count)
	}
	// The daemon receives a dedicated review, with no tools that can publish comments.
	rt, err := q.GetAgentRuntime(ctx, parseUUID(runtimeID))
	if err != nil {
		t.Fatal(err)
	}
	claim := request("POST", "/api/daemon/claim", nil)
	claim.Header.Set("X-Client-Capabilities", protocol.DaemonCapabilityProjectMemoryV1+","+protocol.DaemonCapabilityWorkspaceMemoryV1)
	response, _, _, _, _, failure := testHandler.buildClaimedTaskResponse(claim, &task, rt, runtimeID, ws)
	if failure != nil {
		t.Fatalf("memory claim failed: %+v", failure)
	}
	if response.MemoryJobID == "" || response.IssueID != "" || len(response.PluginHookTools) != 0 || response.ProjectID != pid {
		t.Fatalf("invalid review payload: %+v", response)
	}
	// Automatic task credentials cannot publish issue comments.
	tokenRequest := request("POST", "/api/issues/"+issueID+"/comments", nil)
	tokenRequest.Header.Set("X-Actor-Source", "task_token")
	tokenRequest.Header.Set("X-Task-ID", uuidToString(task.ID))
	tokenRequest.Header.Set("X-Agent-ID", uuidToString(manager.ID))
	restricted := middleware.MemoryTaskAccess(q)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("comment handler reached") }))
	testutil.Call(t, restricted.ServeHTTP, tokenRequest).Want(403)
	entryBody := projectmemory.Write{Key: "browser-testing", Title: "Browser testing", Summary: "Use authenticated MCP browser", Content: "Use MCP to operate the user's signed-in browser during testing.", Keywords: "browser testing", State: "active", Sources: []projectmemory.Source{{TaskID: source, MessageID: messageID, Note: "Validated browser workflow"}}}
	var entry projectmemory.Entry
	testutil.Call(t, testHandler.SaveProjectMemory, request("POST", base, entryBody)).Want(200).JSON(&entry)
	if len(entry.Sources) != 0 {
		t.Fatalf("client-supplied provenance was accepted: %+v", entry.Sources)
	}
	if !entry.Curated || entry.Revision != 1 {
		t.Fatal("human write lost provenance")
	}
	entryBody.Content = "Keep the existing authenticated browser session."
	entryBody.ExpectedRevision = 1
	update := param(request("PUT", base+"/"+entry.ID, entryBody), "memoryId", entry.ID)
	testutil.Call(t, testHandler.SaveProjectMemory, update).Want(200).JSON(&entry)
	testutil.Call(t, testHandler.SaveProjectMemory, param(request("PUT", base+"/"+entry.ID, entryBody), "memoryId", entry.ID)).Want(409)
	snap, err := svc.ProjectMemorySnapshot(ctx, parseUUID(ws), parseUUID(pid), "browser testing")
	if err != nil || snap.Revision != 2 || len(snap.Entries) != 1 {
		t.Fatalf("snapshot: %v %+v", err, snap)
	}
	recalled, err := json.Marshal(snap)
	if err != nil || strings.Contains(string(recalled), issueID) || strings.Contains(string(recalled), source) || strings.Contains(string(recalled), messageID) || strings.Contains(string(recalled), `"sources"`) {
		t.Fatalf("historical execution references leaked into recall: %v %s", err, recalled)
	}
	// Submit and complete without creating issue output or another review event.
	finish := param(request("POST", base+"/jobs/"+uuidToString(manual.ID)+"/finish", nil), "jobId", uuidToString(manual.ID))
	finish.Header.Set("X-Actor-Source", "task_token")
	finish.Header.Set("X-Task-ID", uuidToString(task.ID))
	finish.Header.Set("X-Agent-ID", uuidToString(manager.ID))
	testutil.Call(t, testHandler.FinishProjectMemory, finish).Want(200)
	fx.Exec(t, "UPDATE agent_task_queue SET status='running',started_at=now() WHERE id=$1", task.ID)
	if _, _, err = svc.CompleteTaskWithTransition(ctx, task.ID, []byte(`{"output":"Memory updated"}`), "", "", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	fx.QueryRow(t, "SELECT count(*) FROM comment WHERE issue_id=$1", issueID).Scan(&count)
	if count != 0 {
		t.Fatal("review posted an issue comment")
	}
	fx.QueryRow(t, "SELECT count(*) FROM project_memory_job WHERE source_task_id=$1", task.ID).Scan(&count)
	if count != 0 {
		t.Fatal("review recursively queued itself")
	}
	if err = svc.TickProjectMemory(ctx); err != nil {
		t.Fatal(err)
	}
	jobs, err := q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws), ProjectID: parseUUID(pid)})
	if err != nil {
		t.Fatal(err)
	}
	var auto db.ListProjectMemoryJobsRow
	for _, j := range jobs {
		if j.Request == "" {
			auto = j
		}
	}
	for _, j := range jobs {
		if j.ID == manual.ID {
			if j.State != "completed" || !j.ResultAvailable {
				t.Fatalf("receipt was not settled: %+v", j)
			}
			changes, _ := json.Marshal(j.Changes)
			if string(changes) != "[]" {
				t.Fatalf("human writes attributed to review: %s", changes)
			}
		}
	}
	if auto.State != "running" {
		t.Fatalf("automatic review not dispatched: %+v", auto)
	}
	autoRequest := func(method, path string, body any) *http.Request {
		r := request(method, path, body)
		r.Header.Set("X-Actor-Source", "task_token")
		r.Header.Set("X-Agent-ID", uuidToString(manager.ID))
		r.Header.Set("X-Task-ID", uuidToString(auto.TaskID))
		return r
	}
	entryBody.ExpectedRevision = 2
	testutil.Call(t, testHandler.SaveProjectMemory, param(autoRequest("PUT", base+"/"+entry.ID, entryBody), "memoryId", entry.ID)).Want(409)
	var material map[string]any
	testutil.Call(t, testHandler.ProjectMemorySources, param(autoRequest("GET", base+"/jobs/"+uuidToString(auto.ID)+"/sources", nil), "jobId", uuidToString(auto.ID))).Want(200).JSON(&material)
	data, _ := json.Marshal(material)
	if strings.Contains(string(data), "secret-value") || !strings.Contains(string(data), "SELECT id FROM records") {
		t.Fatalf("source redaction lost SQL or exposed credentials: %s", data)
	}
	testutil.Call(t, testHandler.DeleteProjectMemory, param(request("DELETE", base+"/"+entry.ID+"?revision=2", nil), "memoryId", entry.ID)).Want(204)
	testutil.Call(t, testHandler.SaveProjectMemory, request("POST", base, projectmemory.Write{Key: entryBody.Key, Title: "Recreated", Content: "Must stay deleted"})).Want(409)
	snap, err = svc.ProjectMemorySnapshot(ctx, parseUUID(ws), parseUUID(pid), "browser")
	if err != nil || snap.Revision != 3 || len(snap.Entries) != 0 || strings.Contains(snap.Summary, "Browser testing") {
		t.Fatalf("deleted memory injected: %v %+v", err, snap)
	}
	// An unfinished review reuses its prepared material with a fresh task identity.
	prepared, err := q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: auto.ID})
	if err != nil {
		t.Fatal(err)
	}
	previous := auto.TaskID
	for attempt := 1; attempt <= 3; attempt++ {
		fx.Exec(t, "UPDATE agent_task_queue SET status='failed',error='test review interruption' WHERE id=$1", previous)
		if err = svc.TickProjectMemory(ctx); err != nil {
			t.Fatal(err)
		}
		job, e := q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: auto.ID})
		if e != nil {
			t.Fatal(e)
		}
		if attempt == 3 {
			if job.State != "failed" || job.Attempts != 3 {
				t.Fatalf("retry ceiling: %+v", job)
			}
			break
		}
		if job.State != "pending" || job.Attempts != int32(attempt) {
			t.Fatalf("durable retry: %+v", job)
		}
		fx.Exec(t, "UPDATE project_memory_job SET available_at=now()-interval '1 second' WHERE id=$1", job.ID)
		if err = svc.TickProjectMemory(ctx); err != nil {
			t.Fatal(err)
		}
		job, e = q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: auto.ID})
		if e != nil {
			t.Fatal(e)
		}
		if string(job.SourcePayload) != string(prepared.SourcePayload) || job.SourceEndAt != prepared.SourceEndAt || job.SourceEndID != prepared.SourceEndID {
			t.Fatal("retry changed its evidence batch")
		}
		if job.TaskID == previous || job.State != "running" {
			t.Fatalf("retry did not get a fresh task: %+v", job)
		}
		previous = job.TaskID
	}
	var retried db.ProjectMemoryJob
	testutil.Call(t, testHandler.RetryProjectMemory, param(request("POST", base+"/jobs/"+uuidToString(auto.ID)+"/retry", nil), "jobId", uuidToString(auto.ID))).Want(202).JSON(&retried)
	if retried.State != "waiting_idle" || retried.Attempts != 0 || retried.TaskID.Valid || string(retried.SourcePayload) != string(prepared.SourcePayload) {
		t.Fatalf("manual retry: %+v", retried)
	}
	foreignProject := fx.Project(t, "Other project")
	entryBody.ExpectedRevision = 0
	foreignRequest := newRequest("POST", "/api/projects/"+foreignProject+"/memories", entryBody)
	foreignRequest.Header.Set("X-Workspace-ID", ws)
	var foreignEntry projectmemory.Entry
	testutil.Call(t, testHandler.SaveProjectMemory, withURLParam(foreignRequest, "id", foreignProject)).Want(200).JSON(&foreignEntry)
	if len(foreignEntry.Sources) != 0 {
		t.Fatalf("client attached sources from another project: %+v", foreignEntry.Sources)
	}

}

func TestProjectMemoryCount(t *testing.T) {
	ws := dbfx.Workspace(t, "Memory counts", "memory-count-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "owner")
	pid := fx.Project(t, "Counted project")
	other := fx.Project(t, "Other project")
	request := func() *http.Request {
		r := newRequest("GET", "/api/projects/"+pid+"/memories/count", nil)
		r.Header.Set("X-Workspace-ID", ws)
		return withURLParam(r, "id", pid)
	}
	var out struct {
		Count int64 `json:"count"`
	}
	testutil.Call(t, testHandler.CountProjectMemories, request()).Want(200).JSON(&out)
	if out.Count != 0 {
		t.Fatalf("empty project count: %d", out.Count)
	}
	for _, state := range []string{"active", "candidate", "deleted"} {
		fx.Insert(t, "project_memory", testutil.Cols{"workspace_id": ws, "project_id": pid, "key": state, "title": state, "summary": "", "content": "test", "state": state, "updated_by": testUserID})
	}
	fx.Insert(t, "project_memory", testutil.Cols{"workspace_id": ws, "project_id": other, "key": "other", "title": "Other", "summary": "", "content": "test", "updated_by": testUserID})
	testutil.Call(t, testHandler.CountProjectMemories, request()).Want(200).JSON(&out)
	if out.Count != 2 {
		t.Fatalf("count must include active and candidate memories only in this project: %d", out.Count)
	}
}

func TestProjectMemoryPreviewAndEditingDeletedIssueSource(t *testing.T) {
	ws := dbfx.Workspace(t, "Memory preview", "memory-preview-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "owner")
	pid := fx.Project(t, "Project with memory")
	emptyID := fx.Project(t, "Empty project")
	runtimeID := fx.Runtime(t, "Memory runtime")
	agentID := fx.Agent(t, "Agent", runtimeID)
	issueID := fx.Issue(t, "Old test", testutil.Cols{"project_id": pid})
	taskID := fx.Task(t, agentID, testutil.Cols{"runtime_id": runtimeID, "issue_id": issueID, "status": "completed"})
	sources := []projectmemory.Source{{TaskID: taskID, IssueID: issueID, Note: "User preference"}}
	sourceJSON, _ := json.Marshal(sources)
	content := strings.Repeat("完整的项目记忆。", 50)
	memoryID := fx.Insert(t, "project_memory", testutil.Cols{"workspace_id": ws, "project_id": pid, "summary": "", "key": "report", "title": "Report", "content": content, "state": "active", "sources": string(sourceJSON), "updated_by": testUserID})
	fx.Insert(t, "project_memory", testutil.Cols{"workspace_id": ws, "project_id": pid, "summary": "", "key": "deleted", "title": "Deleted", "content": "Deleted memory", "state": "deleted", "curated": true, "updated_by": testUserID})
	t.Cleanup(func() { fx.Exec(t, "DELETE FROM project_memory_revision WHERE memory_id=$1", memoryID) })
	request := func(method, path string, body any) *http.Request {
		r := newRequest(method, path, body)
		r.Header.Set("X-Workspace-ID", ws)
		return r
	}
	var list struct {
		Projects []ProjectResponse `json:"projects"`
	}
	testutil.Call(t, testHandler.ListProjects, request("GET", "/api/projects", nil)).Want(200).JSON(&list)
	if len(list.Projects) != 2 {
		t.Fatalf("project scope: %+v", list.Projects)
	}
	for _, project := range list.Projects {
		if project.MemoryPreview == nil {
			t.Fatal("missing preview")
		}
		if project.ID == pid && *project.MemoryPreview != string([]rune(content)[:240]) {
			t.Fatalf("preview: %s", *project.MemoryPreview)
		}
		if project.ID == emptyID && *project.MemoryPreview != "" {
			t.Fatalf("empty project preview: %s", *project.MemoryPreview)
		}
	}
	fx.Exec(t, "DELETE FROM issue WHERE id=$1", issueID)
	write := projectmemory.Write{Key: "report", Title: "Updated", Content: "Updated report", Summary: "Updated report", State: "active", ExpectedRevision: 1, Sources: sources}
	var updated projectmemory.Entry
	testutil.Call(t, testHandler.SaveProjectMemory, withURLParams(request("PUT", "/api/projects/"+pid+"/memories/"+memoryID, write), "id", pid, "memoryId", memoryID)).Want(200).JSON(&updated)
	sources[0].Note = ""
	if updated.Revision != 2 || len(updated.Sources) != 1 || updated.Sources[0] != sources[0] {
		t.Fatalf("preserved provenance: %+v", updated)
	}
}
