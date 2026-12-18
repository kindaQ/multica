package handler

import "testing"

func TestIsWorkflowHumanResponseComment(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"envelope", `{"human_response":{"step_id":"x","intent":"approve"}}`, true},
		{"whitespace", "  \n{\"human_response\":{\"intent\":\"resume\"}}  ", true},
		{"extra key", `{"human_response":{"intent":"approve"},"note":"hi"}`, false},
		{"normal json", `{"foo":"bar"}`, false},
		{"plain approval", "本阶段成果确认通过，继续下一阶段。", false},
		{"mention only", `{"human_response":"approve"}`, true},
		{"malformed", `{"human_response":`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isWorkflowHumanResponseComment(c.in); got != c.want {
				t.Fatalf("isWorkflowHumanResponseComment(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}
