package service

import "testing"

func TestParseIssueSteer(t *testing.T) {
	for _, tc := range []struct {
		input, body string
		match       bool
	}{
		{"/steer change direction", "change direction", true},
		{" \n/STEER\n新指令", "新指令", true},
		{"/steer", "", true}, {"/steering x", "", false},
		{"quoted /steer x", "", false}, {"", "", false},
	} {
		body, match := ParseIssueSteer(tc.input)
		if body != tc.body || match != tc.match {
			t.Fatalf("%q: got %q %v", tc.input, body, match)
		}
	}
}

func TestIssueSteerCapabilityRequiresNewDeclaration(t *testing.T) {
	for _, tc := range []struct {
		metadata string
		want     bool
	}{
		{"", false}, {"{}", false}, {"invalid", false},
		{`{"capabilities":["codex-steer-v1"]}`, false},
		{`{"capabilities":["issue-steer-v1"]}`, true},
	} {
		if got := IssueSteerCapability([]byte(tc.metadata)); got != tc.want {
			t.Fatalf("%s: %v", tc.metadata, got)
		}
	}
}
