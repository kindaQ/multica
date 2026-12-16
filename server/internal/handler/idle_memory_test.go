package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

// enableTestMemory turns memory on for a test workspace. Memory is off by
// default in production, so tests that exercise extraction must opt in.
func enableTestMemory(t *testing.T, fx *testutil.Fixture, ws, runtimeID string) {
	t.Helper()
	fx.Exec(t, "UPDATE workspace SET settings = COALESCE(settings,'{}'::jsonb) || jsonb_build_object('project_memory_enabled', true, 'memory_manager_runtime_id', $2::text) WHERE id=$1", ws, runtimeID)
}

func ageMemoryEvidence(t *testing.T, fx *testutil.Fixture, ws string) {
	t.Helper()
	fx.Exec(t, "UPDATE workspace SET memory_auto_after='epoch' WHERE id=$1", ws)
	fx.Exec(t, "UPDATE memory_interaction SET processed_at='epoch' WHERE workspace_id=$1 AND processed_id='00000000-0000-0000-0000-000000000000'", ws)
	fx.Exec(t, "UPDATE issue SET updated_at=now()-interval '4 hours' WHERE workspace_id=$1", ws)
	fx.Exec(t, "UPDATE comment SET updated_at=now()-interval '4 hours' WHERE issue_id IN (SELECT id FROM issue WHERE workspace_id=$1)", ws)
	fx.Exec(t, "UPDATE chat_message SET created_at=now()-interval '4 hours' WHERE chat_session_id IN (SELECT id FROM chat_session WHERE workspace_id=$1)", ws)
	fx.Exec(t, "UPDATE task_message SET created_at=now()-interval '4 hours' WHERE task_id IN (SELECT t.id FROM agent_task_queue t JOIN agent a ON a.id=t.agent_id WHERE a.workspace_id=$1)", ws)
	fx.Exec(t, "UPDATE agent_task_queue SET created_at=now()-interval '4 hours',completed_at=now()-interval '4 hours' WHERE agent_id IN (SELECT id FROM agent WHERE workspace_id=$1)", ws)
}

func TestIdleMemoryIncrementalLifecycle(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Idle memory", "idle-memory-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "owner")
	runtime := fx.Runtime(t, "Memory runtime")
	enableTestMemory(t, fx, ws, runtime)
	sourceAgent := fx.Agent(t, "Source Agent", runtime)
	chat := fx.ChatSession(t, sourceAgent)
	first := fx.Insert(t, "chat_message", testutil.Cols{"chat_session_id": chat, "role": "user", "content": "Use the existing browser session."})
	q, svc := testHandler.Queries, testHandler.TaskService
	t.Cleanup(func() {
		_ = q.DeleteWorkspaceMemoryData(ctx, parseUUID(ws))
		fx.Exec(t, "DELETE FROM agent_task_queue WHERE agent_id IN (SELECT id FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager')", ws)
		fx.Exec(t, "DELETE FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager'", ws)
	})
	scan := func() {
		t.Helper()
		if err := svc.ScanIdleMemories(ctx); err != nil {
			t.Fatal(err)
		}
	}
	dispatch := func() {
		t.Helper()
		if err := svc.TickProjectMemory(ctx); err != nil {
			t.Fatal(err)
		}
	}
	jobs := func() []db.ListProjectMemoryJobsRow {
		t.Helper()
		rows, err := q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	scan()
	scan()
	dispatch()
	rows := jobs()
	if len(rows) != 1 || rows[0].State != "waiting_idle" {
		t.Fatalf("idle waiting: %+v", rows)
	}
	delta := time.Until(rows[0].AvailableAt.Time)
	if delta < 179*time.Minute || delta > 181*time.Minute {
		t.Fatalf("default delay: %v", delta)
	}
	active := fx.Task(t, sourceAgent, testutil.Cols{"runtime_id": runtime, "chat_session_id": chat, "status": "running"})
	ageMemoryEvidence(t, fx, ws)
	scan()
	dispatch()
	if jobs()[0].State != "waiting_idle" {
		t.Fatal("active conversation dispatched")
	}
	fx.Exec(t, "UPDATE agent_task_queue SET status='completed' WHERE id=$1", active)
	scan()
	// A message arriving after the scan postpones dispatch immediately.
	second := fx.Insert(t, "chat_message", testutil.Cols{"chat_session_id": chat, "role": "user", "content": "Also retain the selected browser profile."})
	dispatch()
	if jobs()[0].State != "waiting_idle" {
		t.Fatal("recent message did not defer dispatch")
	}
	ageMemoryEvidence(t, fx, ws)
	scan()
	dispatch()
	job, err := q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: jobs()[0].ID})
	if err != nil || job.State != "running" {
		t.Fatalf("idle dispatch: %v %+v", err, job)
	}
	var evidence []projectmemory.Evidence
	_ = json.Unmarshal(job.SourcePayload, &evidence)
	if len(evidence) != 3 {
		t.Fatalf("combined conversation: %s", job.SourcePayload)
	}
	// New evidence during extraction belongs to the following batch.
	third := fx.Insert(t, "chat_message", testutil.Cols{"chat_session_id": chat, "role": "user", "content": "Use MCP for the final verification."})
	finish := withURLParams(newRequest("POST", "/finish", map[string]string{"summary": "Use existing browser session and selected profile."}), "id", ws, "jobId", uuidToString(job.ID))
	finish.Header.Set("X-Workspace-ID", ws)
	finish.Header.Set("X-Actor-Source", "task_token")
	finish.Header.Set("X-Task-ID", uuidToString(job.TaskID))
	task, _ := q.GetAgentTask(ctx, job.TaskID)
	finish.Header.Set("X-Agent-ID", uuidToString(task.AgentID))
	testutil.Call(t, testHandler.SharedMemory(testHandler.FinishProjectMemory), finish).Want(200)
	fx.Exec(t, "UPDATE agent_task_queue SET status='completed' WHERE id=$1", job.TaskID)
	dispatch()
	scan()
	rows = jobs()
	if len(rows) != 2 {
		t.Fatalf("incremental pending job: %+v", rows)
	}
	// Move only the new event past the idle threshold, preserving chronological order.
	fx.Exec(t, "UPDATE memory_interaction SET processed_at=processed_at-interval '1 hour' WHERE workspace_id=$1", ws)
	fx.Exec(t, "UPDATE chat_message SET created_at=now()-interval '6 hours' WHERE id IN ($1,$2)", first, second)
	fx.Exec(t, "UPDATE agent_task_queue SET completed_at=now()-interval '6 hours' WHERE id=$1", active)
	fx.Exec(t, "UPDATE chat_message SET created_at=now()-interval '4 hours' WHERE id=$1", third)
	scan()
	dispatch()
	for _, row := range jobs() {
		if row.State == "running" {
			job, _ = q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: row.ID})
		}
	}
	_ = json.Unmarshal(job.SourcePayload, &evidence)
	if len(evidence) != 1 || evidence[0].ID != third || job.PreviousSummary == "" {
		t.Fatalf("incremental evidence: %s summary=%s", job.SourcePayload, job.PreviousSummary)
	}
	fx.Exec(t, "DELETE FROM chat_session WHERE id=$1", chat)
	scan()
	task, _ = q.GetAgentTask(ctx, job.TaskID)
	if task.Status != "cancelled" {
		t.Fatalf("deleted source task: %s", task.Status)
	}
}

func TestMemoryEvidenceBatchLimit(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Batch memory", "batch-memory-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	runtime := fx.Runtime(t, "Runtime")
	enableTestMemory(t, fx, ws, runtime)
	sourceAgent := fx.Agent(t, "Source Agent", runtime)
	chat := fx.ChatSession(t, sourceAgent)
	fx.Exec(t, "UPDATE workspace SET memory_auto_after=now()-interval '5 hours' WHERE id=$1", ws)
	at := time.Now().Add(-4 * time.Hour)
	for i := 0; i < 105; i++ {
		fx.Insert(t, "chat_message", testutil.Cols{"chat_session_id": chat, "role": "user", "content": fmt.Sprintf("Preference %d", i), "created_at": at})
	}
	q, svc := testHandler.Queries, testHandler.TaskService
	t.Cleanup(func() {
		_ = q.DeleteWorkspaceMemoryData(ctx, parseUUID(ws))
		fx.Exec(t, "DELETE FROM agent_task_queue WHERE agent_id IN (SELECT id FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager')", ws)
		fx.Exec(t, "DELETE FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager'", ws)
	})
	if err := svc.ScanIdleMemories(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.TickProjectMemory(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ := q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	job, _ := q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: rows[0].ID})
	var evidence []projectmemory.Evidence
	_ = json.Unmarshal(job.SourcePayload, &evidence)
	if len(evidence) != 100 || !job.HasMore {
		t.Fatalf("batch limit: %d more=%v", len(evidence), job.HasMore)
	}
	fx.Exec(t, "UPDATE project_memory_job SET state='submitted' WHERE id=$1", job.ID)
	if err := q.CompleteMemoryInteraction(ctx, db.CompleteMemoryInteractionParams{JobID: job.ID, ContextSummary: "Preferences"}); err != nil {
		t.Fatal(err)
	}
	fx.Exec(t, "UPDATE project_memory_job SET state='completed' WHERE id=$1", job.ID)
	fx.Exec(t, "UPDATE agent_task_queue SET status='completed' WHERE id=$1", job.TaskID)
	if err := svc.ScanIdleMemories(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.TickProjectMemory(ctx); err != nil {
		t.Fatal(err)
	}
	rows, _ = q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
	for _, row := range rows {
		if row.State == "running" {
			job, _ = q.GetMemoryJob(ctx, db.GetMemoryJobParams{WorkspaceID: parseUUID(ws), ID: row.ID})
		}
	}
	_ = json.Unmarshal(job.SourcePayload, &evidence)
	if len(evidence) != 5 || job.HasMore {
		t.Fatalf("same-time remainder: %d more=%v", len(evidence), job.HasMore)
	}
}

func TestAutomaticMemoryActivationStartsWithNewEvidence(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Memory activation", "memory-activation-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	runtime := fx.Runtime(t, "Runtime")
	enableTestMemory(t, fx, ws, runtime)
	sourceAgent := fx.Agent(t, "Source Agent", runtime)
	chat := fx.ChatSession(t, sourceAgent)
	fx.Insert(t, "chat_message", testutil.Cols{"chat_session_id": chat, "role": "user", "content": "Historical exchange", "created_at": time.Now().Add(-24 * time.Hour)})
	q, svc := testHandler.Queries, testHandler.TaskService
	t.Cleanup(func() { _ = q.DeleteWorkspaceMemoryData(ctx, parseUUID(ws)) })
	if err := svc.ScanIdleMemories(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
	if err != nil || len(rows) != 0 {
		t.Fatalf("historical evidence queued: %v %+v", err, rows)
	}
	fx.Insert(t, "chat_message", testutil.Cols{"chat_session_id": chat, "role": "user", "content": "New user preference"})
	if err := svc.ScanIdleMemories(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err = q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
	if err != nil || len(rows) != 1 || rows[0].State != "waiting_idle" {
		t.Fatalf("new evidence missing: %v %+v", err, rows)
	}
}
