package scheduler

import (
	"context"
	"time"
)

type ProjectMemoryDispatcher interface{ TickProjectMemory(context.Context) error }

func ProjectMemoryJob(d ProjectMemoryDispatcher) JobSpec {
	return JobSpec{Name: "project_memory", Cadence: 30 * time.Second, CatchUpMode: CatchUpLatestOnly, CatchUpWindow: time.Hour, RunTimeout: 45 * time.Second, StaleTimeout: time.Minute, HeartbeatInterval: 10 * time.Second, AllowStaleReentry: true, MaxAttempts: 1, Scopes: StaticScopes(ScopeGlobal), Handler: func(ctx context.Context, _ HandlerInput) (HandlerResult, error) {
		return HandlerResult{}, d.TickProjectMemory(ctx)
	}}
}

// Automatic discovery runs independently from the responsive manual queue.
func IdleMemoryScanJob(d interface{ ScanIdleMemories(context.Context) error }) JobSpec {
	return JobSpec{Name: "memory_idle_scan", Cadence: 10 * time.Minute, CatchUpMode: CatchUpLatestOnly,
		CatchUpWindow: 24 * time.Hour, RunTimeout: 2 * time.Minute, StaleTimeout: 3 * time.Minute,
		HeartbeatInterval: 10 * time.Second, MaxAttempts: 1, Scopes: StaticScopes(ScopeGlobal),
		Handler: func(ctx context.Context, _ HandlerInput) (HandlerResult, error) {
			return HandlerResult{}, d.ScanIdleMemories(ctx)
		}}
}
