package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

var feishuCmd = &cobra.Command{
	Use:   "feishu",
	Short: "Send messages through a workspace Feishu bot",
}

var feishuPushCmd = &cobra.Command{
	Use:   "push",
	Short: "Push a message to the Feishu bot owner",
	RunE:  runFeishuPush,
}

func init() {
	feishuPushCmd.Flags().String("installation-id", "", "Feishu installation ID (optional when exactly one Bot is available to this agent)")
	feishuPushCmd.Flags().String("issue-id", "", "Optional issue ID used for quoted-reply routing")
	feishuPushCmd.Flags().String("parent", "", "Source comment UUID to reply under (requires --issue-id)")
	feishuPushCmd.Flags().String("content", "", "Message content (mutually exclusive with --post-file and --card-file)")
	feishuPushCmd.Flags().String("post-file", "", "Path to a Feishu post JSON payload (mutually exclusive with --content and --card-file)")
	feishuPushCmd.Flags().String("card-file", "", "Path to a Feishu interactive card JSON payload (mutually exclusive with --content and --post-file)")
	feishuPushCmd.Flags().String("card-anchor-key", "", "Stable anchor key for a pinned overview card; updates the same card in place")
	feishuPushCmd.Flags().String("idempotency-key", "", "Stable retry key (required)")
	feishuPushCmd.Flags().String("reply-policy", "", "Reply policy: disabled, chat_route, or issue_route")
	feishuCmd.AddCommand(feishuPushCmd)
}

func runFeishuPush(cmd *cobra.Command, _ []string) error {
	workspaceID := strings.TrimSpace(resolveWorkspaceID(cmd))
	if workspaceID == "" {
		return errors.New("workspace ID not set: use --workspace-id or MULTICA_WORKSPACE_ID")
	}
	installationID, _ := cmd.Flags().GetString("installation-id")
	content, _ := cmd.Flags().GetString("content")
	postFile, _ := cmd.Flags().GetString("post-file")
	cardFile, _ := cmd.Flags().GetString("card-file")
	cardAnchorKey, _ := cmd.Flags().GetString("card-anchor-key")
	key, _ := cmd.Flags().GetString("idempotency-key")
	selected := 0
	if strings.TrimSpace(content) != "" {
		selected++
	}
	if strings.TrimSpace(postFile) != "" {
		selected++
	}
	if strings.TrimSpace(cardFile) != "" {
		selected++
	}
	if selected != 1 {
		return errors.New("exactly one of --content, --post-file, or --card-file is required")
	}
	if strings.TrimSpace(cardAnchorKey) != "" && strings.TrimSpace(cardFile) == "" {
		return errors.New("--card-anchor-key requires --card-file")
	}
	if strings.TrimSpace(cardAnchorKey) != "" {
		key = "card_anchor:" + strings.TrimSpace(cardAnchorKey)
	}
	if strings.TrimSpace(key) == "" {
		return errors.New("--idempotency-key is required")
	}
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	body := map[string]any{"idempotency_key": key}
	switch {
	case strings.TrimSpace(cardFile) != "":
		card, err := readFeishuCardFile(cardFile)
		if err != nil {
			return err
		}
		body["card"] = card
		if strings.TrimSpace(cardAnchorKey) != "" {
			body["card_anchor_key"] = strings.TrimSpace(cardAnchorKey)
		}
	case strings.TrimSpace(postFile) != "":
		post, err := readFeishuPostFile(postFile)
		if err != nil {
			return err
		}
		body["post"] = post
	default:
		body["content"] = content
	}
	if strings.TrimSpace(installationID) != "" {
		body["installation_id"] = installationID
	}
	if issueID, _ := cmd.Flags().GetString("issue-id"); strings.TrimSpace(issueID) != "" {
		body["issue_id"] = issueID
	}
	if policy, _ := cmd.Flags().GetString("reply-policy"); strings.TrimSpace(policy) != "" {
		body["reply_policy"] = policy
	}
	if parent, _ := cmd.Flags().GetString("parent"); strings.TrimSpace(parent) != "" {
		if body["issue_id"] == nil {
			return errors.New("--parent requires --issue-id")
		}
		body["parent_id"] = strings.TrimSpace(parent)
	}
	var result map[string]any
	path := "/api/workspaces/" + workspaceID + "/lark/deliveries"
	if err := client.PostJSON(cmd.Context(), path, body, &result); err != nil {
		return fmt.Errorf("push Feishu message: %w", err)
	}
	encoded, _ := json.MarshalIndent(result, "", "  ")
	fmt.Fprintln(cmd.OutOrStdout(), string(encoded))
	return nil
}

func readFeishuPostFile(path string) (json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read --post-file: %w", err)
	}
	if len(data) == 0 || !json.Valid(data) {
		return nil, errors.New("--post-file must contain valid JSON")
	}

	var webhookPayload struct {
		MsgType string `json:"msg_type"`
		Content struct {
			Post json.RawMessage `json:"post"`
		} `json:"content"`
	}
	if err := json.Unmarshal(data, &webhookPayload); err == nil && webhookPayload.MsgType != "" {
		if webhookPayload.MsgType != "post" || len(webhookPayload.Content.Post) == 0 {
			return nil, errors.New("--post-file webhook payload must use msg_type=post and contain content.post")
		}
		return webhookPayload.Content.Post, nil
	}

	var locales map[string]json.RawMessage
	if err := json.Unmarshal(data, &locales); err != nil || len(locales) == 0 {
		return nil, errors.New("--post-file must contain a Feishu post locale object")
	}
	return json.RawMessage(data), nil
}

func readFeishuCardFile(path string) (json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read --card-file: %w", err)
	}
	if len(data) == 0 || !json.Valid(data) {
		return nil, errors.New("--card-file must contain valid JSON")
	}
	var webhookPayload struct {
		MsgType string          `json:"msg_type"`
		Card    json.RawMessage `json:"card"`
	}
	if err := json.Unmarshal(data, &webhookPayload); err == nil && webhookPayload.MsgType != "" {
		if webhookPayload.MsgType != "interactive" || len(webhookPayload.Card) == 0 {
			return nil, errors.New("--card-file webhook payload must use msg_type=interactive and contain card")
		}
		return webhookPayload.Card, nil
	}
	var card map[string]json.RawMessage
	if err := json.Unmarshal(data, &card); err != nil || len(card) == 0 {
		return nil, errors.New("--card-file must contain a Feishu interactive card object")
	}
	return json.RawMessage(data), nil
}
