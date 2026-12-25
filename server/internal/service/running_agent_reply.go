package service

import "encoding/json"

const (
	WorkspaceSettingsRunningAgentReplyKey = "running_agent_reply"
	RunningAgentReplySteer                = "steer"
	RunningAgentReplyAfterRun             = "after_run"
)

// RunningAgentReplyFromSettings resolves the workspace-wide running reply mode.
// Steering is the default, matching the composer's default preference.
func RunningAgentReplyFromSettings(settings []byte) string {
	if len(settings) == 0 {
		return RunningAgentReplySteer
	}
	var stored map[string]json.RawMessage
	if err := json.Unmarshal(settings, &stored); err != nil {
		return RunningAgentReplySteer
	}
	raw, ok := stored[WorkspaceSettingsRunningAgentReplyKey]
	if !ok {
		return RunningAgentReplySteer
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return RunningAgentReplySteer
	}
	switch value {
	case RunningAgentReplySteer, RunningAgentReplyAfterRun:
		return value
	default:
		return RunningAgentReplySteer
	}
}

func ValidRunningAgentReply(value string) bool {
	return value == RunningAgentReplySteer || value == RunningAgentReplyAfterRun
}
