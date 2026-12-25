package lark

import (
	"context"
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
	progressOverviewWindow = 7 * 24 * time.Hour
	progressOverviewLimit  = 10
	progressOverviewScan   = 500
	progressActivityLimit  = 6
)

func (r *RouteResolver) handleProgressOverview(ctx context.Context, result engine.RouteResolution, msg channel.InboundMessage) (engine.RouteResolution, error) {
	result.Handled = true
	issueID, _, err := r.issueForTopic(ctx, result.Installation, msg)
	if err != nil {
		return result, err
	}
	if issueID.Valid {
		result.IssueID = issueID
		text, overviewErr := r.issueProgressOverview(ctx, issueID)
		if overviewErr != nil {
			return result, overviewErr
		}
		result.Message = text
		return result, nil
	}
	text, err := r.workspaceProgressOverview(ctx, result.Installation.WorkspaceID)
	if err != nil {
		return result, err
	}
	result.Message = text
	return result, nil
}

func (r *RouteResolver) issueProgressOverview(ctx context.Context, issueID pgtype.UUID) (string, error) {
	issue, err := r.q.GetIssue(ctx, issueID)
	if err != nil {
		return "", fmt.Errorf("load issue for progress overview: %w", err)
	}
	tasks, err := r.q.ListActiveTasksByIssue(ctx, issueID)
	if err != nil {
		return "", fmt.Errorf("list active tasks for progress overview: %w", err)
	}
	activities, err := r.q.ListActivitiesForIssue(ctx, db.ListActivitiesForIssueParams{
		IssueID: issueID,
		Limit:   progressActivityLimit,
	})
	if err != nil {
		return "", fmt.Errorf("list activities for progress overview: %w", err)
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

	lines := []string{
		fmt.Sprintf("#%d %s", issue.Number, issue.Title),
		fmt.Sprintf("状态：%s｜负责人：%s｜运行中任务：%d 个", issue.Status, r.assigneeName(ctx, issue.AssigneeType, issue.AssigneeID), running),
	}
	if len(statuses) > 0 {
		lines = append(lines, "任务状态："+strings.Join(statuses, "，"))
	}
	lines = append(lines, "最近动态：")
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
	return strings.Join(lines, "\n"), nil
}

func (r *RouteResolver) workspaceProgressOverview(ctx context.Context, workspaceID pgtype.UUID) (string, error) {
	issues, err := r.q.ListIssues(ctx, db.ListIssuesParams{
		WorkspaceID: workspaceID,
		Limit:       progressOverviewScan,
	})
	if err != nil {
		return "", fmt.Errorf("list issues for progress overview: %w", err)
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
	if len(recent) == 0 {
		return "最近一周没有有进展的 Issue。", nil
	}
	lines := []string{fmt.Sprintf("最近一周有进展的 Issue（%d 个）：", len(recent))}
	for i, item := range recent {
		lines = append(lines, fmt.Sprintf("%d. #%d %s｜状态：%s｜负责人：%s｜%s",
			i+1, item.row.Number, item.row.Title, item.row.Status,
			r.assigneeName(ctx, item.row.AssigneeType, item.row.AssigneeID),
			item.active.Local().Format("01-02 15:04")))
	}
	return strings.Join(lines, "\n"), nil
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
