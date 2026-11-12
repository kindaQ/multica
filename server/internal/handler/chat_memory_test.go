package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

func TestChatMemoryScopeAndEligibility(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Chat memories", "chat-memory-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	runtime := fx.Runtime(t, "Memory runtime")
	brain := fx.Agent(t, "Brain", runtime)
	project := fx.Project(t, "Chat project")
	q := testHandler.Queries
	for _, tc := range []struct {
		name, status                                         string
		project, started, disabled, review, workflow, noChat bool
		want                                                 bool
	}{
		{name: "unassigned completed", status: "completed", want: true},
		{name: "unassigned failed", status: "failed", want: true},
		{name: "unassigned cancelled after start", status: "cancelled", started: true, want: true},
		{name: "unassigned cancelled before start", status: "cancelled"},
		{name: "project completed", status: "completed", project: true, want: true},
		{name: "extraction disabled", status: "completed", disabled: true},
		{name: "memory review excluded", status: "completed", review: true},
		{name: "workflow check excluded", status: "completed", workflow: true},
		{name: "unassigned issue", status: "completed", noChat: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := `{}`
			if tc.disabled {
				settings = `{"project_memory_enabled":false}`
			}
			fx.Exec(t, "UPDATE workspace SET settings=$2 WHERE id=$1", ws, settings)
			cols := testutil.Cols{"runtime_id": runtime, "status": tc.status, "originator_user_id": testUserID, "accountable_user_id": testUserID}
			if tc.noChat {
				cols["issue_id"] = fx.Issue(t, "Unassigned issue")
			} else {
				chatCols := testutil.Cols{}
				if tc.project {
					chatCols["project_id"] = project
				}
				cols["chat_session_id"] = fx.ChatSession(t, brain, chatCols)
			}
			if tc.started {
				cols["started_at"] = time.Now()
			}
			if tc.review {
				cols["context"] = `{"type":"memory_consolidation"}`
			}
			if tc.workflow {
				cols["trigger_evidence_kind"] = "workflow_check"
			}
			id := fx.Task(t, brain, cols)
			sourceID := cols["chat_session_id"]
			if tc.noChat {
				sourceID = cols["issue_id"]
			}
			t.Cleanup(func() {
				fx.Exec(t, "DELETE FROM project_memory_job WHERE interaction_id IN (SELECT id FROM memory_interaction WHERE source_id=$1)", sourceID)
				fx.Exec(t, "DELETE FROM memory_interaction WHERE source_id=$1", sourceID)
			})
			task, err := q.GetAgentTask(ctx, parseUUID(id))
			if err != nil {
				t.Fatal(err)
			}
			if err = service.SettleTerminalTaskState(ctx, q, task, task); err != nil {
				t.Fatal(err)
			}
			var count int
			fx.QueryRow(t, "SELECT count(*) FROM project_memory_job WHERE source_task_id=$1", id).Scan(&count)
			if count != 0 {
				t.Fatal("terminal task created a job")
			}
			if err = testHandler.TaskService.ScanIdleMemories(ctx); err != nil {
				t.Fatal(err)
			}
			fx.QueryRow(t, "SELECT count(*) FROM project_memory_job j JOIN memory_interaction m ON m.id=j.interaction_id WHERE m.source_id=$1", sourceID).Scan(&count)
			if !tc.want {
				if count != 0 {
					t.Fatalf("unexpected memory jobs: %d", count)
				}
				return
			}
			if count != 1 {
				t.Fatalf("expected one deduplicated review, got %d", count)
			}
			var gotWorkspace, gotProject pgtype.UUID
			fx.QueryRow(t, "SELECT j.workspace_id,j.project_id FROM project_memory_job j JOIN memory_interaction m ON m.id=j.interaction_id WHERE m.source_id=$1", sourceID).Scan(&gotWorkspace, &gotProject)
			if gotWorkspace != parseUUID(ws) || gotProject.Valid != tc.project || (tc.project && gotProject != parseUUID(project)) {
				t.Fatalf("unexpected review scope: workspace=%v project=%v", gotWorkspace, gotProject)
			}
		})
	}
}

func TestUnassignedChatMemoryLifecycle(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Shared chat memory", "shared-chat-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "owner")
	runtime := fx.Runtime(t, "Memory runtime")
	brain := fx.Agent(t, "Brain", runtime)
	chat := fx.ChatSession(t, brain)
	message := fx.Insert(t, "chat_message", testutil.Cols{"chat_session_id": chat, "role": "user", "content": "Use my signed-in browser through MCP for testing."})
	source := fx.Task(t, brain, testutil.Cols{"runtime_id": runtime, "chat_session_id": chat, "status": "completed", "originator_user_id": testUserID, "accountable_user_id": testUserID})
	q, svc := testHandler.Queries, testHandler.TaskService
	t.Cleanup(func() {
		_ = q.DeleteWorkspaceMemoryData(ctx, parseUUID(ws))
		fx.Exec(t, "DELETE FROM agent_task_queue WHERE agent_id IN (SELECT id FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager')", ws)
		fx.Exec(t, "DELETE FROM agent WHERE workspace_id=$1 AND system_key='project_memory_manager'", ws)
	})
	task, err := q.GetAgentTask(ctx, parseUUID(source))
	if err != nil {
		t.Fatal(err)
	}
	if err = service.SettleTerminalTaskState(ctx, q, task); err != nil {
		t.Fatal(err)
	}
	ageMemoryEvidence(t, fx, ws)
	if err = svc.ScanIdleMemories(ctx); err != nil {
		t.Fatal(err)
	}
	if err = svc.TickProjectMemory(ctx); err != nil {
		t.Fatal(err)
	}
	jobs, err := q.ListProjectMemoryJobs(ctx, db.ListProjectMemoryJobsParams{WorkspaceID: parseUUID(ws)})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("shared review missing: %v %+v", err, jobs)
	}
	job := jobs[0]
	if job.State != "running" || !job.TaskID.Valid {
		t.Fatalf("review not dispatched: %+v", job)
	}
	review, err := q.GetAgentTask(ctx, job.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if review.ChatSessionID.Valid || review.IssueID.Valid {
		t.Fatal("background review has a delivery target")
	}
	request := func(method, suffix string, body any) *http.Request {
		r := withURLParams(newRequest(method, "/api/workspaces/"+ws+"/shared-memories"+suffix, body), "id", ws, "jobId", uuidToString(job.ID))
		r.Header.Set("X-Workspace-ID", ws)
		r.Header.Set("X-Actor-Source", "task_token")
		r.Header.Set("X-Task-ID", uuidToString(review.ID))
		r.Header.Set("X-Agent-ID", uuidToString(review.AgentID))
		return r
	}
	var evidence struct {
		Evidence json.RawMessage `json:"evidence"`
	}
	testutil.Call(t, testHandler.SharedMemory(testHandler.ProjectMemorySources), request("GET", "/jobs/"+uuidToString(job.ID)+"/sources", nil)).Want(200).JSON(&evidence)
	if !strings.Contains(string(evidence.Evidence), "signed-in browser") {
		t.Fatalf("chat evidence missing: %s", evidence.Evidence)
	}
	var detail map[string]any
	testutil.Call(t, testHandler.SharedMemory(testHandler.ProjectMemorySources), request("GET", "/jobs/"+uuidToString(job.ID)+"/sources?message_id="+message, nil)).Want(200).JSON(&detail)
	if !strings.Contains(fmt.Sprint(detail), "signed-in browser") {
		t.Fatal("source details missing")
	}
	foreignChat := fx.ChatSession(t, brain)
	foreignMessage := fx.Insert(t, "chat_message", testutil.Cols{"chat_session_id": foreignChat, "role": "user", "content": "Private other conversation"})
	testutil.Call(t, testHandler.SharedMemory(testHandler.ProjectMemorySources), request("GET", "/jobs/"+uuidToString(job.ID)+"/sources?message_id="+foreignMessage, nil)).Want(404)
	body := projectmemory.Write{Key: "browser", Title: "Browser testing", Content: "Use the signed-in browser through MCP for testing.", State: "active", Sources: []projectmemory.Source{{MessageID: message}}}
	var entry projectmemory.Entry
	testutil.Call(t, testHandler.SharedMemory(testHandler.SaveProjectMemory), request("POST", "", body)).Want(200).JSON(&entry)
	if entry.Scope != "workspace" || entry.Curated || len(entry.Sources) != 1 || entry.Sources[0].ChatSessionID != chat {
		t.Fatalf("shared chat memory: %+v", entry)
	}
	testutil.Call(t, testHandler.SharedMemory(testHandler.FinishProjectMemory), request("POST", "/jobs/"+uuidToString(job.ID)+"/finish", nil)).Want(200)
	for _, pid := range []pgtype.UUID{{}, parseUUID(fx.Project(t, "Future project"))} {
		snapshot, err := svc.ProjectMemorySnapshot(ctx, parseUUID(ws), pid, "browser")
		if err != nil || len(snapshot.Entries) != 1 || snapshot.Entries[0].ID != entry.ID {
			t.Fatalf("shared recall: %v %+v", err, snapshot)
		}
	}
}
