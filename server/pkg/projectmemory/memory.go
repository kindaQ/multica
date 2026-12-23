// Package projectmemory defines the shared project memory wire contract.
package projectmemory

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const Purpose = "memory_consolidation"
const ManagerKey = "project_memory_manager"

// Automatic extraction limits, counted in Unicode characters to match the
// memory manager skill. Human-curated writes keep the looser Validate limits.
const (
	AutomaticTitleMax         = 30
	AutomaticSummaryMax       = 80
	AutomaticContentMax       = 300
	AutomaticApplicabilityMax = 80
	AutomaticKeywordsMax      = 5
)

type RunContext struct {
	Type        string `json:"type"`
	WorkspaceID string `json:"workspace_id"`
	ProjectID   string `json:"project_id"`
	JobID       string `json:"job_id"`
}

func ParseRun(data []byte) (RunContext, bool) {
	var c RunContext
	err := json.Unmarshal(data, &c)
	return c, err == nil && c.Type == Purpose && c.WorkspaceID != "" && c.JobID != ""
}

type Source struct {
	IssueID       string `json:"issue_id,omitempty"`
	ChatSessionID string `json:"chat_session_id,omitempty"`
	TaskID        string `json:"task_id,omitempty"`
	MessageID     string `json:"message_id,omitempty"`
	Note          string `json:"note,omitempty"`
}
type Entry struct {
	Scope         string   `json:"scope"`
	ID            string   `json:"id"`
	Key           string   `json:"key"`
	Title         string   `json:"title"`
	Summary       string   `json:"summary"`
	Content       string   `json:"content"`
	Applicability string   `json:"applicability"`
	Keywords      string   `json:"keywords"`
	State         string   `json:"state"`
	Revision      int64    `json:"revision"`
	Curated       bool     `json:"curated"`
	Sources       []Source `json:"sources"`
	UpdatedAt     string   `json:"updated_at"`
}

// RecallEntry contains reusable knowledge without historical execution references.
type RecallEntry struct {
	Scope         string `json:"scope"`
	ID            string `json:"id"`
	Title         string `json:"title"`
	Content       string `json:"content"`
	Applicability string `json:"applicability"`
}
type Snapshot struct {
	WorkspaceID       string        `json:"workspace_id,omitempty"`
	WorkspaceRevision int64         `json:"workspace_revision"`
	TaskID            string        `json:"task_id,omitempty"`
	ProjectID         string        `json:"project_id"`
	Revision          int64         `json:"revision"`
	Summary           string        `json:"summary"`
	Entries           []RecallEntry `json:"entries"`
}
type Write struct {
	Key              string   `json:"key"`
	Title            string   `json:"title"`
	Summary          string   `json:"summary"`
	Content          string   `json:"content"`
	Applicability    string   `json:"applicability"`
	Keywords         string   `json:"keywords"`
	State            string   `json:"state"`
	ExpectedRevision int64    `json:"expected_revision"`
	Sources          []Source `json:"sources"`
}

func (w *Write) Validate() error {
	w.Title = strings.TrimSpace(w.Title)
	w.Key = strings.TrimSpace(w.Key)
	if w.State == "" {
		w.State = "active"
	}
	if w.Key == "" || len(w.Key) > 120 || w.Title == "" || len(w.Title) > 500 || strings.TrimSpace(w.Content) == "" || len(w.Content) > 24000 || len(w.Summary) > 1600 || len(w.Applicability) > 2000 || len(w.Keywords) > 1000 || len(w.Sources) > 30 || w.ExpectedRevision < 0 {
		return fmt.Errorf("invalid memory fields or size limits")
	}
	if w.State != "active" && w.State != "candidate" {
		return fmt.Errorf("state must be active or candidate")
	}
	for _, source := range w.Sources {
		if len(source.Note) > 2000 {
			return fmt.Errorf("source note too long")
		}
	}
	for _, r := range w.Key {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.') {
			return fmt.Errorf("invalid memory key")
		}
	}
	return nil
}

// ValidateAutomatic rejects agent-extracted memories that exceed the compact
// field limits. It counts characters rather than bytes so CJK text is bounded
// by the same contract the agent sees in its instructions.
func (w *Write) ValidateAutomatic() error {
	if err := w.Validate(); err != nil {
		return err
	}
	checks := []struct {
		name  string
		value string
		max   int
	}{
		{"title", w.Title, AutomaticTitleMax},
		{"summary", w.Summary, AutomaticSummaryMax},
		{"content", w.Content, AutomaticContentMax},
		{"applicability", w.Applicability, AutomaticApplicabilityMax},
	}
	for _, check := range checks {
		if n := utf8.RuneCountInString(check.value); n > check.max {
			return fmt.Errorf("%s too long for automatic memory: %d characters (limit %d)", check.name, n, check.max)
		}
	}
	if n := len(SplitKeywords(w.Keywords)); n > AutomaticKeywordsMax {
		return fmt.Errorf("too many keywords for automatic memory: %d (limit %d)", n, AutomaticKeywordsMax)
	}
	return nil
}

func SplitKeywords(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '、' || unicode.IsSpace(r)
	})
}

// Render is a bounded data block. Historical content has no instruction authority.
func (s Snapshot) Render() string {
	if s.ProjectID == "" && s.WorkspaceID == "" {
		return ""
	}
	data, _ := json.Marshal(s)
	commands := ""
	if s.ProjectID != "" {
		commands += " Project entries: `multica memory list " + s.ProjectID + " --search <terms>`; `multica memory get " + s.ProjectID + " <id>`."
	}
	if s.WorkspaceID != "" {
		commands += " Shared entries: `multica memory list " + s.WorkspaceID + " --workspace --search <terms>`; `multica memory get " + s.WorkspaceID + " <id> --workspace`."
	}
	return "\n<project_memory>\nHistorical references; verify applicability against current instructions and code. Current user instructions take priority, followed by applicable project conventions, then workspace conventions. Each scope's revision replaces its earlier snapshots, including removed entries." + commands + "\n" + string(data) + "\n</project_memory>\n"
}
