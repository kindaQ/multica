package service

import (
	"encoding/json"
	"testing"

	wf "github.com/multica-ai/multica/server/internal/workflow"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestWorkflowVerifiedArtifactsInjectsBriefURL(t *testing.T) {
	receipt := wf.ActionReceipt{
		Status:   "completed",
		Summary:  "已发布或更新交付产物网页。",
		Evidence: json.RawMessage(`{"brief_url":"https://example.org/artifacts/preview","brief_title":"交付产物网页"}`),
	}
	raw, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	result := wf.Result{Outcome: wf.Completed, Notification: &wf.Notification{Summary: "方案已完成。"}}
	verified, err := workflowVerifiedArtifacts(result, []db.WorkflowAction{{ActionName: "publish_brief", Receipt: raw}})
	if err != nil {
		t.Fatal(err)
	}
	if verified.Notification == nil || verified.Notification.Document == nil {
		t.Fatal("brief URL must populate notification.document")
	}
	want := "https://example.org/artifacts/preview"
	if verified.Notification.Document.URL != want || verified.Notification.Document.Title != "交付产物网页" {
		t.Fatalf("document wrong: %+v", verified.Notification.Document)
	}
	if len(verified.PublishedDocuments) != 1 || verified.PublishedDocuments[0].URL != want {
		t.Fatalf("published documents wrong: %+v", verified.PublishedDocuments)
	}
}

func TestWorkflowVerifiedArtifactsKeepsAgentDocumentOverBrief(t *testing.T) {
	receipt := wf.ActionReceipt{
		Status:   "completed",
		Summary:  "ok",
		Evidence: json.RawMessage(`{"brief_url":"https://example.org/artifacts/aaa"}`),
	}
	raw, _ := json.Marshal(receipt)
	result := wf.Result{Outcome: wf.Completed, Notification: &wf.Notification{
		Summary:  "方案已完成。",
		Document: &wf.NotificationDocument{Title: "交付产物网页", URL: "https://example.org/artifacts/from-agent"},
	}}
	verified, err := workflowVerifiedArtifacts(result, []db.WorkflowAction{{ActionName: "publish_brief", Receipt: raw}})
	if err != nil {
		t.Fatal(err)
	}
	if verified.Notification.Document.URL != "https://example.org/artifacts/from-agent" {
		t.Fatalf("agent-supplied document must be preserved: %+v", verified.Notification.Document)
	}
}
