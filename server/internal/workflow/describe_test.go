package workflow

import (
	"strings"
	"testing"
)

func TestDescribeUsesExecutableDefinition(t *testing.T) {
	bundle := testBundle()
	bundle.YAML = strings.ReplaceAll(bundle.YAML, "next: develop", "next: workflow_done")
	bundle.YAML = strings.ReplaceAll(bundle.YAML, "  develop:", "  workflow_done:")
	release, err := Compile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	first := Describe(release)
	for range 10 {
		if Describe(release) != first {
			t.Fatal("documentation is not deterministic")
		}
	}
	for _, part := range []string{"# delivery@1.0.0", "stage_workflow_done[", "workflow_done([交付完成])", "completion_target=requirement", "人工确认的结果"} {
		if !strings.Contains(first, part) {
			t.Errorf("missing %q", part)
		}
	}
}
