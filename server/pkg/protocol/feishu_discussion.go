package protocol

import "strings"

// FeishuDiscussionBlock labels historical speakers separately from the
// member who requested this turn, including when it is a live input.
func FeishuDiscussionBlock(text string) string {
	if text == "" {
		return ""
	}
	return "\n\nFeishu discussion (reference material for this request):\n> " + strings.ReplaceAll(text, "\n", "\n> ")
}
