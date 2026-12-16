package lark

import (
	"fmt"
	"strings"
)

type AgentBotCapability struct {
	InstallationID string
	TargetType     string
	TargetID       string
	TargetName     string
}

// BuildAgentBotInstructions renders the server-owned instruction block sent
// through the existing daemon claim Agent.Instructions field. Keeping this
// capability server-owned means a daemon connected to a server without native
// Feishu delivery never advertises a command that server cannot execute.
func BuildAgentBotInstructions(bots []AgentBotCapability) string {
	if len(bots) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Feishu Notifications\n\n")
	b.WriteString("You can proactively send a Feishu message to the user who installed your shared Bot. This capability is available to you through your squad membership and must not be used for recipients outside that squad.\n\n")
	if len(bots) == 1 {
		fmt.Fprintf(&b, "Use this active Bot installation: `%s`", bots[0].InstallationID)
		if bots[0].TargetName != "" {
			fmt.Fprintf(&b, " (%s: %s)", bots[0].TargetType, bots[0].TargetName)
		}
		b.WriteString(".\n\n")
		fmt.Fprintf(&b, "`multica feishu push --installation-id %s --content \"<message>\" --idempotency-key \"<unique-stable-key>\" [--issue-id <issue-id>]`\n\n", bots[0].InstallationID)
	} else {
		b.WriteString("More than one active Bot is available. Choose the installation that matches the intended squad:\n\n")
		for _, bot := range bots {
			label := bot.TargetName
			if label == "" {
				label = bot.TargetID
			}
			fmt.Fprintf(&b, "- `%s` — %s: %s\n", bot.InstallationID, bot.TargetType, label)
		}
		b.WriteString("\nRun `multica feishu push --installation-id <installation-id-above> --content \"<message>\" --idempotency-key \"<unique-stable-key>\" [--issue-id <issue-id>]`.\n\n")
	}
	b.WriteString("Use a different idempotency key for each distinct message. Always pass `--issue-id` when this task works on an issue: the push then lands in that issue's topic instead of the chat's main window. Omit it only for a message that belongs to this agent's chat session alone, and include it when a quoted reply should return to this agent in that issue. If an issue-routed push succeeds, it already persists the pushed content as this task's final issue comment: do not also call `multica issue comment add`, and do not post a delivery receipt or message ID. If the push fails, preserve the error and use the normal issue-comment path for any result that still must be delivered.")
	return b.String()
}
