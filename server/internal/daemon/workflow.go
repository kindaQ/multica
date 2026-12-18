package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/multica-ai/multica/server/internal/daemon/processtree"
	wf "github.com/multica-ai/multica/server/internal/workflow"
)

func (d *Daemon) runWorkflowActions(ctx context.Context, task Task, workDir, envRoot string, extraEnv map[string]string) error {
	var plan wf.ActionPlan
	endpoint := "/api/daemon/tasks/" + task.ID + "/workflow/actions"
	if err := d.client.getJSON(ctx, endpoint, &plan); err != nil {
		return err
	}
	if len(plan.Jobs) == 0 {
		return nil
	}
	compiled, err := wf.Compile(plan.Release.Bundle)
	if err != nil || compiled.Hash != plan.Release.Hash {
		return errors.New("workflow bundle hash verification failed")
	}
	if !filepath.IsAbs(workDir) || !filepath.IsAbs(envRoot) {
		return errors.New("workflow execution requires absolute task directories")
	}
	if info, err := os.Stat(workDir); err != nil || !info.IsDir() {
		return errors.New("workflow task directory is unavailable")
	}
	bundleDir, err := os.MkdirTemp(envRoot, "workflow-actions-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(bundleDir)
	for file, content := range compiled.Bundle.Files {
		if !wf.SafePath(file) {
			return errors.New("unsafe bundle file")
		}
		full := filepath.Join(bundleDir, filepath.FromSlash(file))
		if err = os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			return err
		}
		if err = os.WriteFile(full, []byte(content), 0600); err != nil {
			return err
		}
	}
	receiptDir := filepath.Join(envRoot, "workflow-receipts")
	if err = os.MkdirAll(receiptDir, 0700); err != nil {
		return err
	}
	for _, job := range plan.Jobs {
		if _, err := uuid.Parse(job.ID); err != nil {
			return errors.New("invalid action identity")
		}
		if job.Status == "completed" {
			continue
		}
		receiptFile := filepath.Join(receiptDir, job.ID+".json")
		if job.ResumeGeneration > 0 {
			receiptFile = filepath.Join(receiptDir, fmt.Sprintf("%s.resume-%d.json", job.ID, job.ResumeGeneration))
		}
		for {
			var receipt wf.ActionReceipt
			if saved, err := os.ReadFile(receiptFile); err == nil {
				if err = json.Unmarshal(saved, &receipt); err != nil {
					return fmt.Errorf("invalid saved action receipt: %w", err)
				}
				// An explicit Server resume resets a retryable action to pending
				// with zero attempts. Do not replay the old missing-capability
				// failure forever; completed/unknown receipts remain immutable.
				if job.Status == "pending" && job.Attempts == 0 && (receipt.Status == "missing_capability" || (receipt.Status == "failed" && !job.Spec.External)) {
					if err := os.Rename(receiptFile, receiptFile+fmt.Sprintf(".before-resume-%d", time.Now().UnixNano())); err != nil {
						return err
					}
					continue
				}
			} else if !os.IsNotExist(err) {
				return err
			} else if job.Status == "running" {
				receipt = wf.ActionReceipt{Status: "unknown", Summary: "An earlier action claim has no durable local receipt; reconcile before retrying."}
			} else {
				if err := d.client.postJSON(ctx, endpoint+"/"+job.ID, map[string]any{}, nil); err != nil {
					return err
				}
				job.Attempts++
				receipt = executeWorkflowAction(ctx, job, plan, workDir, bundleDir, extraEnv)
			}
			data, err := json.Marshal(receipt)
			if err != nil {
				return err
			}
			if err = os.WriteFile(receiptFile, data, 0600); err != nil {
				return err
			}
			if err = d.client.postJSONWithRetry(ctx, endpoint+"/"+job.ID, map[string]any{"receipt": receipt}, nil, defaultTerminalRetrySchedule); err != nil {
				return err
			}
			if receipt.Status == "completed" {
				break
			}
			if receipt.Status != "failed" || job.Spec.External || job.Attempts >= 3 {
				return nil
			}
			// Only a definitely failed, non-external action is retryable.
			// Preserve the previous attempt before preparing the next receipt.
			if err = os.Rename(receiptFile, receiptFile+fmt.Sprintf(".attempt-%d", job.Attempts)); err != nil {
				return err
			}
			job.Status = "failed"
		}
	}
	return nil
}

func prepareWorkflowInputs(ctx context.Context, preparation *wf.Preparation, workDir, envRoot string, extraEnv map[string]string) error {
	if !wf.SafePath(preparation.Script) || preparation.Content == "" || len(preparation.Content) > 256*1024 || len(preparation.Handoff) > 64*1024 {
		return errors.New("invalid pinned preparation")
	}
	dir, err := os.MkdirTemp(envRoot, "workflow-prepare-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, filepath.FromSlash(preparation.Script))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(preparation.Content), 0600); err != nil {
		return err
	}
	job := wf.ActionJob{Spec: wf.Action{Script: preparation.Script, Capability: "node"}}
	plan := wf.ActionPlan{StepID: preparation.StepID, Result: wf.Result{Handoff: preparation.Handoff}, Release: wf.Release{Bundle: wf.Bundle{Files: map[string]string{preparation.Script: preparation.Content}}}}
	prepareEnv := make(map[string]string, len(extraEnv)+1)
	for key, value := range extraEnv {
		prepareEnv[key] = value
	}
	prepareEnv["MULTICA_WORKFLOW_PREPARATION_STATE"] = filepath.Join(envRoot, "workflow-preparation.json")
	receipt := executeWorkflowAction(ctx, job, plan, workDir, dir, prepareEnv)
	if receipt.Status != "completed" {
		return errors.New(receipt.Summary)
	}
	return nil
}

type workflowOutput struct{ bytes.Buffer }

func (b *workflowOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 256*1024 {
		return 0, errors.New("workflow action output exceeds 256 KiB")
	}
	return b.Buffer.Write(p)
}

func executeWorkflowAction(ctx context.Context, job wf.ActionJob, plan wf.ActionPlan, workDir, bundleDir string, extraEnv map[string]string) wf.ActionReceipt {
	missing := func(message string) wf.ActionReceipt {
		return wf.ActionReceipt{Status: "missing_capability", Summary: message}
	}
	realWorkDir, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		return missing("Cannot resolve the actual task directory.")
	}
	workDir = realWorkDir
	if job.Spec.Capability != "node" {
		return missing("Unsupported required action capability: " + job.Spec.Capability)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return missing("Node.js is required for this action on the current daemon.")
	}
	if !wf.SafePath(job.Spec.Script) || plan.Release.Bundle.Files[job.Spec.Script] == "" {
		return missing("Pinned action script is unavailable.")
	}
	input := map[string]any{"action_id": job.ID, "step_id": plan.StepID, "stage_key": plan.StageKey, "contract": plan.Release.Definition.Stages[plan.StageKey], "release_hash": plan.Release.Hash, "work_dir": workDir, "result": plan.Result, "inputs": plan.Inputs}
	data, err := json.Marshal(input)
	if err != nil {
		return missing("Cannot encode action input.")
	}
	inputFile := filepath.Join(bundleDir, "action-input.json")
	if err = os.WriteFile(inputFile, data, 0600); err != nil {
		return missing("Cannot prepare action input.")
	}
	actionCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	cmd := exec.Command(node, filepath.Join(bundleDir, filepath.FromSlash(job.Spec.Script)), "--input", inputFile)
	cmd.Dir = workDir
	values := map[string]string{}
	for _, entry := range os.Environ() {
		if key, value, ok := strings.Cut(entry, "="); ok {
			values[key] = value
		}
	}
	for key, value := range extraEnv {
		values[key] = value
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		cmd.Env = append(cmd.Env, key+"="+values[key])
	}
	var output workflowOutput
	cmd.Stdout = &output
	// Raw stderr may contain repository credentials; scripts return a concise
	// structured receipt instead of exporting an arbitrary shell log.
	cmd.Stderr = nil
	err = processtree.Run(actionCtx, cmd, 5*time.Second)
	if err != nil {
		status := "failed"
		if job.Spec.External {
			status = "unknown"
		}
		return wf.ActionReceipt{Status: status, Summary: "Action process did not finish successfully; no success evidence was accepted."}
	}
	var receipt wf.ActionReceipt
	decoder := json.NewDecoder(bytes.NewReader(output.Bytes()))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&receipt); err != nil || !json.Valid(output.Bytes()) || receipt.Summary == "" || len(receipt.Summary) > 4000 {
		// Keep a bounded, escaped view of the raw stdout: a script whose stdout
		// is not a single JSON receipt otherwise leaves no trace of why it was
		// rejected, and the same failure can recur across agent runtimes because
		// actions run in the daemon, not in the agent process.
		raw := output.Bytes()
		if len(raw) > 2048 {
			raw = raw[:2048]
		}
		fmt.Fprintf(os.Stderr, "workflow action receipt rejected: action=%s script=%s decode_err=%v json_valid=%v summary=%q stdout=%q\n",
			job.ID, job.Spec.Script, err, json.Valid(output.Bytes()), receipt.Summary, string(raw))
		status := "failed"
		if job.Spec.External {
			status = "unknown"
		}
		return wf.ActionReceipt{Status: status, Summary: "Action returned no valid structured receipt."}
	}
	if receipt.Status != "completed" && receipt.Status != "failed" && receipt.Status != "unknown" && receipt.Status != "missing_capability" {
		return wf.ActionReceipt{Status: "unknown", Summary: "Action returned an unsupported outcome."}
	}
	return receipt
}

// submitWorkflowOutput transports a declared business result, never inferring
// success from the process exit status or ordinary prose.
func (d *Daemon) submitWorkflowOutput(ctx context.Context, task Task, resultFile, output string) error {
	data, err := os.ReadFile(resultFile)
	if os.IsNotExist(err) {
		text := strings.TrimSpace(output)
		if strings.HasPrefix(text, "```json\n") && strings.HasSuffix(text, "\n```") {
			text = strings.TrimSuffix(strings.TrimPrefix(text, "```json\n"), "\n```")
		}
		data = []byte(text)
	} else if err != nil {
		return err
	}
	if task.WorkflowReplyOnly {
		var envelope struct {
			HumanResponse json.RawMessage `json:"human_response"`
		}
		if err := json.Unmarshal(data, &envelope); err != nil || len(envelope.HumanResponse) == 0 {
			return errors.New("human reply needs a structured human_response")
		}
		return d.client.postJSONWithRetry(ctx, "/api/daemon/tasks/"+task.ID+"/workflow/human-responses", json.RawMessage(envelope.HumanResponse), nil, defaultTerminalRetrySchedule)
	}
	result, err := decodeWorkflowOutput(data)
	if err != nil {
		return err
	}
	return d.client.postJSONWithRetry(ctx, "/api/daemon/tasks/"+task.ID+"/workflow/results", map[string]any{"step_id": task.WorkflowStepID, "result": result}, nil, defaultTerminalRetrySchedule)
}

// jsonFencedBlock extracts the body of the first ```json ... ``` fenced block
// in text. Agents sometimes wrap the stage result in a short explanation plus
// a fenced JSON block even when asked for bare JSON; the transport tolerates
// that wrapper but still validates the enclosed JSON strictly. It returns nil
// when no such fence is present, so ordinary prose and trailing-content cases
// keep their existing rejection behaviour.
func jsonFencedBlock(text string) []byte {
	const opener = "```json"
	start := strings.Index(text, opener)
	if start < 0 {
		return nil
	}
	rest := text[start+len(opener):]
	// Skip optional language annotation on the same line and the newline.
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[nl+1:]
	} else {
		return nil
	}
	end := strings.Index(rest, "```")
	if end < 0 {
		return nil
	}
	body := strings.TrimSpace(rest[:end])
	if body == "" {
		return nil
	}
	return []byte(body)
}

// bareTrailingJSONObject finds a complete JSON object that closes a prose
// explanation with no trailing content. Agents sometimes emit a short
// explanation followed directly by a bare result object, with no ```json
// fence. The object must be the last non-whitespace content so that a result
// followed by more prose keeps its existing rejection: no JSON elsewhere in
// the explanation is mistaken for the stage result.
func bareTrailingJSONObject(text string) []byte {
	for i := 0; i < len(text); i++ {
		if text[i] != '{' {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(text[i:]))
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			continue
		}
		var extra any
		if dec.Decode(&extra) != io.EOF {
			continue
		}
		return raw
	}
	return nil
}

func decodeWorkflowOutput(data []byte) (wf.Result, error) {
	var result wf.Result
	if len(data) == 0 || len(data) > 1024*1024 {
		return result, errors.New("workflow result is missing or too large")
	}
	payload := bytes.TrimSpace(data)
	// Prefer the bare JSON object. If the whole output is not directly
	// decodable, accept a ```json fenced block or a bare object at the end of
	// a prose explanation, but never loosen the validation applied to the
	// enclosed JSON itself.
	if !json.Valid(payload) {
		if fenced := jsonFencedBlock(string(payload)); fenced != nil {
			payload = bytes.TrimSpace(fenced)
		} else if bare := bareTrailingJSONObject(string(payload)); bare != nil {
			payload = bytes.TrimSpace(bare)
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return result, errors.New("workflow result must be a structured JSON result")
	}
	if result.Document != nil {
		if result.Notification == nil {
			result.Notification = &wf.Notification{}
		}
		if result.Notification.Document == nil {
			result.Notification.Document = result.Document
		}
		result.Document = nil
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return result, errors.New("workflow result has trailing content")
	}
	if strings.TrimSpace(result.Summary) == "" || (result.Outcome != wf.Completed && result.Outcome != wf.Rework && result.Outcome != wf.Blocked && result.Outcome != wf.Incomplete && result.Outcome != wf.Failed) {
		return result, errors.New("workflow result needs an outcome and summary")
	}
	return result, nil
}
