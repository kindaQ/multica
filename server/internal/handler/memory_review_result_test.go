package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

func TestMemoryReviewResults(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Review results", "review-results-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "owner")
	runtime := fx.Runtime(t, "Runtime")
	enableTestMemory(t, fx, ws, runtime)
	manager := fx.Agent(t, "Memory Manager", runtime, testutil.Cols{"system_key": projectmemory.ManagerKey})
	q := testHandler.Queries
	t.Cleanup(func() { _ = q.DeleteWorkspaceMemoryData(ctx, parseUUID(ws)) })
	job := fx.Insert(t, "project_memory_job", testutil.Cols{"workspace_id": ws, "requested_by": testUserID, "request": "Remember browser testing", "state": "running", "result_available": true})
	runContext, _ := json.Marshal(projectmemory.RunContext{Type: projectmemory.Purpose, WorkspaceID: ws, JobID: job})
	task := fx.Task(t, manager, testutil.Cols{"runtime_id": runtime, "status": "running", "context": string(runContext)})
	fx.Exec(t, "UPDATE project_memory_job SET task_id=$1 WHERE id=$2", task, job)
	request := func(method string, body any, params ...string) *http.Request {
		r := withURLParams(newRequest(method, "/memories", body), append([]string{"id", ws}, params...)...)
		r.Header.Set("X-Workspace-ID", ws)
		r.Header.Set("X-Actor-Source", "task_token")
		r.Header.Set("X-Agent-ID", manager)
		r.Header.Set("X-Task-ID", task)
		return r
	}
	write := projectmemory.Write{Key: "browser", Title: "Browser testing", Content: "Use authenticated browser", State: "active"}
	var entry projectmemory.Entry
	testutil.Call(t, testHandler.SharedMemory(testHandler.SaveProjectMemory), request("POST", write)).Want(200).JSON(&entry)
	write.ExpectedRevision = entry.Revision
	write.Content = "Use MCP with the authenticated browser"
	testutil.Call(t, testHandler.SharedMemory(testHandler.SaveProjectMemory), request("PUT", write, "memoryId", entry.ID)).Want(200).JSON(&entry)
	testutil.Call(t, testHandler.SharedMemory(testHandler.FinishProjectMemory), request("POST", nil, "jobId", job)).Want(200)
	rows, err := q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
	if err != nil || len(rows) != 1 {
		t.Fatalf("reviews: %v %+v", err, rows)
	}
	body, _ := json.Marshal(rows[0])
	var result struct {
		SourceKind      string `json:"source_kind"`
		ResultAvailable bool   `json:"result_available"`
		Changes         []struct {
			Title         string  `json:"title"`
			Action        string  `json:"action"`
			BeforeContent *string `json:"before_content"`
			AfterContent  *string `json:"after_content"`
		} `json:"changes"`
		Run *struct {
			ID string `json:"id"`
		} `json:"run"`
	}
	if err = json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if !result.ResultAvailable || result.SourceKind != "manual" || result.Run == nil || result.Run.ID != task || len(result.Changes) != 1 || result.Changes[0].Action != "created" || result.Changes[0].Title != "Browser testing" {
		t.Fatalf("review outcome: %s", body)
	}
	// The same entry updated twice in a later run is one updated memory.
	next := fx.Insert(t, "project_memory_job", testutil.Cols{"workspace_id": ws, "requested_by": testUserID, "request": "Update browser testing", "state": "running"})
	runContext, _ = json.Marshal(projectmemory.RunContext{Type: projectmemory.Purpose, WorkspaceID: ws, JobID: next})
	task = fx.Task(t, manager, testutil.Cols{"runtime_id": runtime, "status": "running", "context": string(runContext)})
	fx.Exec(t, "UPDATE project_memory_job SET task_id=$1 WHERE id=$2", task, next)
	for range 2 {
		write.ExpectedRevision = entry.Revision
		write.Content = "Use the signed-in browser for tests"
		testutil.Call(t, testHandler.SharedMemory(testHandler.SaveProjectMemory), request("PUT", write, "memoryId", entry.ID)).Want(200).JSON(&entry)
	}
	rows, err = q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
	if err != nil {
		t.Fatal(err)
	}
	body, _ = json.Marshal(rows[0])
	_ = json.Unmarshal(body, &result)
	if len(result.Changes) != 1 || result.Changes[0].Action != "updated" || result.Changes[0].BeforeContent == nil || *result.Changes[0].BeforeContent != "Use MCP with the authenticated browser" || result.Changes[0].AfterContent == nil || *result.Changes[0].AfterContent != "Use the signed-in browser for tests" {
		t.Fatalf("updated outcome: %s", body)
	}
	deletion := request("DELETE", nil, "memoryId", entry.ID)
	deletion.URL.RawQuery = "revision=" + strconv.FormatInt(entry.Revision, 10)
	testutil.Call(t, testHandler.SharedMemory(testHandler.DeleteProjectMemory), deletion).Want(204)
	rows, err = q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
	if err != nil {
		t.Fatal(err)
	}
	body, _ = json.Marshal(rows[0])
	_ = json.Unmarshal(body, &result)
	if len(result.Changes) != 1 || result.Changes[0].Action != "deleted" {
		t.Fatalf("deletion outcome: %s", body)
	}
}

func TestMemoryReviewHistoricalSource(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Historical source", "history-source-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	runtime := fx.Runtime(t, "Runtime")
	enableTestMemory(t, fx, ws, runtime)
	agent := fx.Agent(t, "Source Agent", runtime)
	chat := fx.ChatSession(t, agent, testutil.Cols{"title": "Browser conversation"})
	source := fx.Task(t, agent, testutil.Cols{"runtime_id": runtime, "chat_session_id": chat, "status": "completed"})
	task := fx.Task(t, agent, testutil.Cols{"runtime_id": runtime, "status": "completed", "result": `{"output":"No reusable knowledge in this conversation"}`})
	fx.Insert(t, "project_memory_job", testutil.Cols{"workspace_id": ws, "requested_by": testUserID, "source_task_id": source, "task_id": task, "state": "completed", "created_at": time.Now().Add(-24 * time.Hour)})
	rows, err := testHandler.Queries.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
	if err != nil || len(rows) != 1 {
		t.Fatalf("reviews: %v %+v", err, rows)
	}
	if rows[0].SourceTitle != "Browser conversation" || rows[0].SourceKind != "chat" || rows[0].ResultText != "No reusable knowledge in this conversation" || rows[0].ResultAvailable || time.Since(rows[0].ExecutedAt.Time) > time.Minute {
		t.Fatalf("historical review: %+v", rows[0])
	}
}
