package execenv

import (
	"strings"
	"testing"
)

func TestManagedWorkflowBriefHasOneOutputOwner(t *testing.T) {
	for _, provider := range []string{"claude", "codex", "opencode"} {
		t.Run(provider, func(t *testing.T) {
			brief := buildMetaSkillContent(provider, TaskContextForEnv{IssueID: "issue", ManagedWorkflow: true, IsSquadLeader: true, Repos: []RepoContextForEnv{{URL: "https://example.com/repo.git", Ref: "main"}}, IssueStatuses: []IssueStatusForEnv{{Key: "qa", Category: "started"}}})
			for _, forbidden := range []string{"Every issue turn runs the same workflow", "Final results MUST be delivered via", "Post your final results as a comment", "Catch up on the comment history — this is mandatory", "multica workflow submit", "MULTICA_WORKFLOW_RESULT_FILE", "Platform operations", "mention://agent/", "coding agent", "## Comment Formatting", "## Issue Body Formatting", "## Background Task Safety", "multica issue assign", "multica issue status", "gh pr create", "### Squad maintenance", "Available statuses by lifecycle"} {
				if strings.Contains(brief, forbidden) {
					t.Errorf("managed brief contains conflicting legacy instruction: %s", forbidden)
				}
			}
			for _, required := range []string{"multica workflow context", "workflow-stage", "JSON", "multica <command> --help", "本轮工作范围、交付要求和结果格式以当前工作流阶段", "https://example.com/repo.git", "starts from `main`"} {
				if !strings.Contains(brief, required) {
					t.Fatalf("managed stage guidance is missing %q", required)
				}
			}
			// Issue workflows own delivery policy for all issue tasks; the
			// managed workflow brief additionally scopes output to stage JSON.
			legacy := buildMetaSkillContent(provider, TaskContextForEnv{IssueID: "issue"})
			if strings.Contains(legacy, "最终回答只能是本阶段要求的结果 JSON") {
				t.Fatal("non-workflow issue brief must not be scoped to stage JSON")
			}
			// Managed workflow output must demand a bare JSON object: no prose
			// prefix, no markdown fence, first char '{' and last char '}'.
			if !strings.Contains(brief, "第一个字符必须是") || !strings.Contains(brief, "不要用 ```json 代码块包裹") {
				t.Fatal("managed brief is missing the strict bare-JSON output rule")
			}
		})
	}
}
