package workflow

import (
	"strings"
	"testing"
	"time"
)

func TestReliabilityDefaultsKeepLegacyBehaviour(t *testing.T) {
	stage := Stage{}
	timeout, lease, approval, action, maxRecovery := stage.Reliability()
	if timeout != 0 || lease != 0 || approval != 0 || action != 0 {
		t.Fatalf("unset durations must stay disabled, got %v/%v/%v/%v", timeout, lease, approval, action)
	}
	if maxRecovery != 1 {
		t.Fatalf("default max_recovery must remain 1, got %d", maxRecovery)
	}
}

func TestReliabilityParsesExplicitDurations(t *testing.T) {
	stage := Stage{
		Timeout:         "30m",
		LeaseDuration:   "5m",
		ApprovalTimeout: "72h",
		ActionTimeout:   "15m",
		MaxRecovery:     3,
	}
	timeout, lease, approval, action, maxRecovery := stage.Reliability()
	if timeout != 30*time.Minute || lease != 5*time.Minute || approval != 72*time.Hour || action != 15*time.Minute {
		t.Fatalf("duration parse mismatch: %v/%v/%v/%v", timeout, lease, approval, action)
	}
	if maxRecovery != 3 {
		t.Fatalf("max_recovery mismatch: %d", maxRecovery)
	}
}

func TestReliabilityRejectsInvalidDurations(t *testing.T) {
	for _, raw := range []string{"abc", "-5m", "0s", "31d"} {
		bundle := testBundle()
		bundle.YAML = strings.Replace(bundle.YAML, "    title: Requirements", "    title: Requirements\n    timeout: "+raw, 1)
		if _, err := Compile(bundle); err == nil {
			t.Errorf("invalid timeout %q must be rejected at publish time", raw)
		}
	}
}

func TestReliabilityRejectsExcessiveRecovery(t *testing.T) {
	bundle := testBundle()
	bundle.YAML = strings.Replace(bundle.YAML, "    title: Requirements", "    title: Requirements\n    max_recovery: 99", 1)
	if _, err := Compile(bundle); err == nil {
		t.Fatal("max_recovery above the cap must be rejected")
	}
}

func TestReliabilityLegacyBundleStillCompiles(t *testing.T) {
	if _, err := Compile(testBundle()); err != nil {
		t.Fatalf("legacy bundle without reliability fields must still compile: %v", err)
	}
}
