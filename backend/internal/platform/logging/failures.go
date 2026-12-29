package logging

import (
	"context"
	"log/slog"
	"maps"
	"sync"
)

// Failures logs recurring failures, keyed by what fails: every failure at
// WARN (or ERROR), so the administrator's notifications see how often it
// repeats, and the recovery of a failing key once, at INFO. It is safe for
// concurrent use.
type Failures[K comparable] struct {
	logger  *slog.Logger
	mu      sync.Mutex
	failing map[K]struct{}
}

// NewFailures returns Failures that log to logger.
func NewFailures[K comparable](logger *slog.Logger) *Failures[K] {
	return &Failures[K]{logger: logger, failing: map[K]struct{}{}}
}

// Warn logs a failure of key at WARN.
func (f *Failures[K]) Warn(ctx context.Context, key K, msg string, args ...any) {
	f.fail(ctx, slog.LevelWarn, key, msg, args)
}

// Error logs a failure of key at ERROR.
func (f *Failures[K]) Error(ctx context.Context, key K, msg string, args ...any) {
	f.fail(ctx, slog.LevelError, key, msg, args)
}

func (f *Failures[K]) fail(ctx context.Context, level slog.Level, key K, msg string, args []any) {
	f.Mark(key)
	f.logger.Log(ctx, level, msg, args...)
}

// Mark records a failure of key without logging and reports whether key
// starts failing, for callers that log only the first of its failures.
func (f *Failures[K]) Mark(key K) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, known := f.failing[key]
	f.failing[key] = struct{}{}
	return !known
}

// Recover forgets key and, when it was failing, logs msg at INFO.
func (f *Failures[K]) Recover(ctx context.Context, key K, msg string, args ...any) {
	if f.forget(key) {
		f.logger.InfoContext(ctx, msg, args...)
	}
}

// Forget forgets key without logging, such as when a success is not worth a
// record.
func (f *Failures[K]) Forget(key K) { f.forget(key) }

func (f *Failures[K]) forget(key K) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, known := f.failing[key]
	delete(f.failing, key)
	return known
}

// Retain forgets the failing keys keep rejects, such as those no longer in
// use.
func (f *Failures[K]) Retain(keep func(K) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps.DeleteFunc(f.failing, func(key K, _ struct{}) bool { return !keep(key) })
}

// Failure is Failures of a single operation.
type Failure struct {
	failures *Failures[struct{}]
}

// NewFailure returns a Failure that logs to logger.
func NewFailure(logger *slog.Logger) *Failure {
	return &Failure{failures: NewFailures[struct{}](logger)}
}

// Warn logs a failure at WARN.
func (f *Failure) Warn(ctx context.Context, msg string, args ...any) {
	f.failures.Warn(ctx, struct{}{}, msg, args...)
}

// Error logs a failure at ERROR.
func (f *Failure) Error(ctx context.Context, msg string, args ...any) {
	f.failures.Error(ctx, struct{}{}, msg, args...)
}

// Mark records a failure without logging and reports whether the operation
// starts failing, for callers that log only the first of its failures.
func (f *Failure) Mark() bool { return f.failures.Mark(struct{}{}) }

// Recover forgets the failure and, when the operation was failing, logs msg
// at INFO.
func (f *Failure) Recover(ctx context.Context, msg string, args ...any) {
	f.failures.Recover(ctx, struct{}{}, msg, args...)
}
