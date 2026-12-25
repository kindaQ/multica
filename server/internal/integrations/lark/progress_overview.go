package lark

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/channel"
	"github.com/multica-ai/multica/server/internal/integrations/channel/engine"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const (
	progressOverviewWindow  = 7 * 24 * time.Hour
	progressOverviewLimit   = 10
	progressOverviewScan    = 500
	progressActivityLimit   = 6
	WorkspaceOverviewAnchor = "workspace-overview"
)

func (r *RouteResolver) handleProgressOverview(ctx context.Context, result engine.RouteResolution, msg channel.InboundMessage) (engine.RouteResolution, error) {
	result.Handled = true
	issueID, _, err := r.issueForTopic(ctx, result.Installation, msg)
	if err != nil {
		return result, err
	}
	if issueID.Valid {
		result.IssueID = issueID
		card, overviewErr := r.issueProgressCard(ctx, issueID)
		if overviewErr != nil {
			return result, overviewErr
		}
		result.ControlCard = card
		result.ControlAnchorKey = "issue:" + uuidString(issueID)
		return result, nil
	}
	card, err := r.workspaceProgressCard(ctx, result.Installation.WorkspaceID)
	if err != nil {
		return result, err
	}
	result.ControlCard = card
	result.ControlAnchorKey = WorkspaceOverviewAnchor
	return result, nil
}

func (r *RouteResolver) issueProgressCard(ctx context.Context, issueID pgtype.UUID) (string, error) {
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
		Limit:   progressActivityLimit,
	})
	if err != nil {
		return "", fmt.Errorf("list activities for progress card: %w", err)
	}

	running := 0
	statuses := make([]string, 0, len(tasks))
	for _, task := range tasks {
		if task.Status == "running" || task.Status == "dispatched" {
			running++
		}
		if task.Status != "" {
			statuses = append(statuses, task.Status)
		}
	}
	title := fmt.Sprintf("#%d %s", issue.Number, issue.Title)
	summary := fmt.Sprintf("状态：%s｜负责人：%s｜运行中任务：%d 个",
		issue.Status, r.assigneeName(ctx, issue.AssigneeType, issue.AssigneeID), running)
	lines := []string{"**" + summary + "**"}
	if len(statuses) > 0 {
		lines = append(lines, "任务状态："+strings.Join(statuses, "，"))
	}
	lines = append(lines, "**最近动态**")
	if len(activities) == 0 {
		lines = append(lines, "暂无记录。")
	} else {
		for i := len(activities) - 1; i >= 0; i-- {
			activity := activities[i]
			stamp := ""
			if activity.CreatedAt.Valid {
				stamp = activity.CreatedAt.Time.Local().Format("01-02 15:04")
			}
			lines = append(lines, fmt.Sprintf("%d. %s %s", len(activities)-i, stamp, activity.Action))
		}
	}
	return marshalProgressCard("Issue 进展", title, summary, []any{
		markdownElement("**当前状态**\n" + strings.Join(lines, "\n")),
	})
}

func (r *RouteResolver) workspaceProgressCard(ctx context.Context, workspaceID pgtype.UUID) (string, error) {
	issues, err := r.q.ListIssues(ctx, db.ListIssuesParams{
		WorkspaceID: workspaceID,
		Limit:       progressOverviewScan,
	})
	if err != nil {
		return "", fmt.Errorf("list issues for progress card: %w", err)
	}
	cutoff := time.Now().Add(-progressOverviewWindow)
	type recentIssue struct {
		row    db.ListIssuesRow
		active time.Time
	}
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
	if len(recent) > progressOverviewLimit {
		recent = recent[:progressOverviewLimit]
	}
	summary := fmt.Sprintf("最近一周有进展的 Issue（%d 个）", len(recent))
	elements := []any{}
	if len(recent) == 0 {
		elements = append(elements, markdownElement("最近一周没有有进展的 Issue。"))
	} else {
		rows := make([]map[string]any, 0, len(recent))
		for _, item := range recent {
			rows = append(rows, map[string]any{
				"issue":  fmt.Sprintf("#%d", item.row.Number),
				"title":  item.row.Title,
				"status": item.row.Status,
				"owner":  r.assigneeName(ctx, item.row.AssigneeType, item.row.AssigneeID),
				"active": item.active.Local().Format("01-02 15:04"),
			})
		}
		elements = append(elements, map[string]any{
			"tag":       "table",
			"page_size": progressOverviewLimit,
			"columns": []map[string]any{
				{"name": "issue", "display_name": "Issue", "data_type": "text"},
				{"name": "title", "display_name": "标题", "data_type": "text"},
				{"name": "status", "display_name": "状态", "data_type": "text"},
				{"name": "owner", "display_name": "负责人", "data_type": "text"},
				{"name": "active", "display_name": "最近进展", "data_type": "text"},
			},
			"rows": rows,
		})
	}
	return marshalProgressCard("工作区总览", summary, summary, elements)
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
