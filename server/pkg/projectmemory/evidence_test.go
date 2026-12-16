package projectmemory

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestEvidenceSanitizingAndBudgets(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{"kind": "run_message", "type": "tool_call", "input": map[string]any{"sql": "SELECT id FROM users WHERE id = :id", "password": "private-value", "nested": []any{map[string]any{"access_token": "secret-value"}}}, "output": strings.Repeat("x", 12000), "images": []any{map[string]any{"type": "image_url", "image_url": "https://private/image"}}, "audio": map[string]any{"data": "sound-payload"}, "content": "data:image/png;base64,aGVsbG8="})
	clean := SanitizeEvidence(raw)
	for _, secret := range []string{"private-value", "secret-value", "https://private/image", "sound-payload", "aGVsbG8="} {
		if strings.Contains(string(clean), secret) {
			t.Fatalf("exposed %s", secret)
		}
	}
	var body map[string]any
	if err := json.Unmarshal(clean, &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(clean), "SELECT id FROM users") || !strings.Contains(string(clean), "[image omitted]") {
		t.Fatal(string(clean))
	}
	if EstimateTokens(body["output"].(string)) > ToolOutputTokenBudget {
		t.Fatal("tool output exceeded token budget")
	}
	rows := []Evidence{}
	for i := 0; i < 80; i++ {
		rows = append(rows, Evidence{ID: "tool", Content: clean})
	}
	user, _ := json.Marshal(map[string]any{"kind": "chat_message", "role": "user", "content": strings.Repeat("测试偏好", 2000)})
	final, _ := json.Marshal(map[string]any{"kind": "run", "result": map[string]any{"output": "Verified database lookup using the supplied parameters."}})
	rows = append(rows, Evidence{ID: "user", Content: SanitizeEvidence(user)}, Evidence{ID: "final", Content: SanitizeEvidence(final)})
	selected := SelectEvidence(rows)
	encoded, _ := json.Marshal(selected)
	if EstimateTokens(string(encoded)) > EvidenceTokenBudget {
		t.Fatal("batch exceeded token budget")
	}
	if !strings.Contains(string(encoded), `"message_id":"user"`) || !strings.Contains(string(encoded), `"message_id":"final"`) {
		t.Fatal("important evidence crowded out by tools")
	}
	if len(selected) >= len(rows) {
		t.Fatal("large batch was not bounded")
	}
}

func TestIdleDuration(t *testing.T) {
	for _, tc := range []struct {
		settings string
		hours    time.Duration
	}{{`{}`, 3}, {`{"memory_idle_hours":6}`, 6}, {`{"memory_idle_hours":0}`, 3}, {`{"memory_idle_hours":2.5}`, 3}, {`{"memory_idle_hours":"6"}`, 3}} {
		if got := IdleDuration([]byte(tc.settings)); got != tc.hours*time.Hour {
			t.Fatalf("%s: %s", tc.settings, got)
		}
	}
}

func TestStructuredToolOutputBudget(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{"kind": "run_message", "type": "tool_result", "output": []string{strings.Repeat("结果", 1800), strings.Repeat("结果", 1800)}})
	var body map[string]any
	if err := json.Unmarshal(SanitizeEvidence(raw), &body); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(body["output"])
	if EstimateTokens(string(out)) > ToolOutputTokenBudget {
		t.Fatal("structured output exceeded its shared budget")
	}
}
