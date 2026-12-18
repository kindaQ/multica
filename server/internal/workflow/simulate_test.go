package workflow

import (
	"testing"
)

func simulateDefinition(t *testing.T) Definition {
	t.Helper()
	yaml := `
api_version: "multica/v1"
name: "sim-test"
version: "1"
entry: "intake"
variables:
  flow: ["normal", "simple"]
  goal: ["requirement", "solution", "verified_delivery"]
  decision: ["delivery", "explore_only"]
defaults:
  flow: "normal"
  goal: "verified_delivery"
  decision: "delivery"
roles: ["leader", "planner"]
stages:
  intake:
    title: "判断"
    role: "leader"
    skills: ["skills/x/SKILL.md"]
    updates: ["flow", "goal"]
    transitions:
      - outcome: "completed"
        when: { flow: "normal" }
        next: "requirement"
      - outcome: "completed"
        when: { flow: "simple" }
        next: "simple_prepare"
  requirement:
    title: "需求"
    role: "planner"
    skills: ["skills/x/SKILL.md"]
    approval_outcomes: ["completed"]
    transitions:
      - outcome: "completed"
        when: { goal: "requirement" }
        next: "final_review"
      - outcome: "completed"
        when: { goal: "solution" }
        next: "solution"
      - outcome: "completed"
        when: { goal: "verified_delivery" }
        next: "solution"
  solution:
    title: "方案"
    role: "planner"
    skills: ["skills/x/SKILL.md"]
    transitions:
      - outcome: "completed"
        when: { goal: "solution" }
        next: "final_review"
      - outcome: "completed"
        when: { goal: "verified_delivery" }
        next: "final_review"
      - outcome: "completed"
        when: { goal: "requirement" }
        next: "final_review"
  simple_prepare:
    title: "简单方案"
    role: "planner"
    skills: ["skills/x/SKILL.md"]
    transitions:
      - outcome: "completed"
        next: "final_review"
  final_review:
    title: "交付核对"
    role: "leader"
    skills: ["skills/x/SKILL.md"]
    approval_outcomes: ["completed"]
    transitions:
      - outcome: "completed"
        next: "$done"
`
	release, err := Compile(Bundle{YAML: yaml, Files: map[string]string{"skills/x/SKILL.md": "# skill"}})
	if err != nil {
		t.Fatal(err)
	}
	return release.Definition
}

func TestSimulatePathRequirementOnly(t *testing.T) {
	def := simulateDefinition(t)
	result, err := SimulatePath(def, []SimStep{
		{Stage: "intake", Outcome: Completed, Set: Options{"goal": "requirement"}},
		{Stage: "requirement", Outcome: Completed},
		{Stage: "final_review", Outcome: Completed},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Terminal != "$done" {
		t.Fatalf("terminal = %q, want $done", result.Terminal)
	}
	if len(result.Path) != 3 || result.Path[0].Next != "requirement" || result.Path[1].Next != "final_review" {
		t.Fatalf("unexpected path: %+v", result.Path)
	}
	if !result.Path[1].WaitsApproval {
		t.Fatal("requirement stage must wait for approval")
	}
}

func TestSimulatePathSolutionStopsAtSolution(t *testing.T) {
	def := simulateDefinition(t)
	result, err := SimulatePath(def, []SimStep{
		{Stage: "intake", Outcome: Completed, Set: Options{"goal": "solution"}},
		{Stage: "requirement", Outcome: Completed},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Terminal != "solution" {
		t.Fatalf("terminal = %q, want solution", result.Terminal)
	}
}

func TestSimulatePathSimpleEntry(t *testing.T) {
	def := simulateDefinition(t)
	result, err := SimulatePath(def, []SimStep{
		{Stage: "intake", Outcome: Completed, Set: Options{"flow": "simple"}},
		{Stage: "simple_prepare", Outcome: Completed},
		{Stage: "final_review", Outcome: Completed},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Path[0].Next != "simple_prepare" || result.Terminal != "$done" {
		t.Fatalf("simple path wrong: %+v", result.Path)
	}
}

func TestSimulatePathRejectsIllegalVariableUpdate(t *testing.T) {
	def := simulateDefinition(t)
	_, err := SimulatePath(def, []SimStep{
		{Stage: "intake", Outcome: Completed},
		{Stage: "requirement", Outcome: Completed, Set: Options{"flow": "simple"}},
	})
	if err == nil {
		t.Fatal("requirement stage must not update flow")
	}
}

func TestSimulatePathRejectsMissingTransition(t *testing.T) {
	def := simulateDefinition(t)
	_, err := SimulatePath(def, []SimStep{
		{Stage: "intake", Outcome: Completed},
		{Stage: "requirement", Outcome: Rework},
	})
	if err == nil {
		t.Fatal("requirement has no rework transition, simulation must fail")
	}
}
