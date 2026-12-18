package workflow

import (
	"reflect"
	"strings"
	"testing"
)

func testBundle() Bundle {
	return Bundle{YAML: `api_version: multica/v1
variables: {mode: [full, lightweight], completion_target: [requirement, solution, development, verified_delivery], frontend: [none, new_pages]}
defaults: {mode: full, completion_target: verified_delivery, frontend: none}
name: delivery
version: 1.0.0
entry: requirement
roles: [planner, developer]
stages:
  requirement:
    title: Requirements
    role: planner
    skills: [skills/plan/SKILL.md]
    required_artifacts: [requirement]
    approval_outcomes: [completed]
    transitions:
      - outcome: completed
        when: {completion_target: requirement}
        next: $done
      - outcome: completed
        when: {completion_target: solution}
        next: develop
      - outcome: completed
        when: {completion_target: development}
        next: develop
      - outcome: completed
        when: {completion_target: verified_delivery}
        next: develop
  develop:
    title: Development
    role: developer
    skills: [skills/code/SKILL.md]
    approval_outcomes: [completed]
    transitions:
      - outcome: completed
        next: $done
`, Files: map[string]string{"skills/plan/SKILL.md": "Plan the requirement.", "skills/code/SKILL.md": "Implement the approved design."}}
}

func TestCompilePinsWholeBundle(t *testing.T) {
	bundle := testBundle()
	first, err := Compile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Compile(bundle)
	if err != nil || first.Hash != second.Hash {
		t.Fatal("identical release must have identical hash", err)
	}
	bundle.Files["skills/code/SKILL.md"] = "Updated method"
	changed, err := Compile(bundle)
	if err != nil || first.Hash == changed.Hash {
		t.Fatal("skill-only change must change release hash", err)
	}
	if first.Bundle.Files["skills/code/SKILL.md"] == bundle.Files["skills/code/SKILL.md"] {
		t.Fatal("release shares mutable files")
	}
}

func TestPackageVersionCanAdvanceWithoutEditingYAML(t *testing.T) {
	bundle := testBundle()
	original := bundle.YAML
	bundle.Version = "2.0.0"
	release, err := Compile(bundle)
	if err != nil || release.Definition.Version != "2.0.0" || release.Bundle.YAML != original {
		t.Fatalf("package version changed source YAML: %+v %v", release, err)
	}
	replayed, err := Compile(release.Bundle)
	if err != nil || replayed.Hash != release.Hash {
		t.Fatal("package metadata was not pinned", err)
	}
}

func TestWorkspaceEntryDefaultsAreValidated(t *testing.T) {
	bundle := testBundle()
	bundle.YAML = strings.Replace(bundle.YAML, "defaults: {mode: full, completion_target: verified_delivery, frontend: none}", "defaults: {mode: lightweight, completion_target: requirement, frontend: none}", 1)
	release, err := Compile(bundle)
	if err != nil || !reflect.DeepEqual(release.Definition.EntryOptions(), Options{"mode": "lightweight", "completion_target": "requirement", "frontend": "none"}) {
		t.Fatalf("entry defaults lost: %+v %v", release.Definition.Defaults, err)
	}
	bundle.YAML = strings.Replace(bundle.YAML, "defaults: {mode: lightweight", "defaults: {mode: invalid", 1)
	if _, err = Compile(bundle); err == nil {
		t.Fatal("invalid entry defaults accepted")
	}
}

func TestCompileRejectsBrokenContracts(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Bundle)
	}{
		{"unknown field", func(b *Bundle) { b.YAML += "not_a_field: true\n" }},
		{"multiple documents", func(b *Bundle) { b.YAML += "---\nname: other\n" }},
		{"unknown role", func(b *Bundle) { b.YAML = strings.ReplaceAll(b.YAML, "role: planner", "role: other") }},
		{"missing skill", func(b *Bundle) { delete(b.Files, "skills/plan/SKILL.md") }},
		{"path escape", func(b *Bundle) { b.Files["../escape"] = "bad" }},
		{"absolute path", func(b *Bundle) { b.Files["/tmp/escape"] = "bad" }},
		{"backslash path", func(b *Bundle) { b.Files["skills\\escape"] = "bad" }},
		{"missing stage", func(b *Bundle) { b.YAML = strings.ReplaceAll(b.YAML, "next: develop", "next: missing") }},
		{"invalid condition", func(b *Bundle) { b.YAML = strings.ReplaceAll(b.YAML, "completion_target: requirement", "eval: shell") }},
		{"ambiguous transition", func(b *Bundle) {
			b.YAML = strings.Replace(b.YAML, "when: {completion_target: requirement}", "when: {}", 1)
		}},
		{"auto advance failure", func(b *Bundle) { b.YAML = strings.Replace(b.YAML, "outcome: completed", "outcome: failed", 1) }},
		{"duplicate role", func(b *Bundle) { b.YAML = strings.Replace(b.YAML, "[planner, developer]", "[planner, planner]", 1) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := testBundle()
			tt.edit(&b)
			if _, err := Compile(b); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
}

func TestResultCategoriesDoNotRequireSuccessEvidenceForFailures(t *testing.T) {
	stage := Stage{RequiredArtifacts: []string{"report"}, ApprovalOutcomes: []Outcome{Completed}, Transitions: []Transition{{Outcome: Completed, Next: "$done"}}}
	options := Options{"mode": "full", "completion_target": "verified_delivery"}
	for _, outcome := range []Outcome{Incomplete, Rework, Blocked, Failed} {
		t.Run(string(outcome), func(t *testing.T) {
			plan, err := PlanResult(stage, options, Result{Outcome: outcome, Summary: "Known symptom only"})
			if err != nil {
				t.Fatal(err)
			}
			if plan.Status == "ready" || plan.Status == "awaiting_approval" {
				t.Fatalf("failure advanced: %+v", plan)
			}
		})
	}
	if _, err := PlanResult(stage, options, Result{Outcome: Completed, Summary: "Done"}); err == nil {
		t.Fatal("missing success artifact accepted")
	}
	plan, err := PlanResult(stage, options, Result{Outcome: Completed, Summary: "Done", Artifacts: []Artifact{{Kind: "report", Path: "docs/report.md"}}})
	if err != nil || plan.Status != "awaiting_approval" || plan.Next != "$done" {
		t.Fatalf("human gate skipped: %+v %v", plan, err)
	}
}

func TestRequirementOnlyStopsAtItsApproval(t *testing.T) {
	release, err := Compile(testBundle())
	if err != nil {
		t.Fatal(err)
	}
	stage := release.Definition.Stages["requirement"]
	result := Result{Outcome: Completed, Summary: "Ready", Artifacts: []Artifact{{Kind: "requirement", Path: "docs/requirement.md"}}}
	plan, err := PlanResult(stage, Options{"mode": "full", "completion_target": "requirement"}, result)
	if err != nil || plan.Next != "$done" || plan.Status != "awaiting_approval" {
		t.Fatalf("%+v %v", plan, err)
	}
	result.Summary = "Changed version"
	changed, _ := PlanResult(stage, Options{"mode": "full", "completion_target": "requirement"}, result)
	if changed.Version == plan.Version {
		t.Fatal("changed submission retained approval version")
	}
}

func TestRequiredActionsRunBeforeApproval(t *testing.T) {
	stage := Stage{Actions: []Action{{Name: "verify", Script: "scripts/verify.mjs", Capability: "workflow-actions-v1"}}, ApprovalOutcomes: []Outcome{Completed}, Transitions: []Transition{{Outcome: Completed, Next: "$done"}}}
	plan, err := PlanResult(stage, Options{"mode": "lightweight", "completion_target": "development"}, Result{Outcome: Completed, Summary: "Candidate ready"})
	if err != nil || plan.Status != "awaiting_actions" {
		t.Fatalf("%+v %v", plan, err)
	}
}

func TestArtifactBoundaries(t *testing.T) {
	stage := Stage{Transitions: []Transition{{Outcome: Completed, Next: "$done"}}}
	for _, artifact := range []Artifact{
		{Kind: "report", Path: "../secret"},
		{Kind: "report", URL: "file:///etc/passwd"},
		{Kind: "report", URL: "https://user:secret@example.test/report"},
		{Kind: "report", Path: "report.md", SHA256: "not-a-digest"},
	} {
		if _, err := PlanResult(stage, Options{"mode": "full", "completion_target": "solution"}, Result{Outcome: Completed, Summary: "Done", Artifacts: []Artifact{artifact}}); err == nil {
			t.Fatalf("accepted %+v", artifact)
		}
	}
}

func TestEqualJSONPreservesNumericIdentity(t *testing.T) {
	if !EqualJSON([]byte(`{"b":2,"a":1}`), []byte(`{ "a": 1, "b":2 }`)) {
		t.Fatal("object order changed identity")
	}
	if EqualJSON([]byte(`{"id":9007199254740992}`), []byte(`{"id":9007199254740993}`)) {
		t.Fatal("rounded large integer")
	}
}

func TestRequiredPublicationCannotBeSkippedByOmittingManifestFlag(t *testing.T) {
	stage := Stage{RequiredArtifacts: []string{"report"}, PublishedArtifacts: []string{"report"}, Transitions: []Transition{{Outcome: Completed, Next: "$done"}}}
	options := Options{"mode": "full", "completion_target": "development"}
	result := Result{Outcome: Completed, Summary: "Done", Artifacts: []Artifact{{Kind: "report", Path: "report.md"}}}
	if _, err := PlanResult(stage, options, result); err == nil {
		t.Fatal("publication requirement was skipped")
	}
	result.Artifacts[0].SHA256 = strings.Repeat("a", 64)
	result.Artifacts[0].URL = "https://example.invalid/document"
	if _, err := PlanResult(stage, options, result); err != nil {
		t.Fatal(err)
	}
}

func TestReworkWaitsForHumanWithoutRequiringSuccessArtifacts(t *testing.T) {
	stage := Stage{RequiredArtifacts: []string{"test_report"}, ApprovalOutcomes: []Outcome{Completed, Rework}, Transitions: []Transition{{Outcome: Completed, Next: "archive"}, {Outcome: Rework, Next: "development_rework"}}}
	plan, err := PlanResult(stage, Options{"mode": "full", "completion_target": "verified_delivery"}, Result{Outcome: Rework, Summary: "Reproduction steps and expected behavior"})
	if err != nil || plan.Status != "awaiting_approval" || plan.Next != "development_rework" {
		t.Fatalf("%+v %v", plan, err)
	}
}

func TestGenericVariablesAndConditionalApproval(t *testing.T) {
	bundle := Bundle{YAML: `api_version: multica/v1
name: generic
version: 1.0.0
entry: review
variables: {choice: [accept, skip]}
defaults: {choice: skip}
roles: [reviewer]
stages:
  review:
    title: Review
    role: reviewer
    skills: [skills/review/SKILL.md]
    updates: [choice]
    approval_outcomes: [completed]
    approval_when: {choice: accept}
    decline_next: $done
    transitions:
      - {outcome: completed, next: $done}
      - {outcome: needs_review, next: review}
`, Files: map[string]string{"skills/review/SKILL.md": "Review current work"}}
	release, err := Compile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if err = release.Definition.ValidateOptions(Options{"choice": "invalid"}); err == nil {
		t.Fatal("invalid YAML value accepted")
	}
	stage := release.Definition.Stages["review"]
	for _, tc := range []struct{ choice, status string }{{"accept", "awaiting_approval"}, {"skip", "ready"}} {
		plan, err := PlanResult(stage, Options{"choice": tc.choice}, Result{Outcome: Completed, Summary: "Reviewed"})
		if err != nil || plan.Status != tc.status {
			t.Fatal(tc, plan, err)
		}
	}
	plan, err := PlanResult(stage, Options{"choice": "skip"}, Result{Outcome: NeedsReview, Summary: "Updated remote document needs review"})
	if err != nil || plan.Next != "review" || plan.Status != "ready" {
		t.Fatal(plan, err)
	}
}
