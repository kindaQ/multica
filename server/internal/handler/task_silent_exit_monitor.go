package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/integrations/lark"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

const (
	taskSilentExitTickInterval  = time.Minute
	taskSilentExitGracePeriod   = 90 * time.Second
	taskSilentExitLookback      = 24 * time.Hour
	taskSilentExitBatchSize     = 100
	taskSilentExitProgressRunes = 1400
	taskSilentExitTruncatedText = "\n……（内容已截断，请打开 Issue 查看完整评论）"
)

type taskSilentExitQueries interface {
	ListSilentExitMonitorWorkspaces(context.Context) ([]db.ListSilentExitMonitorWorkspacesRow, error)
	ListSilentExitCandidates(context.Context, db.ListSilentExitCandidatesParams) ([]db.ListSilentExitCandidatesRow, error)
	ListFailedWorkflowChecks(context.Context, db.ListFailedWorkflowChecksParams) ([]db.ListFailedWorkflowChecksRow, error)
}

type workflowCheckDispatcher interface {
	EnqueueWorkflowCheck(context.Context, db.ListSilentExitCandidatesRow) error
}

type taskSilentExitDelivery interface {
	Push(context.Context, lark.ProactivePushParams) (lark.ProactivePushResult, error)
}

type taskSilentExitMonitorSettings struct {
	Enabled         bool   `json:"enabled"`
	Timezone        string `json:"timezone"`
	StartTime       string `json:"start_time"`
	EndTime         string `json:"end_time"`
	IntervalMinutes int    `json:"interval_minutes"`
	EnabledAt       string `json:"enabled_at"`
}

type taskSilentExitWorkspaceSettings struct {
	Monitor taskSilentExitMonitorSettings `json:"task_silent_exit_monitor"`
}

type parsedTaskSilentExitSchedule struct {
	enabledAt       time.Time
	location        *time.Location
	startMinute     int
	endMinute       int
	intervalMinutes int
}

// TaskSilentExitMonitor detects completed issue tasks that were expected to
// close out but produced neither a successor task nor a machine-recognisable
// user-wait/final notification. It schedules one check by the original agent
// and alerts a human only when that check fails.
type TaskSilentExitMonitor struct {
	queries  taskSilentExitQueries
	delivery taskSilentExitDelivery
	checks   workflowCheckDispatcher
	appURL   string
	now      func() time.Time

	mu       sync.Mutex
	lastSlot map[string]string
}

func NewTaskSilentExitMonitor(queries *db.Queries, delivery *lark.DeliveryService, tasks *service.TaskService, appURL string) *TaskSilentExitMonitor {
	monitor := &TaskSilentExitMonitor{
		queries: queries, checks: tasks, appURL: strings.TrimRight(strings.TrimSpace(appURL), "/"), now: time.Now,
		lastSlot: make(map[string]string),
	}
	if delivery != nil {
		monitor.delivery = delivery
	}
	return monitor
}

func (m *TaskSilentExitMonitor) Run(ctx context.Context) {
	if m == nil || m.queries == nil || m.checks == nil {
		return
	}
	m.sweep(ctx)
	ticker := time.NewTicker(taskSilentExitTickInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.sweep(ctx)
		}
	}
}

func (m *TaskSilentExitMonitor) sweep(ctx context.Context) {
	now := m.now().UTC()
	workspaces, err := m.queries.ListSilentExitMonitorWorkspaces(ctx)
	if err != nil {
		slog.Warn("task silent-exit monitor: list workspaces failed", "error", err)
		return
	}
	for _, workspace := range workspaces {
		schedule, err := parseTaskSilentExitSchedule(workspace.Settings, now)
		if err != nil {
			slog.Warn("task silent-exit monitor: invalid workspace schedule",
				"workspace_id", util.UUIDToString(workspace.ID), "error", err)
			continue
		}
		slot, active := schedule.slot(now)
		if !active || !m.claimSlot(util.UUIDToString(workspace.ID), slot) {
			continue
		}
		m.sweepWorkspace(ctx, workspace.ID, schedule, now)
	}
}

func (m *TaskSilentExitMonitor) claimSlot(workspaceID, slot string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastSlot[workspaceID] == slot {
		return false
	}
	m.lastSlot[workspaceID] = slot
	return true
}

func (m *TaskSilentExitMonitor) sweepWorkspace(ctx context.Context, workspaceID pgtype.UUID, schedule parsedTaskSilentExitSchedule, now time.Time) {
	completedBefore := now.Add(-taskSilentExitGracePeriod)
	completedAfter := now.Add(-taskSilentExitLookback)
	if schedule.enabledAt.After(completedAfter) {
		completedAfter = schedule.enabledAt
	}
	if !completedAfter.Before(completedBefore) {
		return
	}
	candidates, err := m.queries.ListSilentExitCandidates(ctx, db.ListSilentExitCandidatesParams{
		WorkspaceID:     workspaceID,
		CompletedAfter:  pgtype.Timestamptz{Time: completedAfter, Valid: true},
		CompletedBefore: pgtype.Timestamptz{Time: completedBefore, Valid: true},
		CandidateLimit:  taskSilentExitBatchSize,
	})
	if err != nil {
		slog.Warn("task silent-exit monitor: list candidates failed",
			"workspace_id", util.UUIDToString(workspaceID), "error", err)
		return
	}
	for _, candidate := range candidates {
		// Recheck this issue immediately before enqueueing: a handoff or human-wait
		// notification may have arrived since the workspace scan.
		current, err := m.queries.ListSilentExitCandidates(ctx, db.ListSilentExitCandidatesParams{
			WorkspaceID: workspaceID, IssueID: candidate.IssueID,
			CompletedAfter:  pgtype.Timestamptz{Time: completedAfter, Valid: true},
			CompletedBefore: pgtype.Timestamptz{Time: completedBefore, Valid: true}, CandidateLimit: 1,
		})
		if err != nil {
			slog.Warn("task silent-exit monitor: recheck failed", "issue_id", util.UUIDToString(candidate.IssueID), "error", err)
			continue
		}
		if len(current) != 0 {
			if err := m.checks.EnqueueWorkflowCheck(ctx, current[0]); err != nil {
				slog.Warn("task silent-exit monitor: enqueue check failed", "task_id", util.UUIDToString(current[0].TaskID), "error", err)
			}
		}
	}
	if m.delivery == nil {
		return
	}
	failed, err := m.queries.ListFailedWorkflowChecks(ctx, db.ListFailedWorkflowChecksParams{
		WorkspaceID: workspaceID, CompletedAfter: pgtype.Timestamptz{Time: completedAfter, Valid: true},
		CompletedBefore: pgtype.Timestamptz{Time: completedBefore, Valid: true}, CandidateLimit: taskSilentExitBatchSize,
	})
	if err != nil {
		slog.Warn("task silent-exit monitor: list failed checks", "error", err)
		return
	}
	for _, f := range failed {
		m.notifyCandidate(ctx, db.ListSilentExitCandidatesRow{
			TaskID: f.TaskID, WorkspaceID: f.WorkspaceID, IssueID: f.IssueID, AgentID: f.AgentID,
			CompletedAt: f.CompletedAt, IssueStatus: f.IssueStatus, IssueTitle: f.IssueTitle,
			IssueNumber: f.IssueNumber, IssuePrefix: f.IssuePrefix, WorkspaceSlug: f.WorkspaceSlug,
			AgentName: f.AgentName, DetectionKind: "workflow_check_failed", LastProgress: f.LastProgress,
		}, schedule.location)
	}
}

func (m *TaskSilentExitMonitor) notifyCandidate(ctx context.Context, candidate db.ListSilentExitCandidatesRow, location *time.Location) {
	issueIdentifier := candidate.IssuePrefix + "-" + strconv.Itoa(int(candidate.IssueNumber))
	taskID := util.UUIDToString(candidate.TaskID)
	issueLabel := issueIdentifier
	if title := strings.TrimSpace(candidate.IssueTitle); title != "" {
		issueLabel += "｜" + escapeMarkdownLinkText(title)
	}
	issueReference := issueLabel
	if m.appURL != "" {
		issueReference = fmt.Sprintf("[%s](%s/%s/issues/%s)", issueLabel, m.appURL, candidate.WorkspaceSlug, util.UUIDToString(candidate.IssueID))
	}
	completedAt := candidate.CompletedAt.Time
	if location != nil {
		completedAt = completedAt.In(location)
	}
	progress := quoteMarkdown(silentExitProgress(util.InertMentions(candidate.LastProgress)))
	if note := silentExitProgressTiming(candidate.LastProgressAt, completedAt, location); note != "" {
		progress += "\n\n" + note
	}
	content := strings.Join([]string{
		"⚠️ 工作流核查执行失败，请关注",
		"",
		"📌【Issue】",
		issueReference,
		"",
		"👤【执行信息】",
		fmt.Sprintf("执行者：%s", candidate.AgentName),
		fmt.Sprintf("Task 完成时间：%s", completedAt.Format("2006-01-02 15:04")),
		fmt.Sprintf("Issue 状态：%s", candidate.IssueStatus),
		"",
		"📝【核查执行信息】",
		progress,
		"",
		"⚠️【检测结果】",
		silentExitDetectionResult(candidate.DetectionKind),
		"",
		"➡️【请人工处理】",
		fmt.Sprintf("请直接引用本消息回复。回复将写回上述 Issue 的原评论线程，并交给 %s 继续处理。", candidate.AgentName),
	}, "\n")
	_, err := m.delivery.Push(ctx, lark.ProactivePushParams{
		SystemNotification: true,
		WorkspaceID:        candidate.WorkspaceID,
		AgentID:            candidate.AgentID,
		IssueID:            candidate.IssueID,
		SourceTaskID:       candidate.TaskID,
		ParentCommentID:    candidate.ParentCommentID,
		Content:            content,
		IdempotencyKey:     "task-watchdog:silent-exit:" + taskID,
		ReplyPolicy:        "issue_route",
	})
	if err != nil {
		slog.Warn("task silent-exit monitor: Feishu alert failed",
			"workspace_id", util.UUIDToString(candidate.WorkspaceID),
			"issue_id", util.UUIDToString(candidate.IssueID),
			"task_id", util.UUIDToString(candidate.TaskID),
			"error", err)
	}
}

func silentExitDetectionResult(kind string) string {
	if kind == "workflow_check_failed" {
		return "原 Agent 的自动核查执行失败，未能确认通知与交接是否完整。请查看执行信息后决定如何继续。"
	}
	if kind == "user_reply" {
		return "Agent Task 已处理用户的飞书回复，但没有发现新的飞书回复或后续 Task，本次交互可能没有闭环。"
	}
	return "Task 已完成，但没有发现后续 Task、等待人工通知或最终完成通知，工作流可能停在了这里。"
}

func silentExitProgressTiming(commentAt pgtype.Timestamptz, completedAt time.Time, location *time.Location) string {
	if !commentAt.Valid || completedAt.IsZero() || !completedAt.After(commentAt.Time) {
		return ""
	}
	minutes := int(completedAt.Sub(commentAt.Time).Round(time.Minute) / time.Minute)
	if minutes < 1 {
		return ""
	}
	publishedAt := commentAt.Time
	if location != nil {
		publishedAt = publishedAt.In(location)
	}
	return fmt.Sprintf("该评论发布于 %s。Task 随后继续运行约 %s，并于 %s 完成，但没有再发布结果或后续交接。",
		publishedAt.Format("15:04"), formatSilentExitDuration(minutes), completedAt.Format("15:04"))
}

func formatSilentExitDuration(minutes int) string {
	if minutes < 60 {
		return fmt.Sprintf("%d 分钟", minutes)
	}
	hours, remainder := minutes/60, minutes%60
	if remainder == 0 {
		return fmt.Sprintf("%d 小时", hours)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", hours, remainder)
}

func silentExitProgress(content string) string {
	content = strings.TrimSpace(content)
	if content == "" {
		return "Agent 未留下可见评论。"
	}
	runes := []rune(content)
	if len(runes) <= taskSilentExitProgressRunes {
		return content
	}
	marker := []rune(taskSilentExitTruncatedText)
	return string(runes[:taskSilentExitProgressRunes-len(marker)]) + taskSilentExitTruncatedText
}

func quoteMarkdown(content string) string {
	lines := strings.Split(content, "\n")
	for index, line := range lines {
		if line == "" {
			lines[index] = ">"
		} else {
			lines[index] = "> " + line
		}
	}
	return strings.Join(lines, "\n")
}

func escapeMarkdownLinkText(content string) string {
	content = strings.ReplaceAll(content, "\\", "\\\\")
	content = strings.ReplaceAll(content, "[", "\\[")
	return strings.ReplaceAll(content, "]", "\\]")
}

func parseTaskSilentExitSchedule(raw []byte, now time.Time) (parsedTaskSilentExitSchedule, error) {
	var settings taskSilentExitWorkspaceSettings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return parsedTaskSilentExitSchedule{}, fmt.Errorf("decode settings: %w", err)
	}
	cfg := settings.Monitor
	if !cfg.Enabled {
		return parsedTaskSilentExitSchedule{}, fmt.Errorf("monitor is disabled")
	}
	location, err := time.LoadLocation(strings.TrimSpace(cfg.Timezone))
	if err != nil {
		return parsedTaskSilentExitSchedule{}, fmt.Errorf("invalid timezone: %w", err)
	}
	startMinute, err := parseClockMinute(cfg.StartTime)
	if err != nil {
		return parsedTaskSilentExitSchedule{}, fmt.Errorf("invalid start_time: %w", err)
	}
	endMinute, err := parseClockMinute(cfg.EndTime)
	if err != nil {
		return parsedTaskSilentExitSchedule{}, fmt.Errorf("invalid end_time: %w", err)
	}
	if cfg.IntervalMinutes < 1 || cfg.IntervalMinutes > 1440 {
		return parsedTaskSilentExitSchedule{}, fmt.Errorf("interval_minutes must be between 1 and 1440")
	}
	enabledAt, err := time.Parse(time.RFC3339, cfg.EnabledAt)
	if err != nil {
		// A manually-created legacy setting should not back-scan the entire
		// workspace. Restrict its first pass to one configured interval.
		enabledAt = now.Add(-time.Duration(cfg.IntervalMinutes) * time.Minute)
	}
	return parsedTaskSilentExitSchedule{
		enabledAt: enabledAt.UTC(), location: location,
		startMinute: startMinute, endMinute: endMinute,
		intervalMinutes: cfg.IntervalMinutes,
	}, nil
}

func parseClockMinute(value string) (int, error) {
	parsed, err := time.Parse("15:04", strings.TrimSpace(value))
	if err != nil {
		return 0, err
	}
	return parsed.Hour()*60 + parsed.Minute(), nil
}

func (s parsedTaskSilentExitSchedule) slot(now time.Time) (string, bool) {
	local := now.In(s.location)
	minute := local.Hour()*60 + local.Minute()
	var elapsed int
	switch {
	case s.startMinute == s.endMinute:
		elapsed = (minute - s.startMinute + 1440) % 1440
	case s.startMinute < s.endMinute:
		if minute < s.startMinute || minute >= s.endMinute {
			return "", false
		}
		elapsed = minute - s.startMinute
	default:
		if minute >= s.startMinute {
			elapsed = minute - s.startMinute
		} else if minute < s.endMinute {
			elapsed = 1440 - s.startMinute + minute
		} else {
			return "", false
		}
	}
	slotStart := local.Add(-time.Duration(elapsed%s.intervalMinutes) * time.Minute)
	return slotStart.Format("2006-01-02T15:04Z07:00"), true
}
