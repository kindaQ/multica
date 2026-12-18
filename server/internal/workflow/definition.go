// Package workflow implements declarative business stages, not runtime scheduling.
package workflow

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const APIVersion = "multica/v1"

type Outcome string

const (
	Completed   Outcome = "completed"
	NeedsReview Outcome = "needs_review"
	Incomplete  Outcome = "incomplete"
	Rework      Outcome = "rework"
	Blocked     Outcome = "blocked"
	Failed      Outcome = "failed"
)

var outcomes = []Outcome{Completed, Incomplete, Rework, Blocked, Failed, NeedsReview}
var identifier = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

// ReworkCycle groups the stages of one business rework loop (for example
// development -> review -> verification -> fix -> review). Once the loop has
// reworked Limit times the engine hands the decision to a human instead of
// cycling again. Tool-only retry outcomes (needs_review) never count.
type ReworkCycle struct {
	Stages []string `json:"stages" yaml:"stages"`
	Limit  int      `json:"limit" yaml:"limit"`
}

type Definition struct {
	ReworkCycles     map[string]ReworkCycle `json:"rework_cycles,omitempty" yaml:"rework_cycles,omitempty"`
	AuxiliaryRoles   map[string]string      `json:"auxiliary_roles,omitempty" yaml:"auxiliary_roles,omitempty"`
	IssueScope       string                 `json:"issue_scope,omitempty" yaml:"issue_scope,omitempty"`
	Variables        map[string][]string    `json:"variables,omitempty" yaml:"variables,omitempty"`
	Prepare          string                 `json:"prepare,omitempty" yaml:"prepare,omitempty"`
	APIVersion       string                 `json:"api_version" yaml:"api_version"`
	Name             string                 `json:"name" yaml:"name"`
	Version          string                 `json:"version" yaml:"version"`
	Entry            string                 `json:"entry" yaml:"entry"`
	Roles            []string               `json:"roles" yaml:"roles"`
	Stages           map[string]Stage       `json:"stages" yaml:"stages"`
	Defaults         *Options               `json:"defaults,omitempty" yaml:"defaults,omitempty"`
	RoleInstructions map[string]string      `json:"role_instructions,omitempty" yaml:"role_instructions,omitempty"`
	ContextFile      string                 `json:"context_file,omitempty" yaml:"context_file,omitempty"`
}

type Stage struct {
	Kind                string            `json:"kind,omitempty" yaml:"kind,omitempty"`
	Updates             []string          `json:"updates,omitempty" yaml:"updates,omitempty"`
	ApprovalWhen        map[string]string `json:"approval_when,omitempty" yaml:"approval_when,omitempty"`
	DeclineNext         string            `json:"decline_next,omitempty" yaml:"decline_next,omitempty"`
	Notify              *bool             `json:"notify,omitempty" yaml:"notify,omitempty"`
	NotifyStart         bool              `json:"notify_start,omitempty" yaml:"notify_start,omitempty"`
	Title               string            `json:"title" yaml:"title"`
	Role                string            `json:"role" yaml:"role"`
	IssueScope          string            `json:"issue_scope,omitempty" yaml:"issue_scope,omitempty"`
	Skills              []string          `json:"skills" yaml:"skills"`
	RequiredArtifacts   []string          `json:"required_artifacts,omitempty" yaml:"required_artifacts,omitempty"`
	PublishedArtifacts  []string          `json:"published_artifacts,omitempty" yaml:"published_artifacts,omitempty"`
	ApprovalOutcomes    []Outcome         `json:"approval_outcomes,omitempty" yaml:"approval_outcomes,omitempty"`
	Transitions         []Transition      `json:"transitions" yaml:"transitions"`
	Actions             []Action          `json:"actions,omitempty" yaml:"actions,omitempty"`
	MaxVisits           int               `json:"max_visits,omitempty" yaml:"max_visits,omitempty"`
	ReworkApprovalAfter int               `json:"rework_approval_after,omitempty" yaml:"rework_approval_after,omitempty"`

	// Reliability controls. Zero means "use the package default", so existing
	// bundles keep their current behaviour. Values are YAML durations (e.g. 30m).
	Timeout         string `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	LeaseDuration   string `json:"lease_duration,omitempty" yaml:"lease_duration,omitempty"`
	ApprovalTimeout string `json:"approval_timeout,omitempty" yaml:"approval_timeout,omitempty"`
	ActionTimeout   string `json:"action_timeout,omitempty" yaml:"action_timeout,omitempty"`
	MaxRecovery     int    `json:"max_recovery,omitempty" yaml:"max_recovery,omitempty"`
}

const (
	MaxTimeoutDuration  = 30 * 24 * time.Hour
	MaxRecoveryAttempts = 10
)

// Reliability resolves a stage's reliability controls. Zero durations mean
// "unset": they are validated at publish time and never activated by default,
// so bundles written before these controls existed keep their exact behaviour.
// Only an explicit YAML duration enables a watchdog for that dimension.
func (s Stage) Reliability() (timeout, lease, approval, action time.Duration, maxRecovery int) {
	timeout, _ = parseDuration(s.Timeout)
	lease, _ = parseDuration(s.LeaseDuration)
	approval, _ = parseDuration(s.ApprovalTimeout)
	action, _ = parseDuration(s.ActionTimeout)
	maxRecovery = 1
	if s.MaxRecovery > 0 {
		maxRecovery = s.MaxRecovery
	}
	return
}

func parseDuration(raw string) (time.Duration, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, false
	}
	return d, true
}

type Transition struct {
	Outcome Outcome           `json:"outcome" yaml:"outcome"`
	When    map[string]string `json:"when,omitempty" yaml:"when,omitempty"`
	Next    string            `json:"next" yaml:"next"`
}

// Actions reference release files. The server never interpolates shell commands.
type Action struct {
	Name       string `json:"name" yaml:"name"`
	Script     string `json:"script" yaml:"script"`
	Capability string `json:"capability" yaml:"capability"`
	External   bool   `json:"external,omitempty" yaml:"external,omitempty"`
}

type Bundle struct {
	YAML    string            `json:"yaml"`
	Files   map[string]string `json:"files"`
	Version string            `json:"version,omitempty"`
}

type Release struct {
	Definition Definition `json:"definition"`
	Bundle     Bundle     `json:"bundle"`
	Hash       string     `json:"hash"`
}

func SafePath(p string) bool {
	return p != "" && utf8.ValidString(p) && !strings.ContainsAny(p, "\\\x00\r\n") &&
		!path.IsAbs(p) && path.Clean(p) == p && p != "." && p != ".." && !strings.HasPrefix(p, "../") &&
		!strings.Contains(p, ":")
}

// Compile rejects ambiguous transitions at publish time for every supported option.
func Compile(bundle Bundle) (Release, error) {
	if len(bundle.YAML) == 0 || len(bundle.YAML) > 128*1024 || len(bundle.Files) > 256 {
		return Release{}, errors.New("workflow YAML or bundle exceeds limits")
	}
	decoder := yaml.NewDecoder(strings.NewReader(bundle.YAML))
	decoder.KnownFields(true)
	var def Definition
	if err := decoder.Decode(&def); err != nil {
		return Release{}, fmt.Errorf("workflow YAML: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return Release{}, errors.New("exactly one YAML document is required")
	}
	// Package metadata may advance without changing the YAML or unchanged files.
	if bundle.Version != "" {
		def.Version = bundle.Version
	}
	if err := def.Validate(); err != nil {
		return Release{}, err
	}
	size := len(bundle.YAML)
	for file, content := range bundle.Files {
		if !SafePath(file) || !utf8.ValidString(content) || strings.ContainsRune(content, '\x00') {
			return Release{}, fmt.Errorf("invalid UTF-8 bundle file: %q", file)
		}
		size += len(file) + len(content)
	}
	if size > 4*1024*1024 {
		return Release{}, errors.New("workflow release exceeds 4 MiB")
	}
	for name, stage := range def.Stages {
		for _, file := range stage.Skills {
			if !strings.HasSuffix(file, "/SKILL.md") || strings.TrimSpace(bundle.Files[file]) == "" {
				return Release{}, fmt.Errorf("stage %s: missing skill %q", name, file)
			}
		}
		for _, action := range stage.Actions {
			if !strings.HasSuffix(action.Script, ".mjs") || bundle.Files[action.Script] == "" {
				return Release{}, fmt.Errorf("stage %s: missing action script %q", name, action.Script)
			}
		}
	}
	for role, file := range def.AuxiliaryRoles {
		if !identifier.MatchString(role) || slices.Contains(def.Roles, role) || !SafePath(file) || strings.TrimSpace(bundle.Files[file]) == "" {
			return Release{}, fmt.Errorf("invalid auxiliary role %s", role)
		}
	}
	for role, file := range def.RoleInstructions {
		if !slices.Contains(def.Roles, role) || !SafePath(file) || strings.TrimSpace(bundle.Files[file]) == "" {
			return Release{}, fmt.Errorf("missing instructions for role %s", role)
		}
	}
	if def.ContextFile != "" && (!SafePath(def.ContextFile) || strings.TrimSpace(bundle.Files[def.ContextFile]) == "") {
		return Release{}, errors.New("missing workflow context file")
	}
	if def.Prepare != "" && (!SafePath(def.Prepare) || !strings.HasSuffix(def.Prepare, ".mjs") || bundle.Files[def.Prepare] == "") {
		return Release{}, errors.New("missing pinned preparation script")
	}
	canonical, err := json.Marshal(bundle)
	if err != nil {
		return Release{}, err
	}
	hash := sha256.Sum256(canonical)
	// Detach maps from the publisher's mutable request.
	var snapshot Bundle
	if err := json.Unmarshal(canonical, &snapshot); err != nil {
		return Release{}, err
	}
	return Release{Definition: def, Bundle: snapshot, Hash: hex.EncodeToString(hash[:])}, nil
}

func (d Definition) Validate() error {
	if d.IssueScope != "" && d.IssueScope != "root" && d.IssueScope != "delivery" {
		return errors.New("invalid workflow issue scope")
	}
	for key, values := range d.Variables {
		seen := map[string]bool{}
		for _, value := range values {
			if err := (Options{key: value}).Validate(); err != nil || seen[value] {
				return errors.New("invalid or duplicate variable value")
			}
			seen[value] = true
		}
	}
	if err := d.ValidateOptions(d.EntryOptions()); err != nil {
		return err
	}
	if d.APIVersion != APIVersion || !identifier.MatchString(d.Name) || strings.TrimSpace(d.Version) == "" || len(d.Version) > 80 || strings.ContainsAny(d.Version, "\x00\r\n") {
		return errors.New("invalid workflow api_version, name or version")
	}
	if len(d.Stages) == 0 || len(d.Stages) > 64 || len(d.Roles) == 0 || len(d.Roles) > 32 {
		return errors.New("workflow must contain 1–64 stages and 1–32 roles")
	}
	if _, ok := d.Stages[d.Entry]; !ok {
		return errors.New("entry stage does not exist")
	}
	roles := map[string]bool{}
	for _, role := range d.Roles {
		if !identifier.MatchString(role) || roles[role] {
			return fmt.Errorf("invalid or duplicate role %q", role)
		}
		roles[role] = true
	}
	for name, stage := range d.Stages {
		if stage.Kind == "action" && len(stage.Actions) == 0 {
			return errors.New("action stage needs actions")
		}
		if stage.Kind != "" && stage.Kind != "agent" && stage.Kind != "action" {
			return errors.New("invalid stage kind")
		}
		if !identifier.MatchString(name) || !roles[stage.Role] || strings.TrimSpace(stage.Title) == "" || len(stage.Title) > 500 || strings.ContainsAny(stage.Title, "\x00\r\n") || stage.MaxVisits < 0 || stage.MaxVisits > 100 || stage.ReworkApprovalAfter < 0 || stage.ReworkApprovalAfter > 100 {
			return fmt.Errorf("invalid stage %q", name)
		}
		if stage.IssueScope != "" && stage.IssueScope != "delivery" && stage.IssueScope != "root" {
			return fmt.Errorf("stage %s: invalid issue_scope", name)
		}
		for label, raw := range map[string]string{
			"timeout": stage.Timeout, "lease_duration": stage.LeaseDuration,
			"approval_timeout": stage.ApprovalTimeout, "action_timeout": stage.ActionTimeout,
		} {
			if raw == "" {
				continue
			}
			d, ok := parseDuration(raw)
			if !ok || d <= 0 || d > MaxTimeoutDuration {
				return fmt.Errorf("stage %s: invalid %s", name, label)
			}
		}
		if stage.MaxRecovery < 0 || stage.MaxRecovery > MaxRecoveryAttempts {
			return fmt.Errorf("stage %s: max_recovery must be 0–%d", name, MaxRecoveryAttempts)
		}
		if (len(stage.Skills) == 0 && stage.Kind != "action") || len(stage.Skills) > 16 {
			return fmt.Errorf("stage %s: 1–16 skills required", name)
		}
		if len(stage.Transitions) > 32 {
			return fmt.Errorf("stage %s: too many transitions", name)
		}
		for _, o := range stage.ApprovalOutcomes {
			if o != Completed && o != Rework {
				return fmt.Errorf("stage %s: only completed or rework results can require approval", name)
			}
		}
		seen := map[string]bool{}
		for _, key := range stage.RequiredArtifacts {
			if !identifier.MatchString(key) || seen[key] {
				return fmt.Errorf("stage %s: invalid or duplicate artifact %q", name, key)
			}
			seen[key] = true
		}
		seen = map[string]bool{}
		for _, key := range stage.PublishedArtifacts {
			if !slices.Contains(stage.RequiredArtifacts, key) || seen[key] {
				return fmt.Errorf("stage %s: published artifact must be a unique required artifact", name)
			}
			seen[key] = true
		}
		seen = map[string]bool{}
		for _, a := range stage.Actions {
			if !identifier.MatchString(a.Name) || !SafePath(a.Script) || a.Capability == "" || seen[a.Name] {
				return fmt.Errorf("stage %s: invalid or duplicate action", name)
			}
			seen[a.Name] = true
		}
		for _, tr := range stage.Transitions {
			if tr.Outcome != Completed && tr.Outcome != Rework && tr.Outcome != NeedsReview {
				return fmt.Errorf("stage %s: incomplete, blocked and failed results cannot auto-advance", name)
			}
			if tr.Next != "$done" {
				if _, ok := d.Stages[tr.Next]; !ok {
					return fmt.Errorf("stage %s: unknown next stage %q", name, tr.Next)
				}
			}
			for key, value := range tr.When {
				if !slices.Contains(d.Variables[key], value) {
					return fmt.Errorf("stage %s: unsupported condition %s=%s", name, key, value)
				}
			}
		}
		for _, key := range stage.Updates {
			if _, ok := d.Variables[key]; !ok {
				return fmt.Errorf("stage %s: undeclared update %s", name, key)
			}
		}
		for key, value := range stage.ApprovalWhen {
			if !slices.Contains(d.Variables[key], value) {
				return fmt.Errorf("stage %s: invalid approval condition", name)
			}
		}
		if stage.DeclineNext != "" && stage.DeclineNext != "$done" {
			if _, ok := d.Stages[stage.DeclineNext]; !ok {
				return fmt.Errorf("stage %s: unknown decline target", name)
			}
		}
		// Check transition coverage against the finite, declared option domain.
		combinations := []Options{{}}
		keys := make([]string, 0, len(d.Variables))
		for key := range d.Variables {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			values := d.Variables[key]
			if !identifier.MatchString(key) || len(values) == 0 || len(values) > 32 {
				return errors.New("invalid variable domain")
			}
			var next []Options
			for _, opt := range combinations {
				for _, value := range values {
					clone := Options{}
					for k, v := range opt {
						clone[k] = v
					}
					clone[key] = value
					next = append(next, clone)
				}
			}
			if len(next) > 4096 {
				return errors.New("workflow variable domain exceeds 4096 combinations")
			}
			combinations = next
		}
		for _, opt := range combinations {
			for _, outcome := range []Outcome{Completed, Rework, NeedsReview} {
				matches := 0
				for _, tr := range stage.Transitions {
					if tr.matches(outcome, opt) {
						matches++
					}
				}
				if matches > 1 || (outcome == Completed && matches == 0) {
					return fmt.Errorf("stage %s: ambiguous or missing transition", name)
				}
			}
		}

	}
	seen := map[string]bool{}
	var visit func(string)
	visit = func(name string) {
		if name == "$done" || seen[name] {
			return
		}
		seen[name] = true
		if decline := d.Stages[name].DeclineNext; decline != "" {
			visit(decline)
		}
		for _, tr := range d.Stages[name].Transitions {
			visit(tr.Next)
		}
	}
	visit(d.Entry)
	if len(seen) != len(d.Stages) {
		return errors.New("workflow contains unreachable stages")
	}
	cycleOf := map[string]string{}
	for name, cycle := range d.ReworkCycles {
		if !identifier.MatchString(name) || cycle.Limit < 1 || cycle.Limit > 100 || len(cycle.Stages) == 0 {
			return fmt.Errorf("invalid rework cycle %q", name)
		}
		for _, stageKey := range cycle.Stages {
			if _, ok := d.Stages[stageKey]; !ok {
				return fmt.Errorf("rework cycle %q references unknown stage %q", name, stageKey)
			}
			if prior, ok := cycleOf[stageKey]; ok {
				return fmt.Errorf("stage %q belongs to rework cycles %q and %q", stageKey, prior, name)
			}
			cycleOf[stageKey] = name
		}
	}
	return nil
}

// ReworkCycleFor returns the rework cycle a stage belongs to, if any.
func (d Definition) ReworkCycleFor(stageKey string) (string, ReworkCycle, bool) {
	for name, cycle := range d.ReworkCycles {
		for _, key := range cycle.Stages {
			if key == stageKey {
				return name, cycle, true
			}
		}
	}
	return "", ReworkCycle{}, false
}

// ReworkEscalation decides whether a submitted rework should be escalated to a
// human decision. priorReworks counts earlier rework outcomes inside the loop
// (needs_review tool retries are excluded by the caller); the current rework
// counts as one. Zero limit means no loop guard.
func ReworkEscalation(limit int, priorReworks int) bool {
	return limit > 0 && priorReworks+1 >= limit
}

// EntryOptions supplies deterministic choices for normal issue assignment.
func (d Definition) EntryOptions() Options {
	out := Options{}
	if d.Defaults != nil {
		for key, value := range *d.Defaults {
			out[key] = value
		}
	}
	return out
}

type Options map[string]string

func (o Options) Validate() error {
	if len(o) > 16 {
		return errors.New("too many workflow variables")
	}
	for key, value := range o {
		if !identifier.MatchString(key) || value == "" || len(value) > 128 || strings.ContainsAny(value, "\x00\r\n") {
			return errors.New("invalid workflow variable")
		}
	}
	return nil
}

func (d Definition) ValidateOptions(options Options) error {
	if err := options.Validate(); err != nil {
		return err
	}
	for key, value := range options {
		if !slices.Contains(d.Variables[key], value) {
			return fmt.Errorf("unsupported variable %s=%s", key, value)
		}
	}
	for key := range d.Variables {
		if options[key] == "" {
			return fmt.Errorf("missing variable %s", key)
		}
	}
	return nil
}

func (tr Transition) matches(outcome Outcome, options Options) bool {
	if tr.Outcome != outcome {
		return false
	}
	for key, value := range tr.When {
		if options[key] != value {
			return false
		}
	}
	return true
}

func (s Stage) RequiresApproval(outcome Outcome, options Options) bool {
	if !slices.Contains(s.ApprovalOutcomes, outcome) {
		return false
	}
	for key, value := range s.ApprovalWhen {
		if options[key] != value {
			return false
		}
	}
	return true
}

func (s Stage) Next(outcome Outcome, options Options) (string, bool) {
	for _, tr := range s.Transitions {
		if tr.matches(outcome, options) {
			return tr.Next, true
		}
	}
	return "", false
}

// EqualJSON compares persisted idempotency payloads without depending on JSON whitespace.
func EqualJSON(a, b []byte) bool {
	var left, right any
	da, db := json.NewDecoder(bytes.NewReader(a)), json.NewDecoder(bytes.NewReader(b))
	da.UseNumber()
	db.UseNumber()
	if da.Decode(&left) != nil || db.Decode(&right) != nil {
		return false
	}
	la, _ := json.Marshal(left)
	rb, _ := json.Marshal(right)
	return bytes.Equal(la, rb)
}
