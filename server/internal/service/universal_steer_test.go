package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunCoalescedMergesShortBurstAndSharesResult(t *testing.T) {
	c := NewSteerCoalescer(60 * time.Millisecond)
	var calls atomic.Int32
	var merged atomic.Value
	run := func(_ context.Context, text string) (string, error) {
		calls.Add(1)
		merged.Store(text)
		return "result:" + text, nil
	}

	first := make(chan string, 1)
	go func() {
		res, err := RunCoalesced(c, context.Background(), "same-key", "first", run)
		if err != nil {
			first <- "err:" + err.Error()
			return
		}
		first <- res
	}()
	time.Sleep(10 * time.Millisecond)
	second := make(chan string, 1)
	go func() {
		res, err := RunCoalesced(c, context.Background(), "same-key", "second", run)
		if err != nil {
			second <- "err:" + err.Error()
			return
		}
		second <- res
	}()

	want := "result:first\nsecond"
	if got := <-first; got != want {
		t.Fatalf("first caller got %q, want %q", got, want)
	}
	if got := <-second; got != want {
		t.Fatalf("second caller got %q, want %q", got, want)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected one execution, got %d", got)
	}
	if got := merged.Load().(string); got != "first\nsecond" {
		t.Fatalf("unexpected merged text %q", got)
	}
}

func TestRunCoalescedExtendsWindowOnEveryMessage(t *testing.T) {
	c := NewSteerCoalescer(120 * time.Millisecond)
	var calls atomic.Int32
	var merged atomic.Value
	run := func(_ context.Context, text string) (string, error) {
		calls.Add(1)
		merged.Store(text)
		return "ok:" + text, nil
	}

	results := make(chan string, 3)
	send := func(text string) {
		res, err := RunCoalesced(c, context.Background(), "chain", text, run)
		if err != nil {
			results <- "err:" + err.Error()
			return
		}
		results <- res
	}
	go send("first")
	time.Sleep(80 * time.Millisecond)
	go send("second")
	time.Sleep(80 * time.Millisecond)
	go send("third")

	want := "ok:first\nsecond\nthird"
	for i := 0; i < 3; i++ {
		if got := <-results; got != want {
			t.Fatalf("caller %d got %q, want %q", i, got, want)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected one execution, got %d", got)
	}
	if got := merged.Load().(string); got != "first\nsecond\nthird" {
		t.Fatalf("unexpected merged text %q", got)
	}
}

func TestRunCoalescedSeparatesKeysAndPropagatesError(t *testing.T) {
	c := NewSteerCoalescer(20 * time.Millisecond)
	wantErr := errors.New("execute failed")
	var calls atomic.Int32
	exec := func(context.Context, string) (int, error) {
		calls.Add(1)
		return 0, wantErr
	}
	if _, err := RunCoalesced(c, context.Background(), "a", "one", exec); !errors.Is(err, wantErr) {
		t.Fatalf("expected execute error, got %v", err)
	}
	if _, err := RunCoalesced(c, context.Background(), "b", "two", func(context.Context, string) (int, error) {
		calls.Add(1)
		return 1, nil
	}); err != nil {
		t.Fatalf("second key failed: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected two executions, got %d", got)
	}
}
