package workflow

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNotificationFieldsLegacyAbsentStaysValid(t *testing.T) {
	stage := Stage{
		Title:            "实现",
		Transitions:      []Transition{{Outcome: Completed, Next: "$done"}},
		ApprovalOutcomes: []Outcome{},
	}
	plan, err := PlanResult(stage, Options{}, Result{Outcome: Completed, Summary: "done"})
	if err != nil {
		t.Fatalf("legacy result without notification must stay valid: %v", err)
	}
	if plan.Status != "ready" {
		t.Fatalf("status = %s, want ready", plan.Status)
	}
}

func TestNotificationFieldsRequiredForNotifiedStage(t *testing.T) {
	notify := true
	stage := Stage{
		Title:            "实现",
		Notify:           &notify,
		Transitions:      []Transition{{Outcome: Completed, Next: "$done"}},
		ApprovalOutcomes: []Outcome{},
	}
	_, err := PlanResult(stage, Options{}, Result{Outcome: Completed, Summary: "done"})
	if err == nil || !strings.Contains(err.Error(), "notification is required") {
		t.Fatalf("notified stage without notification must fail, got: %v", err)
	}
}

func TestNotificationFieldsApprovalAcceptsActionWithoutQuestions(t *testing.T) {
	stage := Stage{
		Title:            "评审",
		Transitions:      []Transition{{Outcome: Completed, Next: "$done"}},
		ApprovalOutcomes: []Outcome{Completed},
	}
	n := &Notification{Summary: "方案已定", Highlights: []string{"方案范围已确认"}, Next: "确认后进入开发", Actions: []string{"请确认方案范围"}}
	plan, err := PlanResult(stage, Options{}, Result{Outcome: Completed, Summary: "done", Notification: n})
	if err != nil {
		t.Fatalf("approval gate with a clear action must pass, got: %v", err)
	}
	if plan.Status != "awaiting_approval" {
		t.Fatalf("status = %s, want awaiting_approval", plan.Status)
	}
}

func TestNotificationFieldsApprovalAllowsQuestionsWithoutSourceOrActions(t *testing.T) {
	problems := MissingNotificationFields(&Notification{
		Summary:    "方案已定",
		Highlights: []string{"方案范围已确认"},
		Questions:  []NotificationQuestion{{ID: "Q-1", Text: "是否采用 A", Impact: "影响范围", Recommendation: "建议 A"}},
		Next:       "确认后进入开发",
	}, NoticeApprovalNeeded)
	if len(problems) != 0 {
		t.Fatalf("structured questions must not require a source or duplicate actions, got: %v", problems)
	}
}

func TestEnsureApprovalNotificationFillsPromptWithoutTouchingWork(t *testing.T) {
	result := Result{
		Outcome: Completed,
		Summary: "需求分析已完成",
		Notification: &Notification{
			Summary:    "需求分析已完成",
			Highlights: []string{"验收标准已明确"},
			Next:       "确认后进入方案设计",
		},
	}
	EnsureApprovalNotification(&result, NoticeApprovalNeeded)
	n := result.Notification
	if len(n.Actions) == 0 || !strings.Contains(n.Actions[0], "确认") {
		t.Fatalf("missing filled action: %+v", n)
	}
	if n.Next != "确认后进入方案设计" {
		t.Fatalf("agent next was overwritten: %s", n.Next)
	}
	if n.Highlights[0] != "验收标准已明确" {
		t.Fatalf("agent highlights were overwritten: %+v", n.Highlights)
	}
}

func TestNotificationFieldsHumanActionRequiredForBlockers(t *testing.T) {
	for _, event := range []string{NoticeApprovalNeeded, NoticeBlocked} {
		problems := MissingNotificationFields(&Notification{
			Summary:    "当前阶段需要人工处理。",
			Highlights: []string{"缺少继续条件"},
		}, event)
		joined := strings.Join(problems, "; ")
		if !strings.Contains(joined, "notification.actions is required") {
			t.Fatalf("%s without actions must fail, got: %s", event, joined)
		}
		if !strings.Contains(joined, "notification.next is required") {
			t.Fatalf("%s without next must fail, got: %s", event, joined)
		}
	}
}

func TestNotificationFieldsRejectInternalImplementationDetails(t *testing.T) {
	n := &Notification{
		Summary:    "DEMO-63 开发完成，提交 HEAD abcdef0，npm-test-self-test.log 全绿，revision 9，sha256 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef。",
		Highlights: []string{"核心改动已实现"},
		Next:       "进入 simple_self_test 阶段；verify_artifacts、publish_git、publish_documents、prepare_notification 四个动作均有 completed 回执。",
	}
	problems := MissingNotificationFields(n, NoticeNodeCompleted)
	joined := strings.Join(problems, "; ")
	for _, want := range []string{"issue identifier", "commit or hash", "log or source file", "stage key or internal action"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing problem %s in %s", want, joined)
		}
	}
}

func TestNotificationFieldsRejectWorkflowConfiguration(t *testing.T) {
	n := &Notification{
		Summary:    "归档内容核对完成。按流程配置 writeback=no，不回写团队知识库；用户决定来自流程配置与本任务记录，无待确认的知识库修改内容。",
		Highlights: []string{"本次未回写团队知识库"},
		Next:       "接下来进入 awaiting_approval 阶段。",
	}
	problems := MissingNotificationFields(n, NoticeNodeCompleted)
	joined := strings.Join(problems, "; ")
	for _, want := range []string{"workflow variable or configuration", "engine state"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing problem %s in %s", want, joined)
		}
	}
}

func TestNotificationFieldsAcceptUserFacingSummary(t *testing.T) {
	problems := MissingNotificationFields(&Notification{
		Summary:    "本阶段开发完成。",
		Highlights: []string{"核心改动已经实现", "测试通过", "验收标准全部满足"},
		Next:       "接下来进入自测，重点确认默认配置和显式参数都符合预期。",
	}, NoticeNodeCompleted)
	if len(problems) != 0 {
		t.Fatalf("user-facing notification must be valid, got: %v", problems)
	}
}

func TestNotificationFieldsRequireStructuredLayout(t *testing.T) {
	problems := MissingNotificationFields(&Notification{
		Summary: "开发完成，核心改动已经实现，测试通过，验收标准全部满足，文档同步更新，接下来进入自测。",
		Next:    "进入自测",
	}, NoticeNodeCompleted)
	if !strings.Contains(strings.Join(problems, "; "), "notification.highlights is required") {
		t.Fatalf("missing highlights must fail, got: %v", problems)
	}
}

func TestNotificationFieldsAggregatesAllProblems(t *testing.T) {
	problems := MissingNotificationFields(&Notification{
		Questions: []NotificationQuestion{{ID: "Q-1"}},
		Document:  &NotificationDocument{Title: "doc", URL: "not-a-url"},
		Actions:   []string{""},
	}, NoticeApprovalNeeded)
	joined := strings.Join(problems, "; ")
	for _, want := range []string{"questions[0].text", "questions[0].impact", "questions[0].recommendation", "document.url"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing problem %s in %s", want, joined)
		}
	}
}

func TestNotificationEventForStatus(t *testing.T) {
	cases := map[string]string{
		"awaiting_approval": NoticeApprovalNeeded,
		"blocked":           NoticeBlocked,
		"failed":            NoticeBlocked,
		"ready":             NoticeNodeCompleted,
		"completed":         NoticeNodeCompleted,
		"awaiting_actions":  "",
	}
	for status, want := range cases {
		if got := NotificationEventFor(status); got != want {
			t.Fatalf("NotificationEventFor(%s) = %s, want %s", status, got, want)
		}
	}
}

func TestNotificationEventForResultUsesQuestionsAsApproval(t *testing.T) {
	n := &Notification{Questions: []NotificationQuestion{{ID: "q1", Text: "是否采用 A", Impact: "影响范围", Recommendation: "建议 A"}}, Next: "确认后进入开发"}
	for _, status := range []string{"ready", "completed", "awaiting_actions", "awaiting_approval"} {
		if got := NotificationEventForResult(status, n); got != NoticeApprovalNeeded {
			t.Fatalf("NotificationEventForResult(%s) = %s, want %s", status, got, NoticeApprovalNeeded)
		}
	}
	if got := NotificationEventForResult("blocked", n); got != NoticeBlocked {
		t.Fatalf("blocked event = %s, want %s", got, NoticeBlocked)
	}
}

func TestApprovalNextRejectsExplanations(t *testing.T) {
	for _, next := range []string{
		"进入开发，重点确认默认配置和显式参数都符合预期",
		"确认后进入开发，重点确认配置生效",
		"进入 simple_self_test 阶段；动作均有回执",
	} {
		problems := MissingNotificationFields(&Notification{
			Summary:    "方案已定",
			Highlights: []string{"方案范围已确认"},
			Next:       next,
			Actions:    []string{"请确认方案范围"},
		}, NoticeApprovalNeeded)
		if len(problems) == 0 {
			t.Fatalf("explanation in next must fail: %s", next)
		}
	}
}

func TestMissingStageNotificationFieldsRequiresCaseCategories(t *testing.T) {
	n := &Notification{
		Summary:    "用例设计完成",
		Highlights: []string{"黑盒用例覆盖关键路径", "白盒用例覆盖核心逻辑", "回归用例覆盖默认配置"},
		Next:       "确认后进入开发前评审",
		Actions:    []string{"请确认用例范围"},
	}
	if problems := MissingStageNotificationFields("test_case_design", Result{Outcome: Completed, Notification: n}); len(problems) != 0 {
		t.Fatalf("complete case categories must pass, got: %v", problems)
	}
	n.Highlights = []string{"黑盒用例覆盖关键路径", "白盒用例覆盖核心逻辑"}
	problems := MissingStageNotificationFields("test_case_design", Result{Outcome: Completed, Notification: n})
	if len(problems) != 1 || !strings.Contains(problems[0], "回归") {
		t.Fatalf("missing regression category must fail, got: %v", problems)
	}
}

func TestIntakeNotificationMayNameDeliveryBranch(t *testing.T) {
	n := &Notification{
		Summary:    "按普通开发流程推进，交付到验证完成。",
		Highlights: []string{"交付分支：feature/202612021550-example-filter"},
		Next:       "确认后进入需求理解",
	}
	problems := append(MissingNotificationFields(n, ""), MissingStageNotificationFields("intake", Result{Notification: n})...)
	if len(problems) != 0 {
		t.Fatalf("intake handoff may name the delivery branch, got: %v", problems)
	}
}

func TestNonIntakeNotificationMustNotNameDeliveryBranch(t *testing.T) {
	n := &Notification{
		Summary:    "需求已完成。",
		Highlights: []string{"交付分支：fix/202612021550-example-filter"},
		Next:       "确认后进入方案设计",
	}
	problems := MissingStageNotificationFields("requirement", Result{Notification: n})
	if len(problems) == 0 || !strings.Contains(strings.Join(problems, "; "), "delivery branch") {
		t.Fatalf("non-intake notification must not name the delivery branch, got: %v", problems)
	}
}

func TestPlanResultForStageRejectsDuplicateTestCases(t *testing.T) {
	stage := Stage{
		Title:       "测试用例设计完成",
		Notify:      func() *bool { v := true; return &v }(),
		Transitions: []Transition{{Outcome: Completed, Next: "$done"}},
	}
	n := &Notification{
		Summary:    "用例设计完成",
		Highlights: []string{"黑盒用例覆盖关键路径", "白盒用例覆盖核心逻辑", "回归用例覆盖默认配置"},
		Next:       "确认后进入开发前评审",
	}
	result := Result{
		Outcome:      Completed,
		Summary:      "用例设计完成",
		Notification: n,
		Artifacts: []Artifact{
			{Kind: "test_cases", Path: "docs/cases-review.md"},
			{Kind: "test_cases", Path: "docs/cases-full.md"},
		},
	}
	_, err := PlanResultForStage("test_case_design", stage, Options{}, result)
	if err == nil || !strings.Contains(err.Error(), "canonical test_cases artifact") {
		t.Fatalf("duplicate test_cases artifacts must fail, got: %v", err)
	}
}

func TestStructuredNotificationPostUsesFieldsAndTitle(t *testing.T) {
	n := &Notification{
		Summary:    "方案已定",
		Highlights: []string{"方案范围已确认", "测试用例已补齐"},
		Questions: []NotificationQuestion{{
			ID: "Q-1", Text: "是否采用 A", Impact: "影响范围", Recommendation: "建议 A",
		}},
		QuestionSource: &NotificationQuestionSource{Title: "方案", Section: "第二节", URL: "https://example.com/doc"},
		Actions:        []string{"请确认方案范围"},
		Document:       &NotificationDocument{Title: "变更记录", URL: "https://example.com/change"},
		Next:           "进入开发",
	}
	post, err := StructuredNotificationPost(n, NoticeApprovalNeeded, "方案评审", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(post) == 0 {
		t.Fatal("structured post must not be empty")
	}
	var parsed struct {
		ZhCN struct {
			Title   string                `json:"title"`
			Content [][]map[string]string `json:"content"`
		} `json:"zh_cn"`
	}
	if err := json.Unmarshal(post, &parsed); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parsed.ZhCN.Title, "等待人工确认") || !strings.Contains(parsed.ZhCN.Title, "｜ 方案评审") {
		t.Fatalf("title = %s", parsed.ZhCN.Title)
	}
	flat, _ := json.Marshal(parsed.ZhCN.Content)
	for _, want := range []string{"【本阶段已完成】", "【待确认问题】", "【确认后继续】", "• 方案范围已确认", "是否采用 A", "影响范围", "建议 A", "https://example.com/doc", "进入开发", "变更记录"} {
		if !strings.Contains(string(flat), want) {
			t.Fatalf("post missing %s: %s", want, flat)
		}
	}
	if strings.Contains(string(flat), "请确认方案范围") {
		t.Fatalf("actions must not duplicate question section: %s", flat)
	}
}

func TestStructuredNotificationPostNilIsLegacy(t *testing.T) {
	post, err := StructuredNotificationPost(nil, NoticeNodeCompleted, "实现", nil)
	if err != nil || len(post) != 0 {
		t.Fatalf("nil notification must return nil post, got %s err %v", post, err)
	}
}

func TestStructuredNotificationPostBlockedShowsHumanAction(t *testing.T) {
	n := &Notification{
		Summary:    "当前阶段缺少继续条件，流程已暂停。",
		Highlights: []string{"方案中的一项约束尚未确认"},
		Actions:    []string{"请在当前任务评论中补充该约束的取值"},
		Next:       "补充后继续推进。",
	}
	post, err := StructuredNotificationPost(n, NoticeBlocked, "需求完成", nil)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		ZhCN struct {
			Title   string                `json:"title"`
			Content [][]map[string]string `json:"content"`
		} `json:"zh_cn"`
	}
	if err := json.Unmarshal(post, &parsed); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(parsed.ZhCN.Title, "流程需要处理") || !strings.Contains(parsed.ZhCN.Title, "｜") {
		t.Fatalf("title = %s", parsed.ZhCN.Title)
	}
	flat, _ := json.Marshal(parsed.ZhCN.Content)
	for _, want := range []string{"【当前情况】", "【需要你处理】", "请在当前任务评论中补充该约束的取值", "【处理后继续】"} {
		if !strings.Contains(string(flat), want) {
			t.Fatalf("post missing %s: %s", want, flat)
		}
	}
}

func TestStructuredNotificationPostCardLayout(t *testing.T) {
	n := &Notification{Summary: "本阶段开发完成。", Highlights: []string{"核心改动已实现", "测试通过"}, Next: "进入自测", Document: &NotificationDocument{Title: "变更记录", URL: "https://example.com/change"}}
	post, err := StructuredNotificationPost(n, NoticeNodeCompleted, "开发", nil)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		ZhCN struct {
			Title   string                `json:"title"`
			Content [][]map[string]string `json:"content"`
		} `json:"zh_cn"`
	}
	if err := json.Unmarshal(post, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.ZhCN.Title != "✅ 阶段完成 ｜ 开发" {
		t.Fatalf("title = %q", parsed.ZhCN.Title)
	}
	flat, _ := json.Marshal(parsed.ZhCN.Content)
	for _, want := range []string{"本阶段开发完成。", "【完成情况】", "• 核心改动已实现", "【下一步】", "【相关文档】", `"text":" "`} {
		if !strings.Contains(string(flat), want) {
			t.Fatalf("post missing %q: %s", want, flat)
		}
	}
	// Title already carries status+stage; no redundant step/status lines.
	if strings.Contains(string(flat), "当前步骤：") || strings.Contains(string(flat), "当前状态：") {
		t.Fatalf("post has redundant status lines: %s", flat)
	}
}

func TestNotificationPostWithoutImagesKeepsPostCarrier(t *testing.T) {
	post, err := NotificationPost("归档完成。", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(post) == 0 || !strings.Contains(string(post), "归档完成") {
		t.Fatalf("no post carrier without images: %s err %v", post, err)
	}
}

func TestStageStartNoticeAndPost(t *testing.T) {
	text := StageStartNotice()
	if text != "🚀 任务开始" {
		t.Fatalf("task start notice = %q", text)
	}
	post, err := StageStartPost()
	if err != nil || len(post) == 0 {
		t.Fatalf("task start post empty: %s err %v", post, err)
	}
	var parsed struct {
		ZhCN struct {
			Title   string                `json:"title"`
			Content [][]map[string]string `json:"content"`
		} `json:"zh_cn"`
	}
	if err := json.Unmarshal(post, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.ZhCN.Title != "🚀 任务开始" {
		t.Fatalf("task start title = %q", parsed.ZhCN.Title)
	}
	flat, _ := json.Marshal(parsed.ZhCN.Content)
	if !strings.Contains(string(flat), "任务已开始") {
		t.Fatalf("task start body = %s", flat)
	}
	// No internal stage name should leak into a task-start notice.
	if strings.Contains(string(post), "开发前记录") || strings.Contains(string(post), "阶段") {
		t.Fatalf("task start post has stage detail: %s", post)
	}
}

func TestStructuredNotificationPostVisualLayout(t *testing.T) {
	n := &Notification{
		Summary:    "本阶段开发完成。",
		Highlights: []string{"核心改动已实现", "测试通过"},
		Next:       "进入自测",
	}
	post, err := StructuredNotificationPost(n, NoticeNodeCompleted, "开发", nil)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		ZhCN struct {
			Title   string                `json:"title"`
			Content [][]map[string]string `json:"content"`
		} `json:"zh_cn"`
	}
	if err := json.Unmarshal(post, &parsed); err != nil {
		t.Fatal(err)
	}
	flat, _ := json.Marshal(parsed.ZhCN.Content)
	// Visual anchors must be present for a card-like render.
	for _, want := range []string{"💬 ", "📌 【完成情况】", "➡️ 【下一步】"} {
		if !strings.Contains(string(flat), want) {
			t.Fatalf("post missing visual element %q: %s", want, flat)
		}
	}
	// Business text and the exact section tokens must survive verbatim so the
	// flattened issue comment stays readable for agents and humans alike.
	for _, want := range []string{"本阶段开发完成。", "【完成情况】", "• 核心改动已实现", "• 测试通过", "【下一步】", "进入自测"} {
		if !strings.Contains(string(flat), want) {
			t.Fatalf("post missing business text %q: %s", want, flat)
		}
	}
	// The post ends on the last business line; no decorative divider is appended.
	rows := parsed.ZhCN.Content
	if len(rows) < 2 {
		t.Fatalf("too few paragraphs: %d", len(rows))
	}
	last := ""
	for _, span := range rows[len(rows)-1] {
		last += span["text"]
	}
	if strings.Contains(last, "━━") || strings.TrimSpace(last) == "" {
		t.Fatalf("last paragraph must be business text, got %q", last)
	}
}

func TestStructuredNotificationPostOmitsDuplicateQuestionSource(t *testing.T) {
	const reader = "https://example.com/reader"
	n := &Notification{
		Summary:    "方案已完成。",
		Highlights: []string{"方案范围已确认"},
		Questions:  []NotificationQuestion{{ID: "Q-1", Text: "是否确认范围？", Impact: "影响开发", Recommendation: "建议确认"}},
		QuestionSource: &NotificationQuestionSource{
			Title: "需求开发记录（阅读版）", Section: "待确认", URL: reader,
		},
		Document: &NotificationDocument{Title: "需求开发记录（阅读版）", URL: reader},
		Next:     "进入开发",
	}
	post, err := StructuredNotificationPost(n, NoticeApprovalNeeded, "方案确认", nil)
	if err != nil {
		t.Fatal(err)
	}
	flat, _ := json.Marshal(post)
	if strings.Contains(string(flat), "问题来源") {
		t.Fatalf("duplicate reading link must not appear as question source: %s", flat)
	}
	if !strings.Contains(string(flat), reader) {
		t.Fatalf("reading link must remain in related documents: %s", flat)
	}
}
