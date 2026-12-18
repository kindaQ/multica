package handler

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestWorkflowEnableSynchronizesVisibleConfigurationAndKeepsInstancesPinned(t *testing.T) {
	f, other := newWorkflowFixture(t), newWorkflowFixture(t)
	ctx, ws := context.Background(), parseUUID(f.ws)
	f.bundle.YAML += "\ncontext_file: team.md\nrole_instructions: {planner: roles/planner.md, developer: roles/developer.md}\nauxiliary_roles: {helper: roles/helper.md}\n"
	f.bundle.Files["team.md"] = "Team conventions"
	f.bundle.Files["roles/planner.md"] = "Planner professional work"
	f.bundle.Files["roles/developer.md"] = "Developer professional work"
	f.bundle.Files["roles/helper.md"] = "Helper support work"
	f.bundle.Files["skills/plan/SKILL.md"] = "---\nname: plan\ndescription: Requirements analysis\n---\nCurrent planning method"
	f.bundle.Files["skills/plan/references/rules.md"] = "Current reference"
	agent, err := testHandler.Queries.GetAgent(ctx, parseUUID(f.planner))
	if err != nil {
		t.Fatal(err)
	}
	helper := f.f.Agent(t, "Helper", uuidToString(agent.RuntimeID), testutil.Cols{"instructions": "old helper"})
	f.f.SquadMember(t, f.squad, "agent", helper, testutil.Cols{"role": "helper"})
	oldSkill := f.f.Insert(t, "skill", testutil.Cols{"workspace_id": f.ws, "name": "plan", "description": "old", "content": "old", "created_by": testUserID, "config": testutil.Raw(`'{"custom":"keep"}'::jsonb`)})
	f.f.Insert(t, "skill_file", testutil.Cols{"skill_id": oldSkill, "path": "old.txt", "content": "outdated"})
	legacy := f.f.Insert(t, "skill", testutil.Cols{"workspace_id": f.ws, "name": "legacy", "description": "", "content": "legacy", "created_by": testUserID})
	f.f.Exec(t, `INSERT INTO agent_skill(agent_id,skill_id) VALUES ($1,$2)`, f.planner, legacy)
	f.f.Exec(t, `UPDATE agent SET instructions='old prompt',model='test-model' WHERE id=$1`, f.planner)
	before, err := testHandler.Queries.GetAgent(ctx, parseUUID(f.planner))
	if err != nil {
		t.Fatal(err)
	}
	originalNeighbor, err := testHandler.Queries.GetAgent(ctx, parseUUID(other.planner))
	if err != nil {
		t.Fatal(err)
	}
	release := f.publish(t)
	visible, err := testHandler.Queries.GetAgent(ctx, parseUUID(f.planner))
	if err != nil || visible.Instructions != "Team conventions\n\nPlanner professional work" {
		t.Fatal(visible.Instructions, err)
	}
	if visible.RuntimeID != before.RuntimeID || visible.Model != before.Model || string(visible.RuntimeConfig) != string(before.RuntimeConfig) {
		t.Fatal("role sync changed runtime configuration")
	}
	copied, err := testHandler.Queries.GetSkillInWorkspace(ctx, db.GetSkillInWorkspaceParams{WorkspaceID: ws, ID: parseUUID(oldSkill)})
	if err != nil || copied.Content != f.bundle.Files["skills/plan/SKILL.md"] || copied.Description != "Requirements analysis" {
		t.Fatal(copied, err)
	}
	var config map[string]any
	if err = json.Unmarshal(copied.Config, &config); err != nil {
		t.Fatal(err)
	}
	if config["custom"] != "keep" || config["workflow"].(map[string]any)["version"] != "1.0.0" {
		t.Fatal(config)
	}
	files, err := testHandler.Queries.ListSkillFiles(ctx, copied.ID)
	if err != nil || len(files) != 1 || files[0].Path != "references/rules.md" || files[0].Content != "Current reference" {
		t.Fatal(files, err)
	}
	bound, err := testHandler.Queries.ListAgentSkills(ctx, parseUUID(f.planner))
	if err != nil || len(bound) != 1 || bound[0].ID != copied.ID {
		t.Fatal(bound, err)
	}
	var agentPage AgentResponse
	testutil.Call(t, testHandler.GetAgent, withURLParam(f.request("GET", nil), "id", f.planner)).Want(200).JSON(&agentPage)
	if agentPage.Instructions != visible.Instructions {
		t.Fatal("agent page returned different instructions")
	}
	var skillPage SkillWithFilesResponse
	testutil.Call(t, testHandler.GetSkill, withURLParam(f.request("GET", nil), "id", oldSkill)).Want(200).JSON(&skillPage)
	if skillPage.Content != copied.Content || len(skillPage.Files) != 1 || skillPage.Files[0].Content != "Current reference" {
		t.Fatal("skill page did not expose published contents", skillPage)
	}
	helperConfig, err := testHandler.Queries.GetAgent(ctx, parseUUID(helper))
	if err != nil || !strings.Contains(helperConfig.Instructions, "Helper support work") {
		t.Fatal(helperConfig, err)
	}
	neighbor, err := testHandler.Queries.GetAgent(ctx, parseUUID(other.planner))
	if err != nil || neighbor.Instructions != originalNeighbor.Instructions {
		t.Fatal("other workspace was modified", err)
	}
	if _, err = testHandler.WorkflowService.Enable(ctx, ws, release.ID); err != nil {
		t.Fatal(err)
	}
	if f.f.Count(t, `SELECT count(*) FROM skill WHERE workspace_id=$1 AND name='plan'`, f.ws) != 1 {
		t.Fatal("re-enabling duplicated skill")
	}
	current := f.start(t, "solution")
	f.running(t, current.Steps[0])
	pinned, err := testHandler.WorkflowService.ContextForTask(ctx, ws, current.Steps[0].TaskID, true)
	if err != nil {
		t.Fatal(err)
	}
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "version: 1.0.0", "version: 2.0.0", 1)
	f.bundle.Files["roles/planner.md"] = "Revised planning role"
	f.bundle.Files["skills/plan/SKILL.md"] = "Revised planning method"
	delete(f.bundle.Files, "skills/plan/references/rules.md")
	next, err := testHandler.WorkflowService.Publish(ctx, ws, parseUUID(testUserID), f.bundle, false)
	if err != nil {
		t.Fatal(err)
	}
	visible, _ = testHandler.Queries.GetAgent(ctx, parseUUID(f.planner))
	if !strings.Contains(visible.Instructions, "Planner professional work") {
		t.Fatal("draft changed visible instructions")
	}
	if _, err = testHandler.WorkflowService.Enable(ctx, ws, next.ID); err != nil {
		t.Fatal(err)
	}
	visible, _ = testHandler.Queries.GetAgent(ctx, parseUUID(f.planner))
	if !strings.Contains(visible.Instructions, "Revised planning role") {
		t.Fatal("enable did not synchronize role")
	}
	files, err = testHandler.Queries.ListSkillFiles(ctx, copied.ID)
	if err != nil || len(files) != 0 {
		t.Fatal("removed support file remained", err)
	}
	oldContext, err := testHandler.WorkflowService.ContextForTask(ctx, ws, current.Steps[0].TaskID, true)
	if err != nil || oldContext.Instructions != pinned.Instructions || oldContext.Files["skills/plan/SKILL.md"] != pinned.Files["skills/plan/SKILL.md"] {
		t.Fatal("active instance lost its pinned instructions", err)
	}
}

func TestWorkflowConfigurationFailureRollsBackReleaseAndVisibleChanges(t *testing.T) {
	f := newWorkflowFixture(t)
	ctx, ws := context.Background(), parseUUID(f.ws)
	original := f.publish(t)
	before, err := testHandler.Queries.GetSkillByWorkspaceAndName(ctx, db.GetSkillByWorkspaceAndNameParams{WorkspaceID: ws, Name: "plan"})
	if err != nil {
		t.Fatal(err)
	}
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "version: 1.0.0", "version: 2.0.0", 1)
	f.bundle.YAML = strings.Replace(f.bundle.YAML, "skills: [skills/code/SKILL.md]", "skills: [skills/second/plan/SKILL.md]", 1)
	f.bundle.Files["skills/second/plan/SKILL.md"] = "Conflicting name"
	if _, err = testHandler.WorkflowService.Publish(ctx, ws, parseUUID(testUserID), f.bundle, true); err == nil {
		t.Fatal("duplicate role skill names accepted")
	}
	enabled, err := testHandler.Queries.GetEnabledWorkflowRelease(ctx, ws)
	if err != nil || enabled.ID != original.ID {
		t.Fatal("failed sync replaced active release", err)
	}
	after, err := testHandler.Queries.GetSkillInWorkspace(ctx, db.GetSkillInWorkspaceParams{WorkspaceID: ws, ID: before.ID})
	if err != nil || after.Content != before.Content || string(after.Config) != string(before.Config) {
		t.Fatal("failed sync changed existing skill", err)
	}
	if f.f.Count(t, `SELECT count(*) FROM workflow_release WHERE workspace_id=$1 AND version='2.0.0'`, f.ws) != 0 {
		t.Fatal("failed release committed")
	}
}
