package handler

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestWorkflowStageResources(t *testing.T) {
	f, other := newWorkflowFixture(t), newWorkflowFixture(t)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "entry: requirement", "context_file: context.md\nrole_instructions: {planner: roles/planner.md}\nentry: requirement", 1)
	f.bundle.Files["context.md"] = "Shared v1"
	f.bundle.Files["roles/planner.md"] = "Planner v1"
	f.bundle.Files["skills/plan/references/flow.md"] = "Flow v1"
	f.bundle.Files["skills/plan2/unrelated.md"] = "Other skill"
	f.bundle.Files["skills/plan/empty.txt"] = ""
	old := f.publish(t)
	oldID := uuidToString(old.ID)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "version: 1.0.0", "version: 2.0.0", 1)
	f.bundle.Files["roles/planner.md"] = "Planner v2"
	f.bundle.Files["skills/plan/references/flow.md"] = "Flow v2"
	f.publish(t)
	secondSquad := f.f.Squad(t, "Second squad", f.developer)
	f.f.SquadMember(t, secondSquad, "agent", f.developer, testutil.Cols{"role": "planner"})
	request := func(stage string) *http.Request {
		return withURLParams(f.request("GET", nil), "releaseId", oldID, "stageKey", stage)
	}
	var resources WorkflowStageResources
	testutil.Call(t, testHandler.GetWorkflowStageResources, request("requirement")).Want(200).JSON(&resources)
	if resources.RoleFile != "roles/planner.md" || resources.ContextFile != "context.md" || len(resources.Agents) != 2 || len(resources.Skills) != 1 {
		t.Fatalf("missing stage resources: %+v", resources)
	}
	if resources.Agents[0].SquadID == resources.Agents[1].SquadID {
		t.Fatal("squad-specific role bindings lost")
	}
	skill := resources.Skills[0]
	if skill.WorkspaceSkillID == "" || strings.Join(skill.Files, ",") != "skills/plan/empty.txt,skills/plan/references/flow.md" {
		t.Fatalf("incorrect skill mapping or file scope: %+v", skill)
	}
	fileRequest := func(path string) *http.Request {
		r := withURLParam(f.request("GET", nil), "releaseId", oldID)
		r.URL.RawQuery = url.Values{"path": {path}}.Encode()
		return r
	}
	for path, want := range map[string]string{"context.md": "Shared v1", "roles/planner.md": "Planner v1", "skills/plan/references/flow.md": "Flow v1", "skills/plan/empty.txt": ""} {
		var file map[string]string
		testutil.Call(t, testHandler.GetWorkflowReleaseFile, fileRequest(path)).Want(200).JSON(&file)
		if file["content"] != want || file["path"] != path {
			t.Fatalf("snapshot changed: %+v", file)
		}
	}
	// Current workspace configuration can disappear without losing published content.
	f.f.Exec(t, `DELETE FROM skill WHERE workspace_id=$1`, f.ws)
	f.f.Exec(t, `UPDATE agent SET archived_at=now() WHERE workspace_id=$1`, f.ws)
	resources = WorkflowStageResources{}
	testutil.Call(t, testHandler.GetWorkflowStageResources, request("requirement")).Want(200).JSON(&resources)
	if len(resources.Agents) != 0 || resources.Skills[0].WorkspaceSkillID != "" || resources.RoleFile == "" {
		t.Fatalf("stale links: %+v", resources)
	}
	testutil.Call(t, testHandler.GetWorkflowReleaseFile, fileRequest("roles/planner.md")).Want(200)
	testutil.Call(t, testHandler.GetWorkflowStageResources, request("absent")).Want(404)
	testutil.Call(t, testHandler.GetWorkflowReleaseFile, fileRequest("absent.md")).Want(404)
	testutil.Call(t, testHandler.GetWorkflowReleaseFile, fileRequest("../context.md")).Want(400)
	testutil.Call(t, testHandler.GetWorkflowReleaseFile, fileRequest("/etc/passwd")).Want(400)
	crossWorkspace := withURLParams(other.request("GET", nil), "releaseId", oldID, "stageKey", "requirement")
	testutil.Call(t, testHandler.GetWorkflowStageResources, crossWorkspace).Want(404)
	crossWorkspace.URL.RawQuery = "path=context.md"
	testutil.Call(t, testHandler.GetWorkflowReleaseFile, crossWorkspace).Want(404)
	testutil.Call(t, testHandler.GetWorkflowReleaseFile, withURLParam(f.request("GET", nil), "releaseId", "bad-id")).Want(400)
}
