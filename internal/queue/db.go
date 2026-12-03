package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	baseBackoffDelay = 10 * time.Second
	maxBackoffDelay  = time.Hour
	finishTimeout    = 10 * time.Second
)

var _ Queue = (*DBQueue)(nil)

// DBQueue implements Queue on top of the jobs SQL table using FOR UPDATE SKIP LOCKED.
type DBQueue struct {
	db           *gorm.DB
	workerID     string
	concurrency  int
	pollInterval time.Duration
	logger       *slog.Logger
}

// NewDB constructs a database-backed Queue adapter.
func NewDB(db *gorm.DB, workerID string, concurrency int, pollInterval time.Duration, logger *slog.Logger) *DBQueue {
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &DBQueue{
		db:           db,
		workerID:     workerID,
		concurrency:  concurrency,
		pollInterval: pollInterval,
		logger:       logger,
	}
}

// Enqueue inserts a new pending job row into the jobs table.
func (q *DBQueue) Enqueue(ctx context.Context, taskType string, payload []byte, opts EnqueueOptions) (string, error) {
	if taskType == "" {
		return "", errors.New("queue: task type is required")
	}

	jobID, err := id.New()
	if err != nil {
		return "", fmt.Errorf("queue: generate job id: %w", err)
	}

	now := time.Now().UTC()
	runAt := now
	if !opts.RunAt.IsZero() {
		runAt = opts.RunAt.UTC()
	}

	maxAttempts := opts.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}

	if payload == nil {
		payload = []byte{}
	}

	row := model.Job{
		ID:          jobID,
		TaskType:    taskType,
		Payload:     payload,
		Status:      StatusPending,
		RunAt:       runAt,
		Attempts:    0,
		MaxAttempts: maxAttempts,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := q.db.WithContext(ctx).Create(&row).Error; err != nil {
		return "", fmt.Errorf("queue: insert job: %w", err)
	}

	q.logger.DebugContext(ctx, "enqueued job", "job_id", jobID, "task_type", taskType)
	return jobID, nil
}

// Consume polls the jobs table across concurrency workers until ctx is cancelled,
// then waits for all in-flight handlers to finish.
func (q *DBQueue) Consume(ctx context.Context, handler Handler) error {
	if handler == nil {
		return errors.New("queue: handler is required")
	}

	var wg sync.WaitGroup
	for range q.concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.workerLoop(ctx, handler)
		}()
	}

	wg.Wait()
	return nil
}

func (q *DBQueue) workerLoop(ctx context.Context, handler Handler) {
	for {
		if ctx.Err() != nil {
			return
		}

		job, claimed, err := q.claimNext(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			q.logger.ErrorContext(ctx, "claim job failed", "worker_id", q.workerID, "err", err)
			if !waitPoll(ctx, q.pollInterval) {
				return
			}
			continue
		}

		if !claimed {
			if !waitPoll(ctx, q.pollInterval) {
				return
			}
			continue
		}

		runErr := handler(ctx, job)
		q.finishJob(ctx, job, runErr)
	}
}

func (q *DBQueue) claimNext(ctx context.Context) (Job, bool, error) {
	var claimedJob Job
	var claimed bool

	err := q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		var row model.Job

		err := tx.
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ? AND run_at <= ?", StatusPending, now).
			Order("run_at ASC, id ASC").
			Limit(1).
			Take(&row).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return fmt.Errorf("queue: select pending job: %w", err)
		}

		row.Status = StatusRunning
		row.Attempts++
		row.LockedBy = q.workerID
		row.LockedAt = &now
		row.UpdatedAt = now

		if err := tx.Model(&model.Job{}).
			Where("id = ?", row.ID).
			Updates(map[string]any{
				"status":     row.Status,
				"attempts":   row.Attempts,
				"locked_by":  row.LockedBy,
				"locked_at":  row.LockedAt,
				"updated_at": row.UpdatedAt,
			}).Error; err != nil {
			return fmt.Errorf("queue: mark job running: %w", err)
		}

		claimedJob = jobFromModel(row)
		claimed = true
		return nil
	})
	if err != nil {
		return Job{}, false, err
	}

	return claimedJob, claimed, nil
}

func (q *DBQueue) finishJob(ctx context.Context, job Job, runErr error) {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()

	now := time.Now().UTC()

	if runErr == nil {
		if err := q.db.WithContext(finishCtx).
			Model(&model.Job{}).
			Where("id = ?", job.ID).
			Updates(map[string]any{
				"status":       StatusCompleted,
				"completed_at": &now,
				"locked_by":    "",
				"locked_at":    nil,
				"updated_at":   now,
			}).Error; err != nil {
			q.logger.ErrorContext(finishCtx, "mark job completed failed", "job_id", job.ID, "task_type", job.TaskType, "err", err)
		}
		return
	}

	if !errors.Is(runErr, ErrNoRetry) && job.Attempts < job.MaxAttempts {
		delay := backoffDelay(job.Attempts)
		nextRun := now.Add(delay)
		if err := q.db.WithContext(finishCtx).
			Model(&model.Job{}).
			Where("id = ?", job.ID).
			Updates(map[string]any{
				"status":     StatusPending,
				"run_at":     nextRun,
				"last_error": runErr.Error(),
				"locked_by":  "",
				"locked_at":  nil,
				"updated_at": now,
			}).Error; err != nil {
			q.logger.ErrorContext(finishCtx, "reschedule job failed", "job_id", job.ID, "task_type", job.TaskType, "err", err)
			return
		}
		q.logger.WarnContext(finishCtx, "job failed and rescheduled",
			"job_id", job.ID,
			"task_type", job.TaskType,
			"attempt", job.Attempts,
			"max_attempts", job.MaxAttempts,
			"next_run_at", nextRun,
			"error", runErr,
		)
		return
	}

	if err := q.db.WithContext(finishCtx).
		Model(&model.Job{}).
		Where("id = ?", job.ID).
		Updates(map[string]any{
			"status":     StatusFailed,
			"last_error": runErr.Error(),
			"locked_by":  "",
			"locked_at":  nil,
			"updated_at": now,
		}).Error; err != nil {
		q.logger.ErrorContext(finishCtx, "mark job failed error", "job_id", job.ID, "task_type", job.TaskType, "error", err)
		return
	}
	q.logger.ErrorContext(finishCtx, "job exhausted retries",
		"job_id", job.ID,
		"task_type", job.TaskType,
		"attempt", job.Attempts,
		"max_attempts", job.MaxAttempts,
		"error", runErr,
	)
}

// Get fetches a single job by its ID.
func (q *DBQueue) Get(ctx context.Context, jobID string) (Job, error) {
	var row model.Job
	err := q.db.WithContext(ctx).Where("id = ?", jobID).Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Job{}, ErrNotFound
		}
		return Job{}, fmt.Errorf("queue: get job: %w", err)
	}

	return jobFromModel(row), nil
}

// List returns the most recently created jobs up to limit.
func (q *DBQueue) List(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = defaultListLimit
	}

	var rows []model.Job
	if err := q.db.WithContext(ctx).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("queue: list jobs: %w", err)
	}

	jobs := make([]Job, 0, len(rows))
	for _, row := range rows {
		jobs = append(jobs, jobFromModel(row))
	}

	return jobs, nil
}

// Close satisfies Queue. The shared *gorm.DB lifecycle is managed by the caller.
func (q *DBQueue) Close() error {
	return nil
}

func backoffDelay(attempts int) time.Duration {
	if attempts <= 1 {
		return baseBackoffDelay
	}
	shift := attempts - 1
	if shift > 10 {
		return maxBackoffDelay
	}
	delay := baseBackoffDelay << shift
	if delay > maxBackoffDelay {
		return maxBackoffDelay
	}
	return delay
}

func waitPoll(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func jobFromModel(row model.Job) Job {
	return Job{
		ID:          row.ID,
		TaskType:    row.TaskType,
		Payload:     row.Payload,
		Status:      row.Status,
		Attempts:    row.Attempts,
		MaxAttempts: row.MaxAttempts,
		LastError:   row.LastError,
		RunAt:       row.RunAt.UTC(),
		CreatedAt:   row.CreatedAt.UTC(),
		UpdatedAt:   row.UpdatedAt.UTC(),
		CompletedAt: row.CompletedAt,
	}
}
