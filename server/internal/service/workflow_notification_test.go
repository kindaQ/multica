package service

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestDuplicateWorkflowNotice(t *testing.T) {
	step := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	other := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	notice := db.WorkflowNotification{StepID: step, Content: "开发完成\n\n同一份结果"}

	cases := []struct {
		name    string
		notices []db.WorkflowNotification
		step    pgtype.UUID
		content string
		want    bool
	}{
		{"identical", []db.WorkflowNotification{notice}, step, "开发完成\n\n同一份结果", true},
		{"whitespace", []db.WorkflowNotification{notice}, step, "  开发完成\n\n同一份结果  ", true},
		{"other step", []db.WorkflowNotification{notice}, other, "开发完成\n\n同一份结果", false},
		{"different content", []db.WorkflowNotification{notice}, step, "开发完成\n\n新的结果", false},
		{"empty", nil, step, "开发完成", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := duplicateWorkflowNotice(c.notices, c.step, c.content) != nil
			if got != c.want {
				t.Fatalf("duplicateWorkflowNotice() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestHasNotificationDocument(t *testing.T) {
	cases := []struct {
		name string
		n    *wf.Notification
		want bool
	}{
		{"nil notification", nil, false},
		{"no document", &wf.Notification{}, false},
		{"empty url", &wf.Notification{Document: &wf.NotificationDocument{Title: "阅读版"}}, false},
		{"with url", &wf.Notification{Document: &wf.NotificationDocument{Title: "阅读版", URL: "https://example.com/reader"}}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := hasNotificationDocument(c.n); got != c.want {
				t.Fatalf("hasNotificationDocument() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestStripSelfIssueQuestionSource(t *testing.T) {
	issueID := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	note := &wf.Notification{QuestionSource: &wf.NotificationQuestionSource{
		Title: "需求 · 待确认问题",
		URL:   "http://example.com/issues/" + util.UUIDToString(issueID),
	}}
	stripSelfIssueQuestionSource(note, issueID)
	if note.QuestionSource != nil {
		t.Fatalf("self-referential issue source must be removed: %+v", note.QuestionSource)
	}

	other := &wf.Notification{QuestionSource: &wf.NotificationQuestionSource{
		Title: "原始需求",
		URL:   "https://example.com/doc/1",
	}}
	stripSelfIssueQuestionSource(other, issueID)
	if other.QuestionSource == nil {
		t.Fatal("independent question source must be preserved")
	}
}
