package marketsync

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"crypto-scanner/internal/market"
	"crypto-scanner/internal/platform/backoff"
	"crypto-scanner/internal/platform/logging"
)

// Runner is the synchronization operation scheduled at process and time boundaries.
type Runner interface {
	Sync(context.Context) error
	// Backfill loads a part of the older history the last Sync found missing,
	// with at most one exchange request, and reports whether more is left.
	Backfill(context.Context) (more bool, err error)
}

// Scheduler runs startup catch-up and interval-boundary synchronization through
// one shared worker so profiles never overlap inside a process. The worker
// backfills older history only while no synchronization waits, one exchange
// request at a time.
type Scheduler struct {
	profiles   map[market.CandleInterval]Runner
	logger     *slog.Logger
	retryDelay time.Duration
}

type scheduledJob struct {
	profile string
	runner  Runner
	// failedRuns counts the runs in a row that failed whole before this one,
	// and instrumentRetries the retries of failed instruments since the
	// scheduled run; an outage does not use up the latter.
	failedRuns, instrumentRetries uint
}

type jobQueue struct {
	jobs       chan scheduledJob
	mu         sync.Mutex
	pending    map[string]bool
	generation map[string]uint64
}

func newJobQueue() *jobQueue {
	return &jobQueue{
		jobs:    make(chan scheduledJob, len(market.CandleIntervals())),
		pending: make(map[string]bool), generation: make(map[string]uint64),
	}
}

func (queue *jobQueue) enqueue(profile string, runner Runner) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	if queue.pending[profile] {
		return
	}
	queue.pending[profile] = true
	queue.jobs <- scheduledJob{profile: profile, runner: runner}
}

func (queue *jobQueue) complete(profile string) uint64 {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	delete(queue.pending, profile)
	queue.generation[profile]++
	return queue.generation[profile]
}

func (queue *jobQueue) enqueueRetry(job scheduledJob, generation uint64) {
	queue.mu.Lock()
	defer queue.mu.Unlock()
	if queue.generation[job.profile] != generation || queue.pending[job.profile] {
		return
	}
	queue.pending[job.profile] = true
	queue.jobs <- job
}

// NewScheduler schedules every supplied supported interval. The logger must be
// non-nil.
func NewScheduler(profiles map[market.CandleInterval]Runner, logger *slog.Logger) *Scheduler {
	owned := make(map[market.CandleInterval]Runner, len(profiles))
	for _, interval := range market.CandleIntervals() {
		if profiles[interval] != nil {
			owned[interval] = profiles[interval]
		}
	}
	return &Scheduler{profiles: owned, logger: logger, retryDelay: time.Minute}
}

const (
	scheduleDelay = 5 * time.Second
	maxRetryDelay = 15 * time.Minute
	// maxInstrumentRetries bounds the retries of a run's failed instruments.
	maxInstrumentRetries = 4
)

func retryDelay(base time.Duration, attempt uint) time.Duration {
	return backoff.Exponential(base, maxRetryDelay, int(attempt))
}

// NextRun returns the next scheduled synchronization time for interval.
func NextRun(interval market.CandleInterval, now time.Time) time.Time {
	open := interval.OpenTime(now)
	candidate := open.Add(scheduleDelay)
	if candidate.After(now.UTC()) {
		return candidate
	}
	return interval.NextOpenTime(open).Add(scheduleDelay)
}

// Run starts catch-up work without blocking startup, schedules UTC-boundary
// work, and waits for its worker and timer goroutine during cancellation.
func (scheduler *Scheduler) Run(ctx context.Context) error {
	queue := newJobQueue()
	var runs sync.WaitGroup
	// The daily profile catches up first; the others follow in interval order.
	startupOrder := append([]market.CandleInterval{market.IntervalDay}, slices.DeleteFunc(market.CandleIntervals(), func(interval market.CandleInterval) bool { return interval == market.IntervalDay })...)
	worker := &worker{scheduler: scheduler, queue: queue, order: startupOrder, backfills: map[market.CandleInterval]finishedRun{}}
	runs.Go(func() { worker.run(ctx) })
	for _, interval := range startupOrder {
		scheduler.enqueue(queue, interval)
	}
	runs.Go(func() { scheduler.enqueueDue(ctx, queue) })

	<-ctx.Done()
	runs.Wait()
	return nil
}

// enqueueDue enqueues the profiles at their interval boundaries until ctx is
// done. Profiles due at the same boundary are enqueued in interval order, the
// hourly one first: strategy messages of the longer intervals take their price
// range from the latest hourly candles, which must be loaded by then.
func (scheduler *Scheduler) enqueueDue(ctx context.Context, queue *jobQueue) {
	from := time.Now()
	for {
		var next time.Time
		for interval := range scheduler.profiles {
			if run := NextRun(interval, from); next.IsZero() || run.Before(next) {
				next = run
			}
		}
		if next.IsZero() || backoff.Sleep(ctx, time.Until(next)) != nil {
			return
		}
		now := time.Now()
		for _, interval := range market.CandleIntervals() {
			if !NextRun(interval, from).After(now) {
				scheduler.enqueue(queue, interval)
			}
		}
		from = now
	}
}

// enqueue queues a synchronization of interval if it is scheduled.
func (scheduler *Scheduler) enqueue(queue *jobQueue, interval market.CandleInterval) {
	if runner := scheduler.profiles[interval]; runner != nil {
		queue.enqueue(string(interval), runner)
	}
}

// worker runs the queued synchronizations one at a time and, while none
// waits, the backfills they leave.
type worker struct {
	scheduler *Scheduler
	queue     *jobQueue
	// order is the order in which profiles are backfilled.
	order []market.CandleInterval
	// backfills are the last runs of the profiles that may have older history
	// left to load.
	backfills map[market.CandleInterval]finishedRun
	retries   sync.WaitGroup
}

// finishedRun is a finished synchronization; generation is that of its
// profile after it, so its retry is dropped once another run finished.
type finishedRun struct {
	job        scheduledJob
	generation uint64
}

func (worker *worker) run(ctx context.Context) {
	defer worker.retries.Wait()
	for ctx.Err() == nil {
		select {
		case job := <-worker.queue.jobs:
			worker.sync(ctx, job)
			continue
		default:
		}
		if worker.backfill(ctx) {
			continue
		}
		select {
		case <-ctx.Done():
		case job := <-worker.queue.jobs:
			worker.sync(ctx, job)
		}
	}
}

func (worker *worker) sync(ctx context.Context, job scheduledJob) {
	if ctx.Err() != nil {
		return
	}
	err := job.runner.Sync(ctx)
	run := finishedRun{job: job, generation: worker.queue.complete(job.profile)}
	worker.backfills[market.CandleInterval(job.profile)] = run
	worker.retry(ctx, run, "scheduled_sync", err)
}

// backfill makes one step of the first backfill in order and reports false
// when there is none.
func (worker *worker) backfill(ctx context.Context) bool {
	for _, interval := range worker.order {
		run, found := worker.backfills[interval]
		if !found {
			continue
		}
		more, err := run.job.runner.Backfill(ctx)
		if !more {
			delete(worker.backfills, interval)
		}
		worker.retry(ctx, run, "backfill", err)
		return true
	}
	return false
}

// retry logs the failure err of operation, a part of run, and synchronizes
// the profile again after a delay.
func (worker *worker) retry(ctx context.Context, run finishedRun, operation string, err error) {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, ErrSyncInProgress) {
		return
	}
	logger, job := worker.scheduler.logger, run.job
	var delay time.Duration
	if errors.Is(err, ErrInstrumentsFailed) {
		// The profile succeeded; only its failed instruments are retried,
		// a few times before the next scheduled run takes over.
		if job.instrumentRetries >= maxInstrumentRetries {
			logger.ErrorContext(ctx, "market synchronization instruments still failing", "module", "market_sync", "operation", operation, "profile", job.profile, "outcome", "partial", "error", err, logging.Urgent)
			return
		}
		delay = retryDelay(worker.scheduler.retryDelay, job.instrumentRetries)
		job.instrumentRetries++
		job.failedRuns = 0
		logger.InfoContext(ctx, "market synchronization instruments failed", "module", "market_sync", "operation", operation, "profile", job.profile, "outcome", "partial", "retry_after", delay, "error", err)
	} else {
		delay = retryDelay(worker.scheduler.retryDelay, job.failedRuns)
		job.failedRuns++
		logger.ErrorContext(ctx, "scheduled market synchronization failed", "module", "market_sync", "operation", operation, "profile", job.profile, "outcome", "failure", "retry_after", delay, "error", err)
	}
	worker.retries.Go(func() {
		if backoff.Sleep(ctx, delay) == nil {
			worker.queue.enqueueRetry(job, run.generation)
		}
	})
}
