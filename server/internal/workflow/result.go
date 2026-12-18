package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

type Artifact struct {
	Kind              string `json:"kind"`
	Path              string `json:"path,omitempty"`
	URL               string `json:"url,omitempty"`
	SHA256            string `json:"sha256,omitempty"`
	PublicationSHA256 string `json:"publication_sha256,omitempty"`
	Repository        string `json:"repository,omitempty"`
	Commit            string `json:"commit,omitempty"`
	Revision          string `json:"revision,omitempty"`
	PublishedByAgent  bool   `json:"published_by_agent,omitempty"`
}

// NotificationQuestion is a decision item the user must answer at a human gate.
type NotificationQuestion struct {
	ID             string `json:"id"`
	Text           string `json:"text"`
	Impact         string `json:"impact"`
	Recommendation string `json:"recommendation"`
}

type NotificationQuestionSource struct {
	Title   string `json:"title"`
	Section string `json:"section"`
	URL     string `json:"url"`
}

type NotificationDocument struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Notification is optional structured material for a user-facing notification.
// When absent the engine keeps its legacy plain-text rendering and no field is
// required. Once present, fields are validated against the event type derived
// from the result plan, and missing required fields are reported together.
type Notification struct {
	Summary        string                      `json:"summary,omitempty"`
	Highlights     []string                    `json:"highlights,omitempty"`
	Next           string                      `json:"next,omitempty"`
	Questions      []NotificationQuestion      `json:"questions,omitempty"`
	QuestionSource *NotificationQuestionSource `json:"question_source,omitempty"`
	Actions        []string                    `json:"actions,omitempty"`
	Document       *NotificationDocument       `json:"document,omitempty"`
}

type Result struct {
	PublishedDocuments []NotificationDocument `json:"-"` // Derived from completed action receipts for delivery.
	NotificationImages []NotificationImage    `json:"notification_images,omitempty"`
	Notification       *Notification          `json:"notification,omitempty"`
	Document           *NotificationDocument  `json:"document,omitempty"`
	Handoff            json.RawMessage        `json:"handoff,omitempty"`
	Options            *Options               `json:"options,omitempty"`
	Outcome            Outcome                `json:"outcome"`
	Summary            string                 `json:"summary"`
	Artifacts          []Artifact             `json:"artifacts,omitempty"`
}

type ResultPlan struct {
	Status  string
	Version string
	Next    string
}

// StageInput is a compact handoff index; document bodies stay in repositories.
type StageInput struct {
	Handoff         json.RawMessage `json:"handoff,omitempty"`
	Authoritative   bool            `json:"authoritative"`
	StageKey        string          `json:"stage_key"`
	Status          string          `json:"status"`
	Version         string          `json:"version"`
	SourceCommentID string          `json:"source_comment_id,omitempty"`
	Summary         string          `json:"summary"`
	Artifacts       []Artifact      `json:"artifacts,omitempty"`
}

// PlanResult validates claims, not the truth of professional judgments.
// Required local evidence must additionally be verified by the action executor.
// EnsureApprovalNotification fills the decision fields an approval gate needs
// when the agent submitted work with a completion-shaped notification. The
// agent's summary, highlights and documents are kept; only the missing prompt
// for the human decision is synthesized. Business results are never rewritten.
func EnsureApprovalNotification(result *Result, event string) {
	if event != NoticeApprovalNeeded || result == nil {
		return
	}
	if result.Notification == nil {
		result.Notification = &Notification{}
	}
	n := result.Notification
	if len(n.Actions) == 0 {
		n.Actions = []string{"请确认本阶段成果是否符合预期：同意请回复确认，需要修改请直接说明要调整的内容。"}
	}
	if strings.TrimSpace(n.Next) == "" {
		n.Next = "确认后进入下一阶段"
	}
	// Questions stay visible even without a separate source: the issue comment
	// that carries this notification is itself the traceable decision thread.
}

// MissingStageNotificationFields enforces stage-specific notification content
// that the generic field validator cannot know about.
func MissingStageNotificationFields(stageKey string, result Result) []string {
	var problems []string
	n := result.Notification
	if n != nil && stageKey != "intake" {
		text := n.Summary + "\n" + strings.Join(n.Highlights, "\n") + "\n" + strings.Join(n.Actions, "\n") + "\n" + n.Next
		for _, q := range n.Questions {
			text += "\n" + q.Text + "\n" + q.Impact + "\n" + q.Recommendation
		}
		if deliveryBranchReference.MatchString(text) {
			problems = append(problems, "notification must not contain a delivery branch name outside the intake handoff")
		}
	}
	if stageKey != "test_case_design" {
		return problems
	}
	count := 0
	for _, artifact := range result.Artifacts {
		if artifact.Kind == "test_cases" {
			count++
		}
	}
	if count > 1 {
		problems = append(problems, "test_case_design must submit one canonical test_cases artifact")
	}
	if result.Outcome != Completed || n == nil {
		return problems
	}
	joined := strings.Join(n.Highlights, "\n")
	for _, category := range []string{"黑盒", "白盒", "回归"} {
		if !strings.Contains(joined, category) {
			problems = append(problems, "notification.highlights must report "+category+" case coverage and count")
		}
	}
	return problems
}

func PlanResult(stage Stage, options Options, result Result) (ResultPlan, error) {
	return PlanResultForStage("", stage, options, result)
}

// PlanResultForStage keeps the stage key available for stage-specific
// notification validation while existing callers can use the plain wrapper.
func PlanResultForStage(stageKey string, stage Stage, options Options, result Result) (ResultPlan, error) {
	if err := ValidateNotificationImages(result.NotificationImages); err != nil {
		return ResultPlan{}, err
	}
	if len(result.Handoff) > 64*1024 || (len(result.Handoff) > 0 && (!json.Valid(result.Handoff) || result.Handoff[0] != '{')) {
		return ResultPlan{}, errors.New("handoff must be a JSON object under 64 KiB")
	}
	if err := options.Validate(); err != nil {
		return ResultPlan{}, err
	}
	if !slices.Contains(outcomes, result.Outcome) || strings.TrimSpace(result.Summary) == "" || len(result.Summary) > 16000 || strings.ContainsRune(result.Summary, '\x00') {
		return ResultPlan{}, errors.New("a valid outcome and a non-empty summary (up to 16000 bytes) are required")
	}
	if len(result.Artifacts) > 128 {
		return ResultPlan{}, errors.New("too many artifacts")
	}
	present := map[string]bool{}
	for _, artifact := range result.Artifacts {
		if !identifier.MatchString(artifact.Kind) {
			return ResultPlan{}, errors.New("invalid artifact kind")
		}
		if artifact.Path != "" && !SafePath(artifact.Path) {
			return ResultPlan{}, errors.New("artifact path must be relative to its repository")
		}
		if artifact.URL != "" {
			u, err := url.Parse(artifact.URL)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
				return ResultPlan{}, errors.New("artifact URL must be an HTTP(S) link without credentials")
			}
		}
		if artifact.Path == "" && artifact.URL == "" {
			return ResultPlan{}, errors.New("artifact must have a path or URL")
		}
		for _, hash := range []string{artifact.SHA256, artifact.PublicationSHA256} {
			if hash == "" {
				continue
			}
			digest, err := hex.DecodeString(hash)
			if err != nil || len(digest) != sha256.Size {
				return ResultPlan{}, errors.New("invalid artifact SHA-256")
			}
		}
		present[artifact.Kind] = true
	}
	if result.Outcome == Completed {
		for _, kind := range stage.RequiredArtifacts {
			if !present[kind] {
				return ResultPlan{}, fmt.Errorf("missing required artifact: %s", kind)
			}
		}
		for _, artifact := range result.Artifacts {
			if !slices.Contains(stage.PublishedArtifacts, artifact.Kind) {
				continue
			}
			if artifact.Path == "" {
				return ResultPlan{}, fmt.Errorf("published artifact %s needs its local source path", artifact.Kind)
			}
			if len(stage.Actions) == 0 && (artifact.URL == "" || artifact.SHA256 == "") {
				return ResultPlan{}, fmt.Errorf("published artifact %s has no verified source and publication receipt", artifact.Kind)
			}
		}
	}
	data, err := json.Marshal(result)
	if err != nil {
		return ResultPlan{}, err
	}
	sum := sha256.Sum256(data)
	plan := ResultPlan{Version: hex.EncodeToString(sum[:]), Status: string(result.Outcome)}
	switch result.Outcome {
	case Completed, Rework, NeedsReview:
		plan.Next, _ = stage.Next(result.Outcome, options)
		if plan.Next == "" {
			plan.Status = "blocked"
			break
		}
		if len(stage.Actions) > 0 && (result.Outcome == Completed || len(result.Artifacts) > 0) {
			plan.Status = "awaiting_actions"
		} else if stage.RequiresApproval(result.Outcome, options) {
			plan.Status = "awaiting_approval"
		} else {
			plan.Status = "ready"
		}
	case Incomplete:
		plan.Status = "blocked"
	}
	event := NotificationEventForResult(plan.Status, result.Notification)
	problems := MissingNotificationFields(result.Notification, event)
	problems = append(problems, MissingStageNotificationFields(stageKey, result)...)
	if result.Notification == nil && stage.Notify != nil && *stage.Notify && event != "" {
		problems = append(problems, "notification is required for stages with notify enabled; fill user-facing summary and next")
	}
	if len(problems) > 0 {
		// Return the plan with its Status so callers can tell a notification-only
		// failure from a business validation failure. Other callers check err first.
		return plan, fmt.Errorf("invalid notification fields: %s", strings.Join(problems, "; "))
	}
	return plan, nil
}
