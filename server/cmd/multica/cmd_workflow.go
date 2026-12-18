package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/google/uuid"
	wf "github.com/multica-ai/multica/server/internal/workflow"
	"github.com/spf13/cobra"
)

var workflowCmd = newWorkflowCommand()

func newWorkflowCommand() *cobra.Command {
	root := &cobra.Command{Use: "workflow", Short: "Publish and run workspace-scoped declarative workflows"}
	for _, name := range []string{"validate", "describe", "publish"} {
		cmd := &cobra.Command{Use: name + " <bundle-directory>", Short: name + " workflow.yaml, skills/ and actions/ as one immutable release", Args: cobra.ExactArgs(1), RunE: runWorkflowBundle}
		cmd.Flags().String("release-version", "", "Package version override; unchanged YAML and skills need no edits")
		if name == "publish" {
			cmd.Flags().Bool("enable", false, "Enable release and sync Agent/Skill configuration; existing deliveries stay pinned")
		}
		root.AddCommand(cmd)
	}
	{
		cmd := &cobra.Command{Use: "paths <bundle-directory>", Short: "Simulate business paths through a bundle using the real engine rules", Args: cobra.ExactArgs(1), RunE: runWorkflowPaths}
		cmd.Flags().String("input", "", "JSON file: {paths:[{name,steps:[{stage,outcome,set?}]}]}")
		_ = cmd.MarkFlagRequired("input")
		root.AddCommand(cmd)
	}
	root.AddCommand(&cobra.Command{Use: "stages <bundle-directory>", Short: "Print compiled stage contracts as JSON", Args: cobra.ExactArgs(1), RunE: runWorkflowStages})

	for _, spec := range []struct {
		name, help, path string
		args             bool
	}{
		{"list", "List workflow deliveries", "/instances", false},
		{"releases", "List published releases", "/releases", false},
		{"get", "Read a delivery, its stages and events", "/instances/", true},
		{"context", "Read this task's pinned stage contract", "/context", false},
	} {
		spec := spec
		use := spec.name
		if spec.args {
			use += " <instance-id>"
		}
		cmd := &cobra.Command{Use: use, Short: spec.help, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
			path := spec.path
			if spec.args {
				if _, err := uuid.Parse(args[0]); err != nil {
					return errors.New("instance ID must be a UUID")
				}
				path += args[0]
			}
			return workflowAPI(cmd, "GET", path, nil)
		}}
		if spec.args {
			cmd.Args = cobra.ExactArgs(1)
		}
		root.AddCommand(cmd)
	}
	for _, spec := range []struct{ name, help string }{
		{"start", "Create a new delivery child; input: root_issue_id, squad_id, title, request_key, options"},
		{"submit", "Submit this task's result; input: outcome, summary, artifacts (optional)"},
		{"human-response", "Apply a real human reply; input: step_id, source_comment_id OR source_chat_message_id, expected_version, intent, target_stage (optional)"},
		{"reconcile-action", "Record operator verification of an unknown action; input: step_id, action_id, expected_version, decision (completed/not_performed), evidence, recovered receipt for completed; human credential required"},
	} {
		cmd := &cobra.Command{Use: spec.name, Short: spec.help, Args: cobra.NoArgs, RunE: runWorkflowInput}
		cmd.Flags().String("input", "", "JSON input file (required)")
		if spec.name == "human-response" || spec.name == "reconcile-action" {
			cmd.Use += " <instance-id>"
			cmd.Args = cobra.ExactArgs(1)
		}
		root.AddCommand(cmd)
	}
	for _, name := range []string{"enable", "cancel"} {
		name := name
		cmd := &cobra.Command{Use: name + " <id>", Short: name + " a release or delivery (human credential required)", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := uuid.Parse(args[0]); err != nil {
				return errors.New("ID must be a UUID")
			}
			path := "/instances/" + args[0] + "/cancel"
			if name == "enable" {
				path = "/releases/" + args[0] + "/enable"
			}
			return workflowAPI(cmd, "POST", path, map[string]any{})
		}}
		root.AddCommand(cmd)
	}
	return root
}

func runWorkflowBundle(cmd *cobra.Command, args []string) error {
	bundle, err := wf.ReadBundle(args[0])
	if err != nil {
		return err
	}
	bundle.Version, _ = cmd.Flags().GetString("release-version")
	if cmd.Name() == "validate" {
		release, err := wf.Compile(bundle)
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"ok": true, "name": release.Definition.Name, "version": release.Definition.Version, "hash": release.Hash, "stages": len(release.Definition.Stages), "files": len(bundle.Files)})
	}
	if cmd.Name() == "describe" {
		release, err := wf.Compile(bundle)
		if err != nil {
			return err
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), wf.Describe(release))
		return err
	}
	enable, _ := cmd.Flags().GetBool("enable")
	return workflowAPI(cmd, "POST", "/releases", map[string]any{"yaml": bundle.YAML, "files": bundle.Files, "version": bundle.Version, "enable": enable})
}

type workflowPathsInput struct {
	Paths []struct {
		Name  string       `json:"name"`
		Steps []wf.SimStep `json:"steps"`
	} `json:"paths"`
}

func runWorkflowStages(cmd *cobra.Command, args []string) error {
	bundle, err := wf.ReadBundle(args[0])
	if err != nil {
		return err
	}
	release, err := wf.Compile(bundle)
	if err != nil {
		return err
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
		"ok":     true,
		"stages": release.Definition.Stages,
	})
}

func runWorkflowPaths(cmd *cobra.Command, args []string) error {
	bundle, err := wf.ReadBundle(args[0])
	if err != nil {
		return err
	}
	release, err := wf.Compile(bundle)
	if err != nil {
		return err
	}
	file, _ := cmd.Flags().GetString("input")
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var input workflowPathsInput
	if err := json.Unmarshal(data, &input); err != nil {
		return fmt.Errorf("invalid paths input: %w", err)
	}
	out := make([]map[string]any, 0, len(input.Paths))
	for _, path := range input.Paths {
		result, err := wf.SimulatePath(release.Definition, path.Steps)
		if err != nil {
			return fmt.Errorf("path %q: %w", path.Name, err)
		}
		out = append(out, map[string]any{"name": path.Name, "result": result})
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"ok": true, "version": release.Definition.Version, "paths": out})
}

func runWorkflowInput(cmd *cobra.Command, args []string) error {
	file, _ := cmd.Flags().GetString("input")
	if file == "" {
		return errors.New("--input is required; use --help for the input contract")
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 6*1024*1024+1))
	if err != nil {
		return err
	}
	if len(data) > 6*1024*1024 || !json.Valid(data) {
		return errors.New("input must be valid JSON under 6 MiB")
	}
	path := "/instances"
	var body any = json.RawMessage(data)
	switch cmd.Name() {
	case "submit":
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		var result wf.Result
		if err := decoder.Decode(&result); err != nil {
			return err
		}
		client, err := newAPIClient(cmd)
		if err != nil {
			return err
		}
		var context struct {
			Step struct {
				ID string `json:"id"`
			} `json:"step"`
		}
		if err := client.GetJSON(cmd.Context(), "/api/workflows/context", &context); err != nil {
			return err
		}
		if _, err := uuid.Parse(context.Step.ID); err != nil {
			return errors.New("server returned no valid workflow step")
		}
		body = map[string]any{"step_id": context.Step.ID, "result": result}
		path = "/results"
	case "human-response", "reconcile-action":
		if _, err := uuid.Parse(args[0]); err != nil {
			return errors.New("instance ID must be a UUID")
		}
		path = "/instances/" + args[0] + "/human-responses"
		if cmd.Name() == "reconcile-action" {
			path = "/instances/" + args[0] + "/action-resolutions"
		}
	}
	return workflowAPI(cmd, "POST", path, body)
}

func workflowAPI(cmd *cobra.Command, method, path string, body any) error {
	if strings.TrimSpace(resolveWorkspaceID(cmd)) == "" {
		return errors.New("workspace ID not set: use --workspace-id or MULTICA_WORKSPACE_ID")
	}
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	var response json.RawMessage
	if method == "GET" {
		err = client.GetJSON(cmd.Context(), "/api/workflows"+path, &response)
	} else {
		err = client.PostJSON(cmd.Context(), "/api/workflows"+path, body, &response)
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(response))
	return err
}
