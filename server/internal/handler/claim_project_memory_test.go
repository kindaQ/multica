package handler

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/pkg/projectmemory"
)

// A normal issue task carries an immutable project-memory snapshot at claim
// time. Memory review tasks (the manager agent) are excluded so a review never
// recalls its own output, and workspaces that have not enabled memory get no
// snapshot.
func TestClaimInjectsProjectMemory(t *testing.T) {
	ctx := context.Background()
	ws := dbfx.Workspace(t, "Claim memory", "claim-memory-"+time.Now().Format("150405.000000000"))
	fx := testutil.New(dbfx.Pool, ws, testUserID)
	fx.Member(t, ws, testUserID, "owner")
	runtimeID := fx.Runtime(t, "Claim runtime")
	agentID := fx.Agent(t, "Worker", runtimeID)
	projectID := fx.Project(t, "Remembered project")
	issueID := fx.Issue(t, "Use the test browser", testutil.Cols{"project_id": projectID})

	// Store one project memory through the public handler.
	save := withURLParams(newRequest("POST", "/api/projects/"+projectID+"/memories", projectmemory.Write{
		Key: "browser", Title: "Browser rule", Summary: "Use the test browser",
		Content: "Always use the dedicated test browser.", State: "active",
	}), "id", projectID)
	save.Header.Set("X-Workspace-ID", ws)
	var entry projectmemory.Entry
	testutil.Call(t, testHandler.SaveProjectMemory, save).Want(200).JSON(&entry)

	taskID := fx.Task(t, agentID, testutil.Cols{"runtime_id": runtimeID, "issue_id": issueID, "status": "dispatched"})
	task, err := testHandler.Queries.GetAgentTask(ctx, parseUUID(taskID))
	if err != nil {
		t.Fatal(err)
	}
	rt, err := testHandler.Queries.GetAgentRuntime(ctx, parseUUID(runtimeID))
	if err != nil {
		t.Fatal(err)
	}
	request := func() *http.Request {
		return newRequest(http.MethodPost, "/api/daemon/claim", nil)
	}

	// Memory disabled (the default): no snapshot even though a memory exists.
	resp, _, _, _, _, failure := testHandler.buildClaimedTaskResponse(request(), &task, rt, runtimeID, ws)
	if failure != nil {
		t.Fatalf("claim failed: %+v", failure)
	}
	if resp.ProjectMemory != nil {
		t.Fatalf("disabled workspace received memory: %+v", resp.ProjectMemory)
	}

	// Enable memory with a runtime, then claim again.
	fx.Exec(t, "UPDATE workspace SET settings = COALESCE(settings,'{}'::jsonb) || jsonb_build_object('project_memory_enabled', true, 'memory_manager_runtime_id', $2::text) WHERE id=$1", ws, runtimeID)
	resp, _, _, _, _, failure = testHandler.buildClaimedTaskResponse(request(), &task, rt, runtimeID, ws)
	if failure != nil {
		t.Fatalf("claim failed: %+v", failure)
	}
	if resp.ProjectMemory == nil {
		t.Fatal("enabled workspace did not receive a project memory snapshot")
	}
	if resp.ProjectMemory.ProjectID != projectID || len(resp.ProjectMemory.Entries) == 0 {
		t.Fatalf("snapshot missing project memory: %+v", resp.ProjectMemory)
	}
	found := false
	for _, item := range resp.ProjectMemory.Entries {
		if strings.Contains(item.Title, "Browser rule") {
			found = true
		}
	}
	if !found {
		t.Fatalf("saved memory not recalled in snapshot: %+v", resp.ProjectMemory.Entries)
	}
	if rendered := resp.ProjectMemory.Render(); !strings.Contains(rendered, "<project_memory>") {
		t.Fatalf("snapshot does not render into the brief: %s", rendered)
	}

	t.Cleanup(func() {
		_ = testHandler.Queries.DeleteWorkspaceMemoryData(ctx, parseUUID(ws))
	})
}
