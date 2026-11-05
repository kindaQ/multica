package service

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestWorkflowCheckPromptRequiresJudgmentBeforeRepair(t *testing.T) {
	for _, hasComment := range []bool{false, true} {
		candidate := db.ListSilentExitCandidatesRow{LastProgress: "result [@tester](mention://agent/00000000-0000-0000-0000-000000000001)"}
		candidate.CommentID = pgtype.UUID{Bytes: [16]byte{15: 1}, Valid: hasComment}
		prompt := workflowCheckPrompt(candidate)
		for _, required := range []string{"最新评论", "当前状态", "通知回执", "接手任务", "核查线索", "Issue 已处于 done、cancelled", "用户明确停止", "无须评论或通知", "交接工具", "/note"} {
			if !strings.Contains(prompt, required) {
				t.Errorf("hasComment=%v missing decision boundary %q", hasComment, required)
			}
		}
		if strings.Contains(prompt, "mention://") {
			t.Error("historical context contains an executable mention")
		}
		if hasComment && (!strings.Contains(prompt, "原 commentId") || !strings.Contains(prompt, "请判断它是否需要通知用户")) {
			t.Error("missing receipt is treated as an unconditional resend")
		}
	}
}
