package workflow

import (
	"github.com/google/uuid"
	"strings"
	"testing"
)

func TestNotificationImagesApplyToEveryOutcome(t *testing.T) {
	image := NotificationImage{ImageKey: "img_v3_example", InstallationID: uuid.NewString(), Caption: "Preview"}
	stage := Stage{Transitions: []Transition{{Outcome: Completed, Next: "$done"}, {Outcome: Rework, Next: "$done"}}}
	for _, outcome := range []Outcome{Completed, Rework, Blocked, Failed, Incomplete} {
		if _, err := PlanResult(stage, Options{"mode": "full", "completion_target": "development"}, Result{Outcome: outcome, Summary: "Report", NotificationImages: []NotificationImage{image}}); err != nil {
			t.Fatal(outcome, err)
		}
	}
	raw, err := NotificationPost(strings.Repeat(`"`, 16000), []NotificationImage{image})
	if err != nil || len(raw) > 19*1024 || !strings.Contains(string(raw), "img_v3_example") {
		t.Fatal("image post did not fit safely", err)
	}
	other := image
	other.InstallationID = uuid.NewString()
	if err := ValidateNotificationImages([]NotificationImage{image, other}); err == nil {
		t.Fatal("images from different bots accepted")
	}
}

func TestNotificationCommentTextCarriesStructuredOutcome(t *testing.T) {
	n := &Notification{
		Summary:    "物料清单默认每页条数配置化的需求分析已完成，等待确认。",
		Highlights: []string{"已明确默认值为 20。", "已补充非法值回退用例。"},
		Questions: []NotificationQuestion{{
			ID: "Q1", Text: "是否按该范围开发？", Impact: "决定默认分页行为。", Recommendation: "采用配置值。",
		}},
		QuestionSource: &NotificationQuestionSource{Title: "原始需求", URL: "https://example.com/issues/73"},
		Actions:        []string{"请确认范围是否符合预期。"},
		Next:           "确认通过后进入方案设计。",
	}
	text := NotificationCommentText(n, NoticeApprovalNeeded)
	for _, want := range []string{
		n.Summary,
		"【本阶段已完成】", "• 已明确默认值为 20。", "• 已补充非法值回退用例。",
		"【待确认问题】", "- Q1 是否按该范围开发？", "影响：决定默认分页行为。", "建议：采用配置值。", "问题来源：原始需求",
		"【确认后继续】", "确认通过后进入方案设计。",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("comment text missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "【需要你确认】") || strings.Contains(text, "请确认范围是否符合预期。") {
		t.Fatalf("actions must not duplicate question section:\n%s", text)
	}
	if got := NotificationCommentText(nil, NoticeApprovalNeeded); got != "" {
		t.Fatalf("nil notification should render empty text, got %q", got)
	}
}

func TestNotificationCommentTextCarriesDocumentLinks(t *testing.T) {
	n := &Notification{
		Summary:  "需求说明已归档并发布交付产物网页。",
		Document: &NotificationDocument{Title: "交付产物网页", URL: "https://example.com/artifacts/page"},
		Next:     "确认后进入方案设计",
	}
	published := []NotificationDocument{
		{Title: "交付产物网页", URL: "https://example.com/artifacts/page"},
		{Title: "需求说明", URL: "https://example.com/artifacts/spec"},
	}
	text := NotificationCommentText(n, NoticeBlocked, published...)
	for _, want := range []string{
		"【相关文档】",
		"- 交付产物网页：https://example.com/artifacts/page",
		"- 需求说明：https://example.com/artifacts/spec",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("comment text missing %q:\n%s", want, text)
		}
	}
	if strings.Count(text, "https://example.com/artifacts/page") != 1 {
		t.Fatalf("duplicate document URL rendered in comment:\n%s", text)
	}
}

func TestNotificationCommentTextCarriesQuestionSourceURL(t *testing.T) {
	n := &Notification{
		Summary:        "待确认",
		Questions:      []NotificationQuestion{{ID: "Q1", Text: "是否采用 A？", Impact: "影响范围", Recommendation: "建议 A"}},
		QuestionSource: &NotificationQuestionSource{Title: "原始需求", URL: "https://example.com/issues/73"},
	}
	text := NotificationCommentText(n, NoticeApprovalNeeded)
	if !strings.Contains(text, "问题来源：原始需求（https://example.com/issues/73）") {
		t.Fatalf("comment missing question source URL:\n%s", text)
	}
	n.Document = &NotificationDocument{Title: "原始需求", URL: "https://example.com/issues/73"}
	text = NotificationCommentText(n, NoticeApprovalNeeded)
	if strings.Contains(text, "问题来源：") {
		t.Fatalf("question source duplicating the document must be suppressed:\n%s", text)
	}
}

func TestNotificationCommentTextUsesEventSectionLabels(t *testing.T) {
	n := &Notification{Summary: "完成", Highlights: []string{"分点"}, Actions: []string{"动作"}, Next: "下一步"}
	approved := NotificationCommentText(n, NoticeApprovalNeeded)
	if !strings.Contains(approved, "【本阶段已完成】") || !strings.Contains(approved, "【需要你确认】") || !strings.Contains(approved, "【确认后继续】") {
		t.Fatalf("approval labels missing:\n%s", approved)
	}
	completed := NotificationCommentText(n, NoticeNodeCompleted)
	if !strings.Contains(completed, "【完成情况】") || !strings.Contains(completed, "【下一步】") {
		t.Fatalf("completion labels missing:\n%s", completed)
	}
	blocked := NotificationCommentText(n, NoticeBlocked)
	if !strings.Contains(blocked, "【当前情况】") || !strings.Contains(blocked, "【需要你处理】") {
		t.Fatalf("blocked labels missing:\n%s", blocked)
	}
}
