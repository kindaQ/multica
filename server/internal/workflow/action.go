package workflow

import "encoding/json"

// Preparation restores portable inputs before the model sees its workdir.
// It is read-only with respect to remote repositories and uses native task lifetime.
type Preparation struct {
	StepID  string          `json:"step_id"`
	Script  string          `json:"script"`
	Content string          `json:"content"`
	Handoff json.RawMessage `json:"handoff"`
}

// ActionJob is a pinned operation, not a shell command supplied by an agent.
type ActionJob struct {
	ResumeGeneration int32  `json:"resume_generation"`
	ID               string `json:"id"`
	Status           string `json:"status"`
	Attempts         int32  `json:"attempts"`
	Spec             Action `json:"spec"`
}

type ActionPlan struct {
	StageKey string       `json:"stage_key"`
	StepID   string       `json:"step_id"`
	Release  Release      `json:"release"`
	Result   Result       `json:"result"`
	Inputs   []StageInput `json:"inputs,omitempty"`
	Jobs     []ActionJob  `json:"jobs"`
}

type ActionReceipt struct {
	Status   string          `json:"status"`
	Summary  string          `json:"summary"`
	Evidence json.RawMessage `json:"evidence,omitempty"`
}
