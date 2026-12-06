package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/multica-ai/multica/server/internal/cli"
)

// Slot agents are ordinary agents with a reserved naming convention. No
// server-side changes are needed: a slot is identified by the "agent:" prefix
// on the agent name, and the rest of the name encodes capability, provider
// and model. Keeping this as a convention means the user sees and manages
// slots as normal agents in the UI, and the orchestrating agent can discover
// them with the existing `multica agent list` API.
const slotPrefix = "agent:"

// slotInstructions is deliberately thin. The real role and task arrive at
// run time in the issue description (the task prompt). A slot only fixes the
// durable behavior boundary so reused runs stay in scope.
const slotInstructions = "You are a task executor. Follow the task prompt in the issue description exactly. " +
	"Do not expand scope, do not invent requirements, and do not act on anything outside the described task. " +
	"Report the result concisely in a comment on the issue."

var slotCmd = &cobra.Command{
	Use:   "slot",
	Short: "Manage model slots (reusable agents bound to a model)",
}

var slotListCmd = &cobra.Command{
	Use:   "list",
	Short: "List model slots",
	RunE:  runSlotList,
}

var slotCreateCmd = &cobra.Command{
	Use:   "create <capability> --runtime-id <id> --model <model>",
	Short: "Create a model slot agent",
	Args:  exactArgs(1),
	RunE:  runSlotCreate,
}

var slotShowCmd = &cobra.Command{
	Use:   "show <slot-name>",
	Short: "Show a model slot's details",
	Args:  exactArgs(1),
	RunE:  runSlotShow,
}

type slotSkill struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

type slotAgent struct {
	ID           string      `json:"id"`
	Name         string      `json:"name"`
	Description  string      `json:"description"`
	Instructions string      `json:"instructions"`
	RuntimeID    string      `json:"runtime_id"`
	Model        string      `json:"model"`
	Skills       []slotSkill `json:"skills,omitempty"`
	ArchivedAt   *string     `json:"archived_at"`
}

func init() {
	slotCmd.AddCommand(slotListCmd)
	slotCmd.AddCommand(slotCreateCmd)
	slotCmd.AddCommand(slotShowCmd)

	slotListCmd.Flags().String("output", "table", "Output format: table or json")
	slotCreateCmd.Flags().String("runtime-id", "", "Runtime ID (required)")
	slotCreateCmd.Flags().String("model", "", "Model identifier (required)")
	slotCreateCmd.Flags().String("provider", "", "Provider name for the slot name (default: derived from runtime)")
	slotCreateCmd.Flags().StringSlice("skill-ids", nil, "Workspace skill IDs to bind to the slot agent")
	slotCreateCmd.Flags().String("output", "table", "Output format: table or json")
	slotShowCmd.Flags().String("output", "table", "Output format: table or json")
}

func isSlot(a slotAgent) bool {
	return strings.HasPrefix(a.Name, slotPrefix)
}

func loadSlots(ctx context.Context, client *cli.APIClient) ([]slotAgent, error) {
	var agents []slotAgent
	if err := client.GetJSON(ctx, "/api/agents", &agents); err != nil {
		return nil, err
	}
	slots := make([]slotAgent, 0, len(agents))
	for _, a := range agents {
		if isSlot(a) && a.ArchivedAt == nil {
			slots = append(slots, a)
		}
	}
	return slots, nil
}

func runSlotList(cmd *cobra.Command, _ []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	slots, err := loadSlots(ctx, client)
	if err != nil {
		return fmt.Errorf("list slots: %w", err)
	}

	output, _ := cmd.Flags().GetString("output")
	if output == "json" {
		return cli.PrintJSON(os.Stdout, slots)
	}
	rows := make([][]string, 0, len(slots))
	for _, s := range slots {
		rows = append(rows, []string{s.Name, s.Model, s.RuntimeID})
	}
	cli.PrintTable(os.Stdout, []string{"NAME", "MODEL", "RUNTIME ID"}, rows)
	return nil
}

func runSlotShow(cmd *cobra.Command, args []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	slots, err := loadSlots(ctx, client)
	if err != nil {
		return fmt.Errorf("list slots: %w", err)
	}
	var found *slotAgent
	for i := range slots {
		if slots[i].Name == args[0] {
			found = &slots[i]
			break
		}
	}
	if found == nil {
		return fmt.Errorf("slot %q not found", args[0])
	}

	output, _ := cmd.Flags().GetString("output")
	if output == "json" {
		return cli.PrintJSON(os.Stdout, found)
	}
	skillNames := make([]string, 0, len(found.Skills))
	for _, s := range found.Skills {
		if s.Enabled {
			skillNames = append(skillNames, s.Name)
		}
	}
	fmt.Printf("Name: %s\nModel: %s\nRuntime: %s\nSkills: %v\nInstructions: %s\n",
		found.Name, found.Model, found.RuntimeID, skillNames, found.Instructions)
	return nil
}

func runSlotCreate(cmd *cobra.Command, args []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	runtimeID, _ := cmd.Flags().GetString("runtime-id")
	model, _ := cmd.Flags().GetString("model")
	if runtimeID == "" || model == "" {
		return fmt.Errorf("--runtime-id and --model are required")
	}
	provider, _ := cmd.Flags().GetString("provider")
	skillIDs, _ := cmd.Flags().GetStringSlice("skill-ids")

	// Derive a short, stable model token for the name. Keep it readable and
	// safe to use on a shell command line.
	shortModel := model
	if i := strings.LastIndex(shortModel, "/"); i >= 0 {
		shortModel = shortModel[i+1:]
	}
	shortModel = strings.NewReplacer(" ", "-", ":", "-").Replace(shortModel)

	name := fmt.Sprintf("%s%s:%s:%s", slotPrefix, args[0], provider, shortModel)
	if provider == "" {
		name = fmt.Sprintf("%s%s:%s", slotPrefix, args[0], shortModel)
	}

	body := map[string]any{
		"name":         name,
		"description":  fmt.Sprintf("Model slot for %s tasks using %s", args[0], model),
		"instructions": slotInstructions,
		"runtime_id":   runtimeID,
		"model":        model,
	}
	if len(skillIDs) > 0 {
		body["skill_ids"] = skillIDs
	}

	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	var agent slotAgent
	if err := client.PostJSON(ctx, "/api/agents", body, &agent); err != nil {
		return fmt.Errorf("create slot: %w", err)
	}

	output, _ := cmd.Flags().GetString("output")
	if output == "json" {
		return cli.PrintJSON(os.Stdout, agent)
	}
	fmt.Printf("Created slot %s (id: %s)\n", agent.Name, agent.ID)
	return nil
}
