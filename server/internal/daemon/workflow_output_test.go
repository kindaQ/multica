package daemon

import (
	"context"
	"encoding/json"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowDeclaredResultDoesNotRequireAgentDispatch(t *testing.T) {
	result, err := decodeWorkflowOutput([]byte(`{"outcome":"completed","summary":"Implementation and checks completed","artifacts":[{"kind":"change_record","path":"docs/change.md"}]}`))
	if err != nil || result.Outcome != wf.Completed || len(result.Artifacts) != 1 {
		t.Fatalf("result not decoded: %+v %v", result, err)
	}
	for _, text := range []string{`Done; please ask tester`, `{"outcome":"completed"}`, `{"outcome":"completed","summary":"Done"} trailing`, `{"outcome":"completed","summary":"Done","next_agent":"tester"}`} {
		if _, err := decodeWorkflowOutput([]byte(text)); err == nil {
			t.Fatalf("invalid result accepted: %s", text)
		}
	}
}

func TestWorkflowOutputTransportUsesDeclaredFileAndTaskIdentity(t *testing.T) {
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.URL.Path == "/api/daemon/tasks/task-a/workflow/results" && string(body["step_id"]) != `"step-a"` {
			t.Error("wrong step", string(body["step_id"]))
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	d := &Daemon{client: NewClient(srv.URL)}
	file := filepath.Join(t.TempDir(), "result.json")
	if err := os.WriteFile(file, []byte(`{"outcome":"completed","summary":"Checked existing work"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.submitWorkflowOutput(context.Background(), Task{ID: "task-a", WorkflowStepID: "step-a"}, file, "ordinary text"); err != nil {
		t.Fatal(err)
	}
	if err := d.submitWorkflowOutput(context.Background(), Task{ID: "task-b", WorkflowReplyOnly: true}, file+"-missing", `{"human_response":{"intent":"decline","expected_version":"reviewed"}}`); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 || requests[1] != "/api/daemon/tasks/task-b/workflow/human-responses" {
		t.Fatal(requests)
	}
	if err := d.submitWorkflowOutput(context.Background(), Task{ID: "task-c"}, file+"-missing", "please continue"); err == nil {
		t.Fatal("prose became a stage result")
	}
	if len(requests) != 2 {
		t.Fatal("invalid output contacted server")
	}
}

func TestWorkflowDeclaredResultAcceptsNotificationFields(t *testing.T) {
	raw := []byte(`{"outcome":"completed","summary":"Done","notification":{"summary":"方案已定","next":"进入开发","questions":[{"id":"Q-1","text":"是否采用 A","impact":"影响验收","recommendation":"建议 A"}],"question_source":{"title":"方案","section":"第二节","url":"https://example.com/doc"},"actions":["确认通过"],"document":{"title":"变更记录","url":"https://example.com/change"}}}`)
	result, err := decodeWorkflowOutput(raw)
	if err != nil {
		t.Fatalf("notification fields must survive strict decode: %v", err)
	}
	if result.Notification == nil || len(result.Notification.Questions) != 1 || result.Notification.Questions[0].ID != "Q-1" {
		t.Fatalf("notification not decoded: %+v", result.Notification)
	}
	if result.Notification.QuestionSource == nil || result.Notification.QuestionSource.URL != "https://example.com/doc" {
		t.Fatalf("question source not decoded: %+v", result.Notification.QuestionSource)
	}
}

func TestWorkflowDeclaredResultMovesTopLevelDocumentIntoNotification(t *testing.T) {
	raw := []byte(`{"outcome":"completed","summary":"Done","document":{"title":"变更记录","url":"https://example.com/change"},"notification":{"summary":"开发前记录已创建","highlights":["记录已创建"],"next":"进入开发"}}`)
	result, err := decodeWorkflowOutput(raw)
	if err != nil {
		t.Fatalf("top-level document must be accepted: %v", err)
	}
	if result.Document != nil {
		t.Fatalf("top-level document must not be forwarded: %+v", result.Document)
	}
	if result.Notification == nil || result.Notification.Document == nil || result.Notification.Document.URL != "https://example.com/change" {
		t.Fatalf("document was not moved into notification: %+v", result.Notification)
	}
}

func TestWorkflowDeclaredResultAcceptsFencedJSONWithProse(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "prose prefix and fenced block",
			text: "Task judgment complete. The request matches the simple flow.\n\n```json\n{\"outcome\":\"completed\",\"summary\":\"判定为简单流程\",\"notification\":{\"summary\":\"结果摘要\",\"next\":\"进入下一阶段\"}}\n```",
		},
		{
			name: "bare fenced block",
			text: "```json\n{\"outcome\":\"completed\",\"summary\":\"已完成\"}\n```",
		},
		{
			name: "fenced block with trailing prose",
			text: "```json\n{\"outcome\":\"completed\",\"summary\":\"已完成\"}\n```\n以上为阶段结果。",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := decodeWorkflowOutput([]byte(tc.text))
			if err != nil {
				t.Fatalf("fenced result must be accepted: %v", err)
			}
			if result.Outcome != wf.Completed || strings.TrimSpace(result.Summary) == "" {
				t.Fatalf("wrong result: %+v", result)
			}
			if strings.Contains(tc.text, "notification") && (result.Notification == nil || result.Notification.Next != "进入下一阶段") {
				t.Fatalf("notification inside fence not decoded: %+v", result.Notification)
			}
		})
	}
}

func TestWorkflowDeclaredResultAcceptsBareJSONAfterProse(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{
			name: "prose prefix and bare json",
			text: "I'll start by reading the workflow context to understand this stage's requirements.\n\n" +
				`{"outcome":"completed","summary":"已完成简单流程判定","notification":{"summary":"结果摘要","next":"进入准备阶段"}}`,
		},
		{
			name: "bare json only",
			text: `{"outcome":"completed","summary":"已完成"}`,
		},
		{
			name: "other json in prose before the result",
			text: "The config {\"timeout\":15} was noted. Result: " +
				`{"outcome":"completed","summary":"已完成"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := decodeWorkflowOutput([]byte(tc.text))
			if err != nil {
				t.Fatalf("bare result must be accepted: %v", err)
			}
			if result.Outcome != wf.Completed || strings.TrimSpace(result.Summary) == "" {
				t.Fatalf("wrong result: %+v", result)
			}
			if strings.Contains(tc.text, "notification") && (result.Notification == nil || result.Notification.Next != "进入准备阶段") {
				t.Fatalf("notification in bare json not decoded: %+v", result.Notification)
			}
		})
	}
}

func TestWorkflowBareJSONStillRejectsInvalidContent(t *testing.T) {
	for _, text := range []string{
		"Explanation first:\n{\"outcome\":\"completed\",\"summary\":\"ok\"}\nabove is the result", // trailing prose
		"Notes {\"foo\":1} then more prose without a result",                                      // json in prose, no result at end
		"Explanation.\n{\"outcome\":\"completed\",\"summary\":\"ok\",\"bogus\":1}",                // unknown field
		"Explanation.\n{\"outcome\":\"completed\"}",                                               // missing summary
		"Explanation.\n{\"outcome\":\"completed\",\"summary\":\"ok\"} trailing",                   // trailing content after object
		"no json here", // plain prose
	} {
		if _, err := decodeWorkflowOutput([]byte(text)); err == nil {
			t.Fatalf("invalid bare result accepted: %s", text)
		}
	}
}

func TestWorkflowFencedJSONStillRejectsInvalidContent(t *testing.T) {
	for _, text := range []string{
		"Here is the result:\n```json\n{\"outcome\":\"completed\"}\n```",                  // missing summary
		"Here:\n```json\n{\"outcome\":\"completed\",\"summary\":\"ok\",\"bogus\":1}\n```", // unknown field
		"Here:\n```json\n{\"outcome\":\"completed\",\"summary\":\"ok\"} trailing\n```",    // trailing content in block
		"no json fence here", // plain prose
	} {
		if _, err := decodeWorkflowOutput([]byte(text)); err == nil {
			t.Fatalf("invalid fenced result accepted: %s", text)
		}
	}
}
