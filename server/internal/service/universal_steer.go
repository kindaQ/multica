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
	done     chan struct{}
	extend   chan struct{}
	deadline time.Time
	texts    []string
	result   T
	err      error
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

// RunCoalesced executes once per key after the key goes quiet for c.delay.
// Every arriving message pushes the quiet deadline forward, so a chain of
// messages less than c.delay apart merges into a single execution. All callers
// in that chain receive the same typed result.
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
		window.deadline = time.Now().Add(c.delay)
		c.mu.Unlock()
		select {
		case window.extend <- struct{}{}:
		default:
		}
		select {
		case <-window.done:
			return window.result, window.err
		case <-ctx.Done():
			return zero, ctx.Err()
		}
	}
	window := &steerWindow[T]{
		done:     make(chan struct{}),
		extend:   make(chan struct{}, 1),
		deadline: time.Now().Add(c.delay),
		texts:    []string{trimmed},
	}
	c.windows[key] = window
	c.mu.Unlock()

	for {
		c.mu.Lock()
		remaining := time.Until(window.deadline)
		c.mu.Unlock()
		if remaining <= 0 {
			break
		}
		timer := time.NewTimer(remaining)
		select {
		case <-timer.C:
			// Recheck the deadline: another caller may have extended it
			// while this timer was firing.
		case <-window.extend:
			timer.Stop()
		case <-ctx.Done():
			timer.Stop()
			c.mu.Lock()
			if c.windows[key] == window {
				delete(c.windows, key)
			}
			c.mu.Unlock()
			window.err = ctx.Err()
			close(window.done)
			return zero, ctx.Err()
		}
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
