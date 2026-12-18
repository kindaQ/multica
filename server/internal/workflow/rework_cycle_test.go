package workflow

import (
	"strings"
	"testing"
)

func reworkCycleBundle() Bundle {
	return Bundle{YAML: `api_version: multica/v1
name: rework-test
version: "1"
entry: intake
variables: {goal: [requirement, verified_delivery]}
defaults: {goal: verified_delivery}
roles: [leader, developer, tester]
rework_cycles:
  delivery:
    stages: [development, pre_test_review, verification, development_fix]
    limit: 3
stages:
  intake:
    title: "判断"
    role: leader
    skills: [skills/x/SKILL.md]
    transitions:
      - outcome: completed
        next: development
  development:
    title: "开发"
    role: developer
    skills: [skills/x/SKILL.md]
    transitions:
      - outcome: completed
        next: pre_test_review
      - outcome: rework
        next: development
  pre_test_review:
    title: "代码评审"
    role: tester
    skills: [skills/x/SKILL.md]
    transitions:
      - outcome: completed
        next: verification
      - outcome: rework
        next: development_fix
  verification:
    title: "独立验证"
    role: tester
    skills: [skills/x/SKILL.md]
    transitions:
      - outcome: completed
        next: "$done"
      - outcome: rework
        next: development_fix
  development_fix:
    title: "修复"
    role: developer
    skills: [skills/x/SKILL.md]
    transitions:
      - outcome: completed
        next: pre_test_review
      - outcome: rework
        next: development_fix
`, Files: map[string]string{"skills/x/SKILL.md": "# skill"}}
}

func TestReworkCycleValidation(t *testing.T) {
	release, err := Compile(reworkCycleBundle())
	if err != nil {
		t.Fatal(err)
	}
	name, cycle, ok := release.Definition.ReworkCycleFor("verification")
	if !ok || name != "delivery" || cycle.Limit != 3 || len(cycle.Stages) != 4 {
		t.Fatalf("cycle lookup wrong: %q %+v %v", name, cycle, ok)
	}
	if _, _, ok := release.Definition.ReworkCycleFor("intake"); ok {
		t.Fatal("intake must not be in the rework cycle")
	}
}

func TestReworkCycleRejectsUnknownStage(t *testing.T) {
	bundle := reworkCycleBundle()
	bundle.YAML = strings.Replace(bundle.YAML, "stages: [development, pre_test_review, verification, development_fix]", "stages: [development, no_such_stage]", 1)
	if _, err := Compile(bundle); err == nil {
		t.Fatal("cycle referencing unknown stage must fail validation")
	}
}

func TestReworkEscalation(t *testing.T) {
	// limit 3: first rework (0 prior) continues, third (2 prior) escalates.
	if ReworkEscalation(3, 0) || ReworkEscalation(3, 1) {
		t.Fatal("early reworks must not escalate")
	}
	if !ReworkEscalation(3, 2) || !ReworkEscalation(3, 3) {
		t.Fatal("rework at the loop limit must escalate")
	}
	if ReworkEscalation(0, 100) {
		t.Fatal("no configured limit must never escalate")
	}
}
