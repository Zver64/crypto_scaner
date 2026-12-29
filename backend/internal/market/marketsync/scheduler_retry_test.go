package marketsync

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"crypto-scanner/internal/market"
)

func TestRetryDelayUsesBoundedExponentialBackoff(t *testing.T) {
	for _, test := range []struct {
		attempt uint
		want    time.Duration
	}{
		{attempt: 0, want: time.Minute},
		{attempt: 1, want: 2 * time.Minute},
		{attempt: 4, want: 15 * time.Minute},
		{attempt: 100, want: 15 * time.Minute},
	} {
		if got := retryDelay(time.Minute, test.attempt); got != test.want {
			t.Errorf("retryDelay(_, %d) = %s, want %s", test.attempt, got, test.want)
		}
	}
}

func TestSchedulerRetriesFailedStartupProfile(t *testing.T) {
	runner := &failOnceRunner{succeeded: make(chan struct{})}
	scheduler := NewScheduler(map[market.CandleInterval]Runner{market.IntervalDay: runner}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	scheduler.retryDelay = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- scheduler.Run(ctx) }()

	select {
	case <-runner.succeeded:
	case <-time.After(time.Second):
		t.Fatal("failed startup synchronization was not retried")
	}
	cancel()
	if err := <-result; err != nil {
		t.Fatalf("Scheduler.Run() error = %v", err)
	}
	if got := runner.callCount(); got != 2 {
		t.Fatalf("Sync() calls = %d, want 2", got)
	}
}

// Instruments that keep failing are retried a few times and then reported as
// an urgent error.
func TestSchedulerReportsInstrumentsThatKeepFailing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		scheduler := NewScheduler(map[market.CandleInterval]Runner{market.IntervalDay: partialRunner{}}, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() { result <- scheduler.Run(ctx) }()
		time.Sleep(time.Hour)
		cancel()
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if output := logs.String(); strings.Count(output, "\n") != 1 || !strings.Contains(output, "level=ERROR") || !strings.Contains(output, "urgent=true") {
			t.Fatalf("logged %q, want one urgent error after the last retry", output)
		}
	})
}

// Failed runs, such as during an exchange outage, do not use up the retries of
// the instruments that fail after it.
func TestSchedulerRetriesInstrumentsAfterAnOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs bytes.Buffer
		runner := &outageRunner{outage: maxInstrumentRetries + 1}
		scheduler := NewScheduler(map[market.CandleInterval]Runner{market.IntervalDay: runner}, slog.New(slog.NewTextHandler(&logs, nil)))
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() { result <- scheduler.Run(ctx) }()
		time.Sleep(2 * time.Hour)
		cancel()
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if want := runner.outage + 1 + maxInstrumentRetries; runner.calls != want || strings.Count(logs.String(), "urgent=true") != 1 {
			t.Fatalf("synchronized %d times, want %d and one urgent error; logged %q", runner.calls, want, logs.String())
		}
	})
}

// outageRunner fails its first outage runs whole and then always some
// instruments.
type outageRunner struct {
	noBackfill
	outage, calls int
}

func (runner *outageRunner) Sync(context.Context) error {
	if runner.calls++; runner.calls <= runner.outage {
		return errors.New("exchange unavailable")
	}
	return ErrInstrumentsFailed
}

// partialRunner always fails to synchronize some instruments.
type partialRunner struct{ noBackfill }

func (partialRunner) Sync(context.Context) error { return ErrInstrumentsFailed }

// noBackfill leaves no older history to load.
type noBackfill struct{}

func (noBackfill) Backfill(context.Context) (bool, error) { return false, nil }

type failOnceRunner struct {
	noBackfill
	mu        sync.Mutex
	calls     int
	succeeded chan struct{}
}

func (runner *failOnceRunner) Sync(context.Context) error {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	runner.calls++
	if runner.calls == 1 {
		return errors.New("temporary failure")
	}
	if runner.calls == 2 {
		close(runner.succeeded)
	}
	return nil
}

func (runner *failOnceRunner) callCount() int {
	runner.mu.Lock()
	defer runner.mu.Unlock()
	return runner.calls
}
