package util

import "strings"

// IsTaskWatchdogContent identifies platform alerts, including legacy alerts
// stored as agent comments. Member replies remain ordinary user input.
func IsTaskWatchdogContent(content string) bool {
	content = strings.TrimSpace(content)
	return strings.HasPrefix(content, "⚠️ 工作流可能异常停止，请关注") || strings.HasPrefix(content, "⚠️ 工作流可能已静默停止")
}

// InertMentions preserves labels in diagnostic quotations without issuing
// another delegation when those quotations are displayed in issue comments.
func InertMentions(content string) string {
	return MentionRe.ReplaceAllString(content, "$1")
}
