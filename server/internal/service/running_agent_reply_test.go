package service

import "testing"

func TestRunningAgentReplyFromSettings(t *testing.T) {
	cases := []struct {
		name     string
		settings string
		want     string
	}{
		{"empty defaults to steer", "", RunningAgentReplySteer},
		{"invalid json defaults to steer", "{", RunningAgentReplySteer},
		{"missing key defaults to steer", `{"other":true}`, RunningAgentReplySteer},
		{"steer", `{"running_agent_reply":"steer"}`, RunningAgentReplySteer},
		{"after_run", `{"running_agent_reply":"after_run"}`, RunningAgentReplyAfterRun},
		{"unknown value defaults to steer", `{"running_agent_reply":"queue"}`, RunningAgentReplySteer},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RunningAgentReplyFromSettings([]byte(tc.settings)); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestValidRunningAgentReply(t *testing.T) {
	if !ValidRunningAgentReply("steer") || !ValidRunningAgentReply("after_run") {
		t.Fatal("expected both modes to be valid")
	}
	if ValidRunningAgentReply("queue") || ValidRunningAgentReply("") {
		t.Fatal("unexpected mode accepted")
	}
}
