// Package queue defines the backend-agnostic background job queue interface
// and its database and Redis/Valkey adapters.
package queue

import (
	"context"
	"errors"
	"fmt"
	"time"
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

// Job represents a queued, running, completed, or failed background task.
type Job struct {
	ID          string
	TaskType    string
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
	RunAt       time.Time
	MaxAttempts int
}

// Handler executes a single claimed job.
type Handler func(ctx context.Context, job Job) error

// Queue is the backend-agnostic interface for enqueuing, consuming, and inspecting jobs.
type Queue interface {
	Enqueue(ctx context.Context, taskType string, payload []byte, opts EnqueueOptions) (string, error)
	Consume(ctx context.Context, handler Handler) error
	Get(ctx context.Context, jobID string) (Job, error)
	List(ctx context.Context, limit int) ([]Job, error)
	Close() error
}
