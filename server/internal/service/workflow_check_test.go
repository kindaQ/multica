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
		for _, required := range []string{"最新评论", "当前状态", "通知回执", "接手任务", "从当前进展继续执行属于本角色的工作", "确认接手任务已经创建", "用户停止要求", "不代替用户批准", "需要停止、等待用户或因问题无法继续时", "相同情况已成功通知时，无须重复发送", "当前停在哪里、原因是什么、接下来可以如何处理", "内容是否简明", "交接工具", "/note", "--no-start"} {
			if !strings.Contains(prompt, required) {
				t.Errorf("hasComment=%v missing decision boundary %q", hasComment, required)
			}
		}
		if strings.Contains(prompt, "mention://") {
			t.Error("historical context contains an executable mention")
		}
		if hasComment && (!strings.Contains(prompt, "原 commentId") || !strings.Contains(prompt, "不代表必须发送")) {
			t.Error("missing receipt is treated as an unconditional resend")
		}
	}
}
