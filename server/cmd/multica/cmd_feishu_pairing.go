package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"
)

func newFeishuPairingCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "pairing", Short: "Manage access to your Feishu bot"}
	cmd.AddCommand(&cobra.Command{Use: "list", Short: "List your pending requests and approved users", Args: cobra.NoArgs, RunE: runFeishuPairingList})
	cmd.AddCommand(&cobra.Command{Use: "approve <code>", Short: "Approve a Feishu user using your personal Multica login", Args: cobra.ExactArgs(1), RunE: runFeishuPairingApprove})
	cmd.AddCommand(&cobra.Command{Use: "revoke <pairing-id>", Short: "Revoke a user's access to your Feishu bot", Args: cobra.ExactArgs(1), RunE: runFeishuPairingRevoke})
	return cmd
}
func init() { feishuCmd.AddCommand(newFeishuPairingCommand()) }

func runFeishuPairingList(cmd *cobra.Command, args []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	var result any
	if err = client.GetJSON(cmd.Context(), "/api/lark/pairings", &result); err != nil {
		return err
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
}
func runFeishuPairingApprove(cmd *cobra.Command, args []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	var result map[string]any
	if err = client.PostJSON(cmd.Context(), "/api/lark/pairings/approve", map[string]string{"code": strings.ToUpper(strings.TrimSpace(args[0]))}, &result); err != nil {
		return fmt.Errorf("approve pairing: %w", err)
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
}
func runFeishuPairingRevoke(cmd *cobra.Command, args []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	var result map[string]any
	if err = client.DeleteJSONResponse(cmd.Context(), "/api/lark/pairings/"+url.PathEscape(args[0]), &result); err != nil {
		return fmt.Errorf("revoke pairing: %w", err)
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
}
