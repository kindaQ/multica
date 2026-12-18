package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	wf "github.com/multica-ai/multica/server/internal/workflow"
)

func TestWorkflowActionRunsInActualDirectory(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js unavailable")
	}
	work, bundle := t.TempDir(), t.TempDir()
	script := `import { readFileSync } from 'node:fs';const input=JSON.parse(readFileSync(process.argv[3],'utf8'));if (process.cwd()!==input.work_dir) process.exit(1);console.log(JSON.stringify({status:'completed',summary:'checked',evidence:{cwd:process.cwd(),value:process.env.WORKFLOW_TEST_VALUE}}));`
	if err := os.MkdirAll(filepath.Join(bundle, "actions"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "actions", "check.mjs"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	plan := wf.ActionPlan{Release: wf.Release{Bundle: wf.Bundle{Files: map[string]string{"actions/check.mjs": script}}}}
	receipt := executeWorkflowAction(context.Background(), wf.ActionJob{Spec: wf.Action{Capability: "node", Script: "actions/check.mjs"}}, plan, work, bundle, map[string]string{"WORKFLOW_TEST_VALUE": "present"})
	if receipt.Status != "completed" || receipt.Summary != "checked" {
		t.Fatalf("%+v", receipt)
	}
}

func TestWorkflowLostReceiptResponseReplaysReceiptNotAction(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js unavailable")
	}
	work, root := t.TempDir(), t.TempDir()
	jobID := uuid.NewString()
	script := `import {appendFileSync} from 'node:fs';appendFileSync('executions','1');console.log(JSON.stringify({status:'completed',summary:'done'}));`
	bundle := wf.Bundle{YAML: `api_version: multica/v1
name: daemon-test
version: 1.0.0
entry: work
roles: [developer]
stages:
  work:
    title: Work
    role: developer
    skills: [skills/work/SKILL.md]
    transitions: [{outcome: completed, next: $done}]
    actions: [{name: verify, script: actions/verify.mjs, capability: node}]
`, Files: map[string]string{"skills/work/SKILL.md": "Work", "actions/verify.mjs": script}}
	release, err := wf.Compile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	claims, receipts := 0, 0
	status := "pending"
	loseResponse := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(wf.ActionPlan{StepID: uuid.NewString(), StageKey: "work", Release: release, Jobs: []wf.ActionJob{{ID: jobID, Status: status, Attempts: int32(claims), Spec: release.Definition.Stages["work"].Actions[0]}}})
			return
		}
		var body struct {
			Receipt *wf.ActionReceipt `json:"receipt"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.Receipt == nil {
			claims++
			status = "running"
		} else {
			receipts++
			status = "completed"
			if loseResponse {
				w.WriteHeader(503)
				return
			}
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	d := &Daemon{client: NewClient(srv.URL)}
	task := Task{ID: uuid.NewString()}
	firstCtx, cancelFirst := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelFirst()
	if err = d.runWorkflowActions(firstCtx, task, work, root, nil); err == nil {
		t.Fatal("expected lost acknowledgment")
	}
	mu.Lock()
	loseResponse = false
	status = "running"
	mu.Unlock()
	if err = d.runWorkflowActions(context.Background(), task, work, root, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(work, "executions"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "1" || claims != 1 || receipts < 2 {
		t.Fatalf("action repeated: executions=%s claims=%d receipts=%d", data, claims, receipts)
	}
}

func TestWorkflowExternalProcessFailureIsUnknown(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js unavailable")
	}
	work, bundle := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bundle, "fail.mjs"), []byte("process.exit(1)"), 0600); err != nil {
		t.Fatal(err)
	}
	plan := wf.ActionPlan{Release: wf.Release{Bundle: wf.Bundle{Files: map[string]string{"fail.mjs": "process.exit(1)"}}}}
	for _, external := range []bool{false, true} {
		r := executeWorkflowAction(context.Background(), wf.ActionJob{Spec: wf.Action{Capability: "node", Script: "fail.mjs", External: external}}, plan, work, bundle, nil)
		want := "failed"
		if external {
			want = "unknown"
		}
		if r.Status != want {
			t.Fatalf("external=%v receipt=%+v", external, r)
		}
	}
}

func TestWorkflowMissingCapabilityDoesNotPretendSuccess(t *testing.T) {
	r := executeWorkflowAction(context.Background(), wf.ActionJob{Spec: wf.Action{Capability: "unsupported"}}, wf.ActionPlan{}, t.TempDir(), t.TempDir(), nil)
	if r.Status != "missing_capability" {
		t.Fatalf("%+v", r)
	}
}

func TestWorkflowExplicitResumeKeepsUnknownReceiptButRunsNewGeneration(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js unavailable")
	}
	work, root, jobID := t.TempDir(), t.TempDir(), uuid.NewString()
	script := `import {appendFileSync} from 'node:fs';appendFileSync('executions','1');console.log(JSON.stringify({status:'completed',summary:'reconciled retry'}));`
	release, err := wf.Compile(wf.Bundle{YAML: `api_version: multica/v1
name: resume-test
version: 1.0.0
entry: work
roles: [developer]
stages:
  work:
    title: Work
    role: developer
    skills: [skills/work/SKILL.md]
    transitions: [{outcome: completed, next: $done}]
    actions: [{name: publish, script: actions/publish.mjs, capability: node, external: true}]
`, Files: map[string]string{"skills/work/SKILL.md": "Work", "actions/publish.mjs": script}})
	if err != nil {
		t.Fatal(err)
	}
	receiptDir := filepath.Join(root, "workflow-receipts")
	if err := os.MkdirAll(receiptDir, 0700); err != nil {
		t.Fatal(err)
	}
	oldReceipt := []byte(`{"status":"unknown","summary":"lost remote response"}`)
	if err := os.WriteFile(filepath.Join(receiptDir, jobID+".json"), oldReceipt, 0600); err != nil {
		t.Fatal(err)
	}
	claims, receipts := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(wf.ActionPlan{StepID: uuid.NewString(), StageKey: "work", Release: release, Jobs: []wf.ActionJob{{ID: jobID, Status: "pending", ResumeGeneration: 1, Spec: release.Definition.Stages["work"].Actions[0]}}})
			return
		}
		var body struct {
			Receipt *wf.ActionReceipt `json:"receipt"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.Receipt == nil {
			claims++
		} else {
			receipts++
			if body.Receipt.Status != "completed" {
				t.Errorf("old unknown receipt replayed: %+v", body.Receipt)
			}
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	d := &Daemon{client: NewClient(srv.URL)}
	task := Task{ID: uuid.NewString()}
	for range 2 {
		if err := d.runWorkflowActions(context.Background(), task, work, root, nil); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(work, "executions"))
	if err != nil || string(data) != "1" || claims != 1 || receipts != 2 {
		t.Fatalf("new generation repeated or never ran: data=%s claims=%d receipts=%d err=%v", data, claims, receipts, err)
	}
	saved, err := os.ReadFile(filepath.Join(receiptDir, jobID+".json"))
	if err != nil || string(saved) != string(oldReceipt) {
		t.Fatal("original uncertain receipt was destroyed", err)
	}
}
