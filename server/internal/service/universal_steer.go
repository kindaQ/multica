package service

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// DefaultSteerCoalescer merges short bursts from the same sender into one
// steering action so a couple of follow-up sentences do not trigger repeated
// cancel-and-restart cycles.
var DefaultSteerCoalescer = NewSteerCoalescer(2 * time.Second)

type steerWindow struct {
	done  chan struct{}
	texts []string
	err   error
}

// SteerCoalescer merges execution requests sharing a key within its window.
// The first caller waits for the window to close, executes once with the merged
// text, and every caller in that window receives the same result.
type SteerCoalescer struct {
	mu      sync.Mutex
	windows map[string]*steerWindow
	delay   time.Duration
}

func NewSteerCoalescer(delay time.Duration) *SteerCoalescer {
	return &SteerCoalescer{
		windows: make(map[string]*steerWindow),
		delay:   delay,
	}
}

func (c *SteerCoalescer) Run(ctx context.Context, key, text string, execute func(context.Context, string) error) error {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || c == nil {
		return execute(ctx, trimmed)
	}
	c.mu.Lock()
	window, ok := c.windows[key]
	if ok {
		window.texts = append(window.texts, trimmed)
		c.mu.Unlock()
		select {
		case <-window.done:
			return window.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	window = &steerWindow{done: make(chan struct{}), texts: []string{trimmed}}
	c.windows[key] = window
	c.mu.Unlock()

	timer := time.NewTimer(c.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		c.mu.Lock()
		if c.windows[key] == window {
			delete(c.windows, key)
		}
		c.mu.Unlock()
		window.err = ctx.Err()
		close(window.done)
		return ctx.Err()
	}

	c.mu.Lock()
	if c.windows[key] == window {
		delete(c.windows, key)
	}
	merged := strings.Join(window.texts, "\n")
	c.mu.Unlock()

	window.err = execute(ctx, merged)
	close(window.done)
	return window.err
}

// cancelRunningChatTasksForSteer stops in-flight chat turns inside the caller's
// transaction so a new message takes effect immediately on runtimes without
// native supplement capability. The caller must already hold the chat_session
// row lock before calling this.
func (s *TaskService) cancelRunningChatTasksForSteer(
	ctx context.Context,
	qtx *db.Queries,
	sessionID, agentID, actorID pgtype.UUID,
	actorType string,
) ([]db.AgentTaskQueue, error) {
	running, err := qtx.LockRunningChatTasksForSessionByAgent(ctx, db.LockRunningChatTasksForSessionByAgentParams{
		ChatSessionID: sessionID,
		AgentID:       agentID,
	})
	if err != nil {
		return nil, err
	}
	if len(running) == 0 {
		return nil, nil
	}
	cancelled := make([]db.AgentTaskQueue, 0, len(running))
	for _, task := range running {
		var row db.AgentTaskQueue
		if actorType == "member" && actorID.Valid {
			row, err = qtx.CancelAgentTaskByUser(ctx, db.CancelAgentTaskByUserParams{
				ID:              task.ID,
				CancelledByType: pgtype.Text{String: "member", Valid: true},
				CancelledByID:   actorID,
			})
		} else {
			row, err = qtx.CancelAgentTask(ctx, task.ID)
		}
		if err != nil {
			return nil, err
		}
		cancelled = append(cancelled, row)
	}
	if err := SettleTerminalTaskState(ctx, qtx, cancelled...); err != nil {
		return nil, err
	}
	return cancelled, nil
}
