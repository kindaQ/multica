package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestSteerCoalescerMergesShortBurst(t *testing.T) {
	c := NewSteerCoalescer(60 * time.Millisecond)
	var calls atomic.Int32
	var merged atomic.Value
	run := func(_ context.Context, text string) error {
		calls.Add(1)
		merged.Store(text)
		return nil
	}

	first := make(chan error, 1)
	go func() { first <- c.Run(context.Background(), "same-key", "first", run) }()
	time.Sleep(10 * time.Millisecond)
	second := make(chan error, 1)
	go func() { second <- c.Run(context.Background(), "same-key", "second", run) }()

	if err := <-first; err != nil {
		t.Fatalf("first run failed: %v", err)
	}
	if err := <-second; err != nil {
		t.Fatalf("second run failed: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected one execution, got %d", got)
	}
	if got := merged.Load().(string); got != "first\nsecond" {
		t.Fatalf("unexpected merged text %q", got)
	}
}

func TestSteerCoalescerSeparatesKeysAndPropagatesError(t *testing.T) {
	c := NewSteerCoalescer(20 * time.Millisecond)
	wantErr := errors.New("execute failed")
	var calls atomic.Int32
	exec := func(context.Context, string) error {
		calls.Add(1)
		return wantErr
	}
	if err := c.Run(context.Background(), "a", "one", exec); !errors.Is(err, wantErr) {
		t.Fatalf("expected execute error, got %v", err)
	}
	if err := c.Run(context.Background(), "b", "two", func(context.Context, string) error {
		calls.Add(1)
		return nil
	}); err != nil {
		t.Fatalf("second key failed: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected two executions, got %d", got)
	}
}
