package lark

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/channel"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const (
	progressOverviewWindow = 7 * 24 * time.Hour
	progressOverviewLimit  = 10
	progressOverviewMax    = 50
	progressOverviewScan   = 500
	progressTrailChanges   = 5
	progressTrailScan      = 24
)

func (r *RouteResolver) handleProgressOverview(ctx context.Context, result engine.RouteResolution, msg channel.InboundMessage) (engine.RouteResolution, error) {
	result.Handled = true
	prefix := ""
	if workspace, err := r.q.GetWorkspace(ctx, result.Installation.WorkspaceID); err == nil {
		prefix = strings.TrimSpace(workspace.IssuePrefix)
	}
	issueID, _, err := r.issueForTopic(ctx, result.Installation, msg)
	if err != nil {
		return result, err
	}
	if issueID.Valid {
		result.IssueID = issueID
		card, overviewErr := r.issueProgressCard(ctx, result.Installation, issueID, prefix)
		if overviewErr != nil {
			return result, overviewErr
		}
		result.ControlCard = card
		return result, nil
	}
	card, err := r.workspaceProgressCard(ctx, result.Installation, prefix)
	if err != nil {
		return result, err
	}
	result.ControlCard = card
	return result, nil
}

func (r *RouteResolver) issueProgressCard(ctx context.Context, inst engine.ResolvedInstallation, issueID pgtype.UUID, prefix string) (string, error) {
	issue, err := r.q.GetIssue(ctx, issueID)
	if err != nil {
		return "", fmt.Errorf("load issue for progress card: %w", err)
	}
	tasks, err := r.q.ListActiveTasksByIssue(ctx, issueID)
	if err != nil {
		return "", fmt.Errorf("list active tasks for progress card: %w", err)
	}
	activities, err := r.q.ListActivitiesForIssue(ctx, db.ListActivitiesForIssueParams{
		IssueID: issueID,
		Limit:   progressTrailScan,
	})
	if err != nil {
		return "", fmt.Errorf("list activities for progress card: %w", err)
	}
	comments, err := r.q.ListCommentsForIssue(ctx, db.ListCommentsForIssueParams{
		IssueID:     issueID,
		WorkspaceID: issue.WorkspaceID,
		Limit:       20,
	})
	if err != nil {
		return "", fmt.Errorf("list comments for progress card: %w", err)
	}

	running := 0
	for _, task := range tasks {
		if task.Status == "running" || task.Status == "dispatched" {
			running++
		}
	}
	label := issueLabel(prefix, issue.Number)
	owner := humanAssignee(r.assigneeName(ctx, issue.AssigneeType, issue.AssigneeID))
	status := humanStatus(issue.Status)
	summary := fmt.Sprintf("当前阶段：%s｜负责人：%s｜进行中的工作：%d 项", status, owner, running)
	title := fmt.Sprintf("%s %s", label, shortTitle(issue.Title, 36))

	elements := []any{
		markdownElement("**" + title + "**"),
		map[string]any{
			"tag":       "table",
			"page_size": progressOverviewLimit,
			"columns": []map[string]any{
				{"name": "issue", "display_name": "编号", "data_type": "text", "width": "90px"},
				{"name": "status", "display_name": "当前阶段", "data_type": "options", "width": "170px"},
				{"name": "owner", "display_name": "负责人", "data_type": "text", "width": "80px"},
				{"name": "active", "display_name": "进行中的工作", "data_type": "text", "width": "auto"},
			},
			"rows": []map[string]any{{
				"issue":  label,
				"status": []map[string]any{{"text": status, "color": statusColor(issue.Status)}},
				"owner":  owner,
				"active": fmt.Sprintf("%d 项", running),
			}},
		},
		markdownElement("**下一步**\n" + nextStepForStatus(issue.Status)),
	}
	if conclusions := r.formatRecentConclusions(ctx, inst, issueID, comments); len(conclusions) > 0 {
		elements = append(elements, markdownElement("**最新结论**"))
		elements = append(elements, conclusions...)
	}
	if trail := formatStatusTrail(activities); trail != "" {
		elements = append(elements, markdownElement("**流程节点**\n"+trail))
	}
	return marshalProgressCard("事项进展", summary, summary, elements)
}

func nextStepForStatus(status string) string {
	switch status {
	case "req_review":
		return "等你确认需求范围与口径，确认后进入方案设计。"
	case "solution_review":
		return "等你确认技术方案，确认后进入用例设计。"
	case "case_approval":
		return "等你批准用例审核稿，批准后进入开发实现。"
	case "change_record_review":
		return "等你确认变更记录，确认后进入测试前评审。"
	case "test_result_review":
		return "等你确认测试结果：通过后进入归档与知识库回写，驳回则退回开发实现。"
	case "archive_writeback":
		return "正在归档与回写知识库，完成后闭环。"
	case "blocked":
		return "当前有阻塞，等待解除阻塞或调整范围。"
	case "done":
		return "事项已完成，无需进一步操作。"
	case "todo":
		return "尚未开始，等待负责人接入。"
	default:
		return "按既定流程推进；有新指令会即时调整。"
	}
}

// formatRecentConclusions surfaces the latest human-readable agent conclusions
// as native open_url buttons (more reliable than markdown links inside cards),
// each linked to the exact Feishu topic message when a delivery exists.
func (r *RouteResolver) formatRecentConclusions(ctx context.Context, inst engine.ResolvedInstallation, issueID pgtype.UUID, comments []db.Comment) []any {
	elements := make([]any, 0, 6)
	fallback := ""
	count := 0
	for i := len(comments) - 1; i >= 0 && count < 3; i-- {
		comment := comments[i]
		content := strings.TrimSpace(comment.Content)
		if content == "" || strings.HasPrefix(content, "/note") || strings.HasPrefix(content, "/steer") {
			continue
		}
		parts := strings.Split(content, "\n")
		headline := shortTitle(strings.TrimSpace(parts[0]), 30)
		detail := ""
		for _, part := range parts[1:] {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" || strings.HasPrefix(trimmed, "──") {
				continue
			}
			detail = cleanSummaryLine(trimmed)
			break
		}
		stamp := ""
		if comment.CreatedAt.Valid {
			stamp = comment.CreatedAt.Time.Local().Format("01-02 15:04")
		}
		link := r.commentMessageLink(ctx, inst, issueID, comment.ID)
		if link != "" {
			buttonText := headline
			if stamp != "" {
				buttonText += " · " + stamp
			}
			elements = append(elements, map[string]any{
				"tag":  "button",
				"text": map[string]any{"tag": "plain_text", "content": buttonText},
				"type": "primary_text", "size": "small",
				"behaviors": []any{map[string]any{
					"type": "open_url", "default_url": link,
					"pc_url": link, "ios_url": link, "android_url": link,
				}},
			})
		} else {
			if fallback == "" {
				fallback = r.issueTopicLink(ctx, inst, issueID)
			}
			entry := stamp + " **" + headline + "**"
			if fallback != "" {
				entry = "[" + entry + "](" + fallback + ")"
			}
			elements = append(elements, markdownElement(entry))
		}
		if detail != "" {
			elements = append(elements, markdownElement("<font color='grey'>" + detail + "</font>"))
		}
		count++
	}
	return elements
}

// commentMessageLink resolves the Feishu message delivered for a comment and
// builds an AppLink that lands directly on that message inside its topic.
func (r *RouteResolver) commentMessageLink(ctx context.Context, inst engine.ResolvedInstallation, issueID, commentID pgtype.UUID) string {
	if !inst.WorkspaceID.Valid || !inst.ID.Valid || !issueID.Valid || !commentID.Valid {
		return ""
	}
	lookup, creds := r.threadLookup(ctx, inst.ID)
	if lookup == nil {
		return ""
	}
	delivery, err := r.q.GetNotificationForComment(ctx, db.GetNotificationForCommentParams{
		WorkspaceID: inst.WorkspaceID, IssueID: issueID, InstallationID: inst.ID, CommentID: commentID,
	})
	if err != nil {
		return ""
	}
	messages, err := r.q.ListChannelDeliveryMessages(ctx, delivery.ID)
	if err != nil {
		return ""
	}
	messageID := ""
	for _, message := range messages {
		if message.Status == "sent" && message.ChannelMessageID.Valid && message.ChannelMessageID.String != "" {
			messageID = message.ChannelMessageID.String
			break
		}
	}
	if messageID == "" {
		return ""
	}
	threadID, position, err := lookup.GetMessageThreadAnchor(ctx, creds, messageID)
	if err != nil || threadID == "" || position == "" {
		return ""
	}
	chatID := r.issueChatID(ctx, inst, issueID)
	if chatID == "" {
		return ""
	}
	return feishuThreadLink(chatID, threadID, position)
}

func (r *RouteResolver) issueChatID(ctx context.Context, inst engine.ResolvedInstallation, issueID pgtype.UUID) string {
	if !issueID.Valid || !inst.WorkspaceID.Valid || !inst.ID.Valid {
		return ""
	}
	thread, err := r.q.GetIssueChatThread(ctx, db.GetIssueChatThreadParams{
		WorkspaceID: inst.WorkspaceID, InstallationID: inst.ID, IssueID: issueID,
	})
	if err != nil {
		return ""
	}
	return thread.ChatID
}

func feishuThreadLink(chatID, threadID, position string) string {
	q := url.Values{}
	q.Set("open_chat_id", chatID)
	q.Set("open_thread_id", threadID)
	q.Set("openchatid", chatID)
	q.Set("openthreadid", threadID)
	q.Set("thread_position", position)
	return "https://applink.feishu.cn/client/thread/open?" + q.Encode()
}

// formatStatusTrail renders recent stage transitions as a vertical node chain:
// colored dots joined by a line, each with a short status tag, current node
// highlighted. Card 2.0 has no native timeline component.
func formatStatusTrail(activities []db.ActivityLog) string {
	type transition struct{ from, to string }
	changes := make([]transition, 0, progressTrailChanges)
	for i := len(activities) - 1; i >= 0 && len(changes) < progressTrailChanges; i-- {
		activity := activities[i]
		if activity.Action != "status_changed" {
			continue
		}
		var details struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := json.Unmarshal(activity.Details, &details); err != nil || details.To == "" {
			continue
		}
		changes = append(changes, transition{from: details.From, to: details.To})
	}
	if len(changes) == 0 {
		return ""
	}
	type stageNode struct{ key, name string }
	nodes := make([]stageNode, 0, len(changes)+1)
	nodes = append(nodes, stageNode{key: changes[len(changes)-1].from, name: humanStatus(changes[len(changes)-1].from)})
	for i := len(changes) - 1; i >= 0; i-- {
		nodes = append(nodes, stageNode{key: changes[i].to, name: humanStatus(changes[i].to)})
	}
	current := nodes[len(nodes)-1].key
	lines := make([]string, 0, len(nodes)*2-1)
	for i, node := range nodes {
		name := strings.TrimSpace(node.name)
		dot := "<font color='green'>●</font>"
		tag := "<text_tag color='green'>已完成</text_tag>"
		if i == len(nodes)-1 {
			switch {
			case isPendingStatus(current) || current == "blocked":
				dot = "<font color='orange'>●</font>"
				tag = "<text_tag color='orange'>等你拍板</text_tag>"
			case current == "done":
				tag = "<text_tag color='green'>已完成</text_tag>"
			default:
				dot = "<font color='blue'>●</font>"
				tag = "<text_tag color='blue'>进行中</text_tag>"
			}
			name = "**" + name + "**"
		} else if isPendingStatus(node.key) {
			tag = "<text_tag color='green'>已确认</text_tag>"
		}
		lines = append(lines, dot+" "+name+" "+tag)
		if i < len(nodes)-1 {
			lines = append(lines, "<font color='grey'>│</font>")
		}
	}
	return strings.Join(lines, "\n")
}

func cleanSummaryLine(line string) string {
	line = strings.TrimLeft(line, "-*> ")
	for {
		start := strings.Index(line, "[")
		end := strings.Index(line, "](")
		if start < 0 || end <= start {
			break
		}
		close := strings.Index(line[end:], ")")
		if close < 0 {
			break
		}
		line = line[:start] + line[start+1:end] + line[end+close+1:]
	}
	line = strings.ReplaceAll(line, "**", "")
	line = strings.Join(strings.Fields(line), " ")
	return shortTitle(line, 60)
}

func (r *RouteResolver) workspaceProgressCard(ctx context.Context, inst engine.ResolvedInstallation, prefix string) (string, error) {
	issues, err := r.q.ListIssues(ctx, db.ListIssuesParams{
		WorkspaceID: inst.WorkspaceID,
		Limit:       progressOverviewScan,
	})
	if err != nil {
		return "", fmt.Errorf("list issues for progress card: %w", err)
	}
	cutoff := time.Now().Add(-progressOverviewWindow)
	recent := make([]recentIssue, 0, progressOverviewLimit)
	for _, issue := range issues {
		active := issueActivityTime(issue)
		if active.Before(cutoff) {
			continue
		}
		recent = append(recent, recentIssue{row: issue, active: active})
	}
	sort.Slice(recent, func(i, j int) bool {
		if recent[i].active.Equal(recent[j].active) {
			return recent[i].row.Number > recent[j].row.Number
		}
		return recent[i].active.After(recent[j].active)
	})
	if len(recent) > progressOverviewMax {
		recent = recent[:progressOverviewMax]
	}
	attention := make([]recentIssue, 0, len(recent))
	others := make([]recentIssue, 0, len(recent))
	for _, item := range recent {
		if isPendingStatus(item.row.Status) || item.row.Status == "blocked" {
			attention = append(attention, item)
		} else {
			others = append(others, item)
		}
	}
	summary := fmt.Sprintf("待人工决策 %d 项｜其他 %d 项", len(attention), len(others))
	elements := []any{}
	if len(recent) == 0 {
		elements = append(elements, markdownElement("最近一周没有更新的事项。"))
	} else {
		elements = append(elements, progressTable("**待人工决策**", attention, prefix, ctx, r, inst)...)
		elements = append(elements, progressTable("**其他**", others, prefix, ctx, r, inst)...)
	}
	return marshalProgressCard("工作区进展", summary, summary, elements)
}

func marshalProgressCard(header, title, summary string, elements []any) (string, error) {
	card := map[string]any{
		"schema": "2.0",
		"config": map[string]any{
			"update_multi": true,
			"width_mode":   "fill",
			"summary":      map[string]any{"content": summary},
		},
		"header": map[string]any{
			"title":    map[string]any{"tag": "plain_text", "content": header},
			"subtitle": map[string]any{"tag": "plain_text", "content": title},
			"template": "blue",
		},
		"body": map[string]any{
			"direction":        "vertical",
			"vertical_spacing": "12px",
			"padding":          "12px 12px 20px 12px",
			"elements":         elements,
		},
	}
	encoded, err := json.Marshal(card)
	return string(encoded), err
}

func markdownElement(content string) map[string]any {
	return map[string]any{"tag": "markdown", "content": content}
}

func humanStatus(status string) string {
	switch status {
	case "todo":
		return "待开始"
	case "in_progress":
		return "进行中"
	case "req_design":
		return "需求分析"
	case "req_review":
		return "待确认需求"
	case "solution_design":
		return "方案设计"
	case "solution_review":
		return "待确认方案"
	case "case_design":
		return "用例设计"
	case "case_review":
		return "用例评审"
	case "case_approval":
		return "待确认用例"
	case "change_record":
		return "编写变更记录"
	case "change_record_review":
		return "待确认变更记录"
	case "dev_implement":
		return "开发实现"
	case "pretest_review":
		return "测试前评审"
	case "test_exec":
		return "测试执行"
	case "test_result_review":
		return "待确认测试结果"
	case "archive_writeback":
		return "归档与回写"
	case "delivery_check":
		return "交付核对"
	case "blocked":
		return "阻塞"
	case "done":
		return "已完成"
	default:
		return "处理中"
	}
}

func humanAssignee(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "brain":
		return "队长"
	case "planner":
		return "方案"
	case "developer":
		return "开发"
	case "tester":
		return "测试"
	case "helper":
		return "协助"
	case "orchestrator":
		return "调度"
	case "memory manager":
		return "记忆管理"
	default:
		return name
	}
}

func humanActivity(action string) string {
	switch action {
	case "status_changed":
		return "阶段变更"
	case "comment_created":
		return "新增评论"
	case "created":
		return "创建事项"
	case "assignee_changed":
		return "负责人变更"
	case "task_started":
		return "开始执行"
	case "task_completed":
		return "执行完成"
	case "updated", "description_updated":
		return "内容更新"
	default:
		return "有更新"
	}
}

type recentIssue struct {
	row    db.ListIssuesRow
	active time.Time
}

func progressTable(heading string, items []recentIssue, prefix string, ctx context.Context, r *RouteResolver, inst engine.ResolvedInstallation) []any {
	if len(items) == 0 {
		return nil
	}
	rows := make([]map[string]any, 0, len(items))
	for _, item := range items {
		label := issueLabel(prefix, item.row.Number)
		if link := r.issueTopicLink(ctx, inst, item.row.ID); link != "" {
			label = "[" + label + "](" + link + ")"
		}
		rows = append(rows, map[string]any{
			"issue":  label,
			"title":  shortTitle(item.row.Title, 36),
			"status": []map[string]any{{"text": humanStatus(item.row.Status), "color": statusColor(item.row.Status)}},
			"owner":  humanAssignee(r.assigneeName(ctx, item.row.AssigneeType, item.row.AssigneeID)),
		})
	}
	return []any{
		markdownElement(heading),
		map[string]any{
			"tag":       "table",
			"page_size": progressOverviewLimit,
			"columns": []map[string]any{
				{"name": "issue", "display_name": "编号", "data_type": "lark_md", "width": "90px"},
				{"name": "title", "display_name": "事项", "data_type": "text", "width": "auto"},
				{"name": "status", "display_name": "当前阶段", "data_type": "options", "width": "170px"},
				{"name": "owner", "display_name": "负责人", "data_type": "text", "width": "80px"},
			},
			"rows": rows,
		},
	}
}

func isPendingStatus(status string) bool {
	switch status {
	case "req_review", "solution_review", "case_approval", "change_record_review", "test_result_review", "archive_writeback":
		return true
	default:
		return false
	}
}

type threadIDResolver interface {
	GetMessageThreadID(ctx context.Context, creds InstallationCredentials, messageID string) (string, error)
	LatestThreadPosition(ctx context.Context, creds InstallationCredentials, threadID string) (string, error)
	GetMessageThreadAnchor(ctx context.Context, creds InstallationCredentials, messageID string) (string, string, error)
}

func (r *RouteResolver) issueTopicLink(ctx context.Context, inst engine.ResolvedInstallation, issueID pgtype.UUID) string {
	if !issueID.Valid || !inst.WorkspaceID.Valid || !inst.ID.Valid {
		return ""
	}
	thread, err := r.q.GetIssueChatThread(ctx, db.GetIssueChatThreadParams{
		WorkspaceID: inst.WorkspaceID, InstallationID: inst.ID, IssueID: issueID,
	})
	if err != nil || thread.ChatID == "" || thread.RootMessageID == "" {
		return ""
	}
	lookup, creds := r.threadLookup(ctx, inst.ID)
	if lookup != nil {
		if threadID, err := lookup.GetMessageThreadID(ctx, creds, thread.RootMessageID); err == nil && threadID != "" {
			position := "-1"
			if latest, err := lookup.LatestThreadPosition(ctx, creds, threadID); err == nil && latest != "" {
				position = latest
			}
			return feishuThreadLink(thread.ChatID, threadID, position)
		}
	}
	q := url.Values{}
	q.Set("openChatId", thread.ChatID)
	return "https://applink.feishu.cn/client/chat/open?" + q.Encode()
}

func (r *RouteResolver) threadLookup(ctx context.Context, installationID pgtype.UUID) (threadIDResolver, InstallationCredentials) {
	lookup, ok := r.client.(threadIDResolver)
	if !ok || lookup == nil || r.credentials == nil || !installationID.Valid {
		return nil, InstallationCredentials{}
	}
	inst, err := r.q.GetLarkInstallation(ctx, installationID)
	if err != nil {
		return nil, InstallationCredentials{}
	}
	creds, err := installationCredentialsFor(inst, r.credentials)
	if err != nil {
		return nil, InstallationCredentials{}
	}
	return lookup, creds
}

func issueLabel(prefix string, number int32) string {
	if prefix != "" {
		return prefix + "-" + strconv.Itoa(int(number))
	}
	return "#" + strconv.Itoa(int(number))
}

func statusColor(status string) string {
	switch status {
	case "done":
		return "green"
	case "blocked":
		return "red"
	case "req_review", "solution_review", "case_approval", "change_record_review", "test_result_review", "archive_writeback":
		return "orange"
	case "todo":
		return "grey"
	default:
		return "blue"
	}
}

func shortTitle(title string, maxRunes int) string {
	runes := []rune(strings.TrimSpace(title))
	if len(runes) <= maxRunes {
		return string(runes)
	}
	return string(runes[:maxRunes]) + "…"
}

func issueActivityTime(issue db.ListIssuesRow) time.Time {
	if issue.LastActivityAt.Valid {
		return issue.LastActivityAt.Time
	}
	if issue.UpdatedAt.Valid {
		return issue.UpdatedAt.Time
	}
	return time.Time{}
}

func (r *RouteResolver) assigneeName(ctx context.Context, assigneeType pgtype.Text, assigneeID pgtype.UUID) string {
	if !assigneeID.Valid {
		return "未分配"
	}
	switch assigneeType.String {
	case "agent":
		if agent, err := r.q.GetAgent(ctx, assigneeID); err == nil {
			return agent.Name
		}
	case "member":
		if user, err := r.q.GetUser(ctx, assigneeID); err == nil {
			return user.Name
		}
	}
	raw := assigneeID.String()
	if len(raw) > 8 {
		return raw[:8]
	}
	return raw
}
