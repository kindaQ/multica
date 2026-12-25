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

type steerWindow[T any] struct {
	done   chan struct{}
	texts  []string
	result T
	err    error
}

// SteerCoalescer merges execution requests sharing a key within its window.
// All callers in the same window receive the same result and error.
type SteerCoalescer struct {
	mu      sync.Mutex
	windows map[string]any
	delay   time.Duration
}

func NewSteerCoalescer(delay time.Duration) *SteerCoalescer {
	return &SteerCoalescer{
		windows: make(map[string]any),
		delay:   delay,
	}
}

// RunCoalesced executes once per key per window, with the texts of all callers
// joined by newlines. Every caller gets the same typed result.
func RunCoalesced[T any](c *SteerCoalescer, ctx context.Context, key, text string, execute func(context.Context, string) (T, error)) (T, error) {
	var zero T
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || c == nil {
		return execute(ctx, trimmed)
	}
	c.mu.Lock()
	existing, ok := c.windows[key]
	if ok {
		window := existing.(*steerWindow[T])
		window.texts = append(window.texts, trimmed)
		c.mu.Unlock()
		select {
		case <-window.done:
			return window.result, window.err
		case <-ctx.Done():
			return zero, ctx.Err()
		}
	}
	window := &steerWindow[T]{done: make(chan struct{}), texts: []string{trimmed}}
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
		return zero, ctx.Err()
	}

	c.mu.Lock()
	if c.windows[key] == window {
		delete(c.windows, key)
	}
	merged := strings.Join(window.texts, "\n")
	c.mu.Unlock()

	window.result, window.err = execute(ctx, merged)
	close(window.done)
	return window.result, window.err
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
