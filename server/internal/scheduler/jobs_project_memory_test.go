package scheduler

import (
	"context"
	"testing"
	"time"
)

type idleMemoryScanner struct{ calls int }

func (s *idleMemoryScanner) ScanIdleMemories(context.Context) error { s.calls++; return nil }
func TestIdleMemoryScanSchedule(t *testing.T) {
	scanner := &idleMemoryScanner{}
	job := IdleMemoryScanJob(scanner)
	if job.Cadence != 10*time.Minute {
		t.Fatalf("cadence=%s", job.Cadence)
	}
	if _, err := job.Handler(context.Background(), HandlerInput{}); err != nil || scanner.calls != 1 {
		t.Fatalf("scan calls=%d err=%v", scanner.calls, err)
	}
}
