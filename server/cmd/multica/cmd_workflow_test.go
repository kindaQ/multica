package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestWorkflowHelpNeverRequiresAuthenticationOrInput(t *testing.T) {
	for _, name := range []string{"validate", "describe", "publish", "list", "releases", "get", "context", "start", "submit", "human-response", "enable", "cancel"} {
		t.Run(name, func(t *testing.T) {
			cmd := newWorkflowCommand()
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			cmd.SetArgs([]string{name, "--help"})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "Usage:") {
				t.Fatal("missing public usage", out.String())
			}
		})
	}
}

func TestWorkflowRejectsMissingInputBeforeConnecting(t *testing.T) {
	cmd := newWorkflowCommand()
	cmd.SetArgs([]string{"submit"})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "--input") {
		t.Fatalf("wrong error: %v", err)
	}
}
