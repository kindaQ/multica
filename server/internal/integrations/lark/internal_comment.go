package lark

import (
	"strings"
	"unicode"

	"github.com/multica-ai/multica/server/internal/util"
)

// isInternalIssueComment mirrors the command and mention boundaries used by
// Issue routing. Callers must first establish that the author is an agent.
func isInternalIssueComment(content string) bool {
	firstToken := strings.TrimLeft(content, " \t\r\n")
	if i := strings.IndexFunc(firstToken, unicode.IsSpace); i >= 0 {
		firstToken = firstToken[:i]
	}
	if strings.EqualFold(firstToken, "/note") {
		return true
	}
	for _, mention := range util.ParseMentions(content) {
		if mention.Type == "agent" || mention.Type == "squad" {
			return true
		}
	}
	return false
}
