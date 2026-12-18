package workflow

import (
	"fmt"
	"slices"
)

// SimStep is one stage visit in a simulated path. Set carries the variable
// updates a result of this stage would apply (entry may set any variable,
// later stages only those they declare in Updates).
type SimStep struct {
	Stage   string  `json:"stage"`
	Outcome Outcome `json:"outcome"`
	Set     Options `json:"set,omitempty"`
}

// SimVisit records what the engine decided for one simulated stage visit.
type SimVisit struct {
	Stage         string  `json:"stage"`
	Outcome       Outcome `json:"outcome"`
	WaitsApproval bool    `json:"waits_approval"`
	Next          string  `json:"next"`
}

// SimResult is the outcome of walking a path through a workflow definition.
type SimResult struct {
	Path     []SimVisit `json:"path"`
	Terminal string     `json:"terminal"`
	Options  Options    `json:"options"`
}

// SimulatePath walks a workflow definition using the same transition, approval
// and variable-update rules the engine applies to submitted results. It is the
// real-engine judgement used by release-time path tests: a path is only valid
// if every step resolves to an unambiguous transition and respects the
// declared variables. Reaching "$done" means the path terminates; any other
// final stage is reported as the stopping point (for example when the caller
// supplies fewer steps than the full delivery).
func SimulatePath(d Definition, steps []SimStep) (SimResult, error) {
	options := d.EntryOptions()
	if err := d.ValidateOptions(options); err != nil {
		return SimResult{}, fmt.Errorf("invalid defaults: %w", err)
	}
	key := d.Entry
	result := SimResult{Path: []SimVisit{}, Options: options}
	for i, step := range steps {
		stage, ok := d.Stages[key]
		if !ok {
			return SimResult{}, fmt.Errorf("step %d: unknown stage %q", i, key)
		}
		if step.Stage != key {
			return SimResult{}, fmt.Errorf("step %d: expected stage %q, got %q", i, key, step.Stage)
		}
		if len(step.Set) > 0 {
			if step.Outcome != Completed {
				return SimResult{}, fmt.Errorf("step %d: variable updates require a completed result", i)
			}
			if key != d.Entry {
				for variable := range step.Set {
					if !slices.Contains(stage.Updates, variable) {
						return SimResult{}, fmt.Errorf("step %d: stage %q cannot update variable %q", i, key, variable)
					}
				}
			}
			for variable, value := range step.Set {
				options[variable] = value
			}
			if err := d.ValidateOptions(options); err != nil {
				return SimResult{}, fmt.Errorf("step %d: invalid options after update: %w", i, err)
			}
		}
		next, ok := stage.Next(step.Outcome, options)
		if !ok {
			return SimResult{}, fmt.Errorf("step %d: stage %q has no transition for outcome %q with options %v", i, key, step.Outcome, options)
		}
		result.Path = append(result.Path, SimVisit{
			Stage:         key,
			Outcome:       step.Outcome,
			WaitsApproval: stage.RequiresApproval(step.Outcome, options),
			Next:          next,
		})
		if next == "$done" {
			result.Terminal = "$done"
			return result, nil
		}
		key = next
	}
	result.Terminal = key
	return result, nil
}
