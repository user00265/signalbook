// Package queue defines the backend-agnostic background job queue interface
// and its database and Redis/Valkey adapters.
package queue

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Queue lane names ordered from highest to lowest scheduling priority.
const (
	QueueCritical = "critical"
	QueueDefault  = "default"
	QueueSync     = "sync"
	QueueMedia    = "media"
)

// Job status values shared by all queue adapters.
const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusCompleted = "completed"
	StatusFailed    = "failed"
)

const (
	defaultMaxAttempts  = 5
	defaultConcurrency  = 4
	defaultPollInterval = time.Second
	defaultListLimit    = 100
)

// Default retention bounds for queue garbage collection.
const (
	DefaultCompletedMaxAge   = 24 * time.Hour
	DefaultFailedMaxAge      = 90 * 24 * time.Hour
	DefaultMaxFailedPerQueue = 500
)

// ErrNotFound reports that a requested job does not exist.
var ErrNotFound = errors.New("job not found")

// ErrNoRetry marks a job failure as permanent so queue adapters do not retry it.
var ErrNoRetry = errors.New("queue: permanent failure (do not retry)")

// NoRetry wraps err with ErrNoRetry so queue adapters mark the job failed
// immediately instead of scheduling retries.
func NoRetry(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrNoRetry) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrNoRetry, err)
}

// QueueForTaskType returns the default queue lane for a task type.
func QueueForTaskType(taskType string) string {
	switch taskType {
	case "sync.scheduled_dispatch", "sync.realtime_qso", "sync.update_qso", "sync.delete_qso":
		return QueueCritical
	case "eqsl.fetch_image":
		return QueueMedia
	}
	if strings.HasPrefix(taskType, "sync.") || strings.HasPrefix(taskType, "lotw.") {
		return QueueSync
	}
	return QueueDefault
}

// DeferError signals that a job should be re-queued after Delay without
// consuming a retry attempt.
type DeferError struct {
	Delay time.Duration
	Err   error
}

func (e *DeferError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return fmt.Sprintf("queue: defer for %s: %v", e.Delay, e.Err)
	}
	return fmt.Sprintf("queue: defer for %s", e.Delay)
}

func (e *DeferError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Defer wraps err in a DeferError so queue adapters reschedule the job after
// delay without consuming a retry attempt.
func Defer(delay time.Duration, err error) error {
	if delay <= 0 {
		delay = time.Second
	}
	return &DeferError{Delay: delay, Err: err}
}

// AsDefer reports whether err contains a DeferError and returns its delay.
func AsDefer(err error) (time.Duration, bool) {
	var de *DeferError
	if !errors.As(err, &de) || de == nil {
		return 0, false
	}
	delay := de.Delay
	if delay <= 0 {
		delay = time.Second
	}
	return delay, true
}

// Job represents a queued, running, completed, or failed background task.
type Job struct {
	ID          string
	TaskType    string
	Queue       string
	Payload     []byte
	Status      string
	Attempts    int
	MaxAttempts int
	LastError   string
	RunAt       time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	CompletedAt *time.Time
}

// EnqueueOptions configures scheduling and retry limits for a newly enqueued job.
type EnqueueOptions struct {
	Queue       string
	RunAt       time.Time
	MaxAttempts int
}

// PruneOptions configures retention bounds for queue garbage collection.
type PruneOptions struct {
	CompletedMaxAge   time.Duration
	FailedMaxAge      time.Duration
	MaxFailedPerQueue int
}

// PruneResult reports how many old or excess jobs were removed by Prune.
type PruneResult struct {
	CompletedDeleted int64
	FailedDeleted    int64
}

// DefaultPruneOptions returns the default retention bounds for queue garbage collection.
func DefaultPruneOptions() PruneOptions {
	return PruneOptions{
		CompletedMaxAge:   DefaultCompletedMaxAge,
		FailedMaxAge:      DefaultFailedMaxAge,
		MaxFailedPerQueue: DefaultMaxFailedPerQueue,
	}
}

func normalizePruneOptions(opts PruneOptions) PruneOptions {
	defaults := DefaultPruneOptions()
	if opts.CompletedMaxAge <= 0 {
		opts.CompletedMaxAge = defaults.CompletedMaxAge
	}
	if opts.FailedMaxAge <= 0 {
		opts.FailedMaxAge = defaults.FailedMaxAge
	}
	if opts.MaxFailedPerQueue <= 0 {
		opts.MaxFailedPerQueue = defaults.MaxFailedPerQueue
	}
	return opts
}

// Handler executes a single claimed job.
type Handler func(ctx context.Context, job Job) error

// Queue is the backend-agnostic interface for enqueuing, consuming, and inspecting jobs.
type Queue interface {
	Enqueue(ctx context.Context, taskType string, payload []byte, opts EnqueueOptions) (string, error)
	Consume(ctx context.Context, handler Handler) error
	Get(ctx context.Context, jobID string) (Job, error)
	List(ctx context.Context, limit int) ([]Job, error)
	Prune(ctx context.Context, opts PruneOptions) (PruneResult, error)
	Close() error
}
