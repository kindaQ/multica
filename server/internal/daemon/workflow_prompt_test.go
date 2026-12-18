package daemon

import (
	"strings"
	"testing"
)

func TestManagedWorkflowPromptPreservesInputsWithoutIssueDeliveryActions(t *testing.T) {
	for _, provider := range []string{"claude", "codex", "opencode"} {
		t.Run(provider, func(t *testing.T) {
			task := Task{
				ManagedWorkflow: true, WorkflowReplyOnly: true, IssueID: "issue-current",
				HandoffNote: "Review the requirement changes", TriggerCommentID: "comment-current",
				TriggerAuthorType: "member", TriggerCommentContent: "Use the renamed category",
				CoalescedComments:   []CoalescedCommentData{{ID: "comment-earlier", AuthorType: "member", Content: "Preserve existing records"}},
				CoalescedCommentIDs: []string{"comment-earlier", "comment-current"},
			}
			prompt := BuildPrompt(task, provider)
			for _, input := range []string{task.IssueID, task.HandoffNote, task.TriggerCommentID, task.TriggerCommentContent, "comment-earlier", "Preserve existing records"} {
				if count := strings.Count(prompt, input); count != 1 {
					t.Errorf("stage input %q appears %d times", input, count)
				}
			}
			for _, command := range []string{"multica issue comment add", "multica workflow submit", "MULTICA_WORKFLOW_RESULT_FILE", "--roots-only", "workflow step 2"} {
				if strings.Contains(prompt, command) {
					t.Errorf("managed prompt includes unrelated delivery operation %q", command)
				}
			}
			ordinary := BuildPrompt(Task{IssueID: task.IssueID, TriggerCommentID: task.TriggerCommentID, TriggerCommentContent: task.TriggerCommentContent}, provider)
			if !strings.Contains(ordinary, "multica issue comment add") {
				t.Fatal("ordinary comment reply lost its delivery instructions")
			}
		})
	}
}

func TestManagedWorkflowPromptReadsOnlyMissingCommentBodies(t *testing.T) {
	prompt := BuildPrompt(Task{
		ManagedWorkflow: true, IssueID: "issue-current", TriggerCommentID: "comment-current",
		CoalescedCommentIDs: []string{"comment-earlier", "comment-earlier", "comment-current"},
	}, "claude")
	for _, id := range []string{"comment-earlier", "comment-current"} {
		command := "multica issue comment list issue-current --thread " + id + " --tail 30 --compact --output json"
		if strings.Count(prompt, command) != 1 {
			t.Errorf("missing comment %q must have one bounded read", id)
		}
	}
}

func TestManagedWorkflowSessionRecoveryUsesStageInputs(t *testing.T) {
	prompt := BuildPrompt(Task{ManagedWorkflow: true, IssueID: "issue-current", PriorSessionResumeUnavailable: true}, "claude")
	if strings.Contains(prompt, "full comment history") || strings.Contains(prompt, "workflow already requires") {
		t.Fatal("managed recovery reintroduced ordinary full-history guidance")
	}
	if notice := backendResumeContinuityNotice(Task{ManagedWorkflow: true}); notice == "" || strings.Contains(notice, "## Session Continuity Notice") {
		t.Fatal("managed recovery must use its stage-specific continuity notice")
	}
}
