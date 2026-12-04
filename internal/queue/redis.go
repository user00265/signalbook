package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/hibiken/asynq"

	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/logx"
)

const defaultCompletedRetain = 24 * time.Hour

var (
	allRedisQueues    = []string{QueueCritical, QueueDefault, QueueSync, QueueMedia}
	redisQueueWeights = map[string]int{
		QueueCritical: 6,
		QueueDefault:  4,
		QueueSync:     3,
		QueueMedia:    1,
	}
)

var _ Queue = (*RedisQueue)(nil)

// RedisQueue implements Queue using asynq backed by Redis/Valkey.
type RedisQueue struct {
	redisOpt    asynq.RedisClientOpt
	concurrency int
	logger      *slog.Logger
	client      *asynq.Client
	inspector   *asynq.Inspector
}

// NewRedis constructs a Redis/Valkey-backed Queue adapter using asynq.
func NewRedis(redisOpt asynq.RedisClientOpt, concurrency int, logger *slog.Logger) *RedisQueue {
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &RedisQueue{
		redisOpt:    redisOpt,
		concurrency: concurrency,
		logger:      logger,
		client:      asynq.NewClient(redisOpt),
		inspector:   asynq.NewInspector(redisOpt),
	}
}

// Enqueue submits a new task to asynq with a UUIDv7 task ID.
func (q *RedisQueue) Enqueue(ctx context.Context, taskType string, payload []byte, opts EnqueueOptions) (string, error) {
	if taskType == "" {
		return "", errors.New("queue: task type is required")
	}

	jobID, err := id.New()
	if err != nil {
		return "", fmt.Errorf("queue: generate job id: %w", err)
	}

	maxAttempts := opts.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}

	queueName := strings.TrimSpace(opts.Queue)
	if queueName == "" {
		queueName = QueueForTaskType(taskType)
	}

	taskOpts := []asynq.Option{
		asynq.TaskID(jobID),
		asynq.MaxRetry(max(0, maxAttempts-1)),
		asynq.Queue(queueName),
		asynq.Retention(defaultCompletedRetain),
	}
	if !opts.RunAt.IsZero() && opts.RunAt.UTC().After(time.Now().UTC()) {
		taskOpts = append(taskOpts, asynq.ProcessAt(opts.RunAt.UTC()))
	}

	task := asynq.NewTask(taskType, payload)
	info, err := q.client.EnqueueContext(ctx, task, taskOpts...)
	if err != nil {
		return "", fmt.Errorf("queue: enqueue asynq task: %w", err)
	}

	q.logger.DebugContext(ctx, "enqueued job", "job_id", info.ID, "task_type", taskType, "queue", queueName)
	return info.ID, nil
}

// Consume starts an asynq server forwarding all tasks to handler until ctx is cancelled,
// then stops pulling new tasks and shuts down gracefully.
func (q *RedisQueue) Consume(ctx context.Context, handler Handler) error {
	if handler == nil {
		return errors.New("queue: handler is required")
	}

	srv := asynq.NewServer(q.redisOpt, asynq.Config{
		Concurrency: q.concurrency,
		Queues:      redisQueueWeights,
		Logger:      &asynqLogger{logger: q.logger.With("component", "asynq")},
		LogLevel:    asynq.DebugLevel,
	})

	h := asynq.HandlerFunc(func(taskCtx context.Context, task *asynq.Task) error {
		taskID, _ := asynq.GetTaskID(taskCtx)
		retried, _ := asynq.GetRetryCount(taskCtx)
		maxRetry, _ := asynq.GetMaxRetry(taskCtx)
		queueName, ok := asynq.GetQueueName(taskCtx)
		if !ok || queueName == "" {
			queueName = QueueForTaskType(task.Type())
		}

		job := Job{
			ID:          taskID,
			TaskType:    task.Type(),
			Queue:       queueName,
			Payload:     task.Payload(),
			Status:      StatusRunning,
			Attempts:    retried + 1,
			MaxAttempts: maxRetry + 1,
		}
		err := handler(taskCtx, job)
		if err != nil {
			if delay, ok := AsDefer(err); ok {
				newID, idErr := id.New()
				if idErr != nil {
					q.logger.ErrorContext(taskCtx, "generate deferred job id failed",
						"job_id", job.ID,
						"task_type", job.TaskType,
						"queue", job.Queue,
						"error", idErr,
					)
					return err
				}
				if _, enqErr := q.client.EnqueueContext(
					context.WithoutCancel(taskCtx),
					asynq.NewTask(task.Type(), task.Payload()),
					asynq.TaskID(newID),
					asynq.Queue(job.Queue),
					asynq.MaxRetry(maxRetry),
					asynq.ProcessIn(delay),
					asynq.Retention(defaultCompletedRetain),
				); enqErr != nil {
					q.logger.ErrorContext(taskCtx, "re-enqueue deferred job failed",
						"job_id", job.ID,
						"task_type", job.TaskType,
						"queue", job.Queue,
						"delay", delay,
						"error", enqErr,
					)
					return err
				}
				q.logger.DebugContext(taskCtx, "job deferred",
					"job_id", job.ID,
					"new_job_id", newID,
					"task_type", job.TaskType,
					"queue", job.Queue,
					"delay", delay,
					"error", err,
				)
				return nil
			}
			if errors.Is(err, ErrNoRetry) {
				q.logger.ErrorContext(taskCtx, "job failed permanently",
					"job_id", job.ID,
					"task_type", job.TaskType,
					"attempt", job.Attempts,
					"max_attempts", job.MaxAttempts,
					"error", err,
				)
				return fmt.Errorf("%w: %w", err, asynq.SkipRetry)
			}
			if retried < maxRetry {
				q.logger.WarnContext(taskCtx, "job failed and will retry",
					"job_id", job.ID,
					"task_type", job.TaskType,
					"attempt", job.Attempts,
					"max_attempts", job.MaxAttempts,
					"error", err,
				)
			} else {
				q.logger.ErrorContext(taskCtx, "job exhausted retries",
					"job_id", job.ID,
					"task_type", job.TaskType,
					"attempt", job.Attempts,
					"max_attempts", job.MaxAttempts,
					"error", err,
				)
			}
		}
		return err
	})

	if err := srv.Start(h); err != nil {
		return fmt.Errorf("queue: start asynq server: %w", err)
	}

	<-ctx.Done()
	q.logger.InfoContext(ctx, "stopping asynq consumer")
	srv.Stop()
	srv.Shutdown()
	return nil
}

// Get retrieves a single task across all asynq queue lanes by ID.
func (q *RedisQueue) Get(ctx context.Context, jobID string) (Job, error) {
	if err := ctx.Err(); err != nil {
		return Job{}, err
	}

	for _, queueName := range allRedisQueues {
		info, err := q.inspector.GetTaskInfo(queueName, jobID)
		if err == nil {
			return jobFromTaskInfo(info), nil
		}
		if errors.Is(err, asynq.ErrTaskNotFound) || errors.Is(err, asynq.ErrQueueNotFound) {
			continue
		}
		return Job{}, fmt.Errorf("queue: get asynq task: %w", err)
	}

	return Job{}, ErrNotFound
}

// List collects tasks across asynq states from all queue lanes up to limit.
func (q *RedisQueue) List(ctx context.Context, limit int) ([]Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = defaultListLimit
	}

	listFns := []func(string, ...asynq.ListOption) ([]*asynq.TaskInfo, error){
		q.inspector.ListActiveTasks,
		q.inspector.ListPendingTasks,
		q.inspector.ListScheduledTasks,
		q.inspector.ListRetryTasks,
		q.inspector.ListArchivedTasks,
		q.inspector.ListCompletedTasks,
	}

	jobs := make([]Job, 0, limit)
	for _, queueName := range allRedisQueues {
		for _, fn := range listFns {
			infos, err := fn(queueName, asynq.PageSize(limit), asynq.Page(1))
			if err != nil {
				if errors.Is(err, asynq.ErrQueueNotFound) {
					break
				}
				return nil, fmt.Errorf("queue: list asynq tasks: %w", err)
			}

			for _, info := range infos {
				jobs = append(jobs, jobFromTaskInfo(info))
			}
		}
	}

	sort.Slice(jobs, func(i, j int) bool {
		if !jobs[i].CreatedAt.Equal(jobs[j].CreatedAt) {
			return jobs[i].CreatedAt.After(jobs[j].CreatedAt)
		}
		return jobs[i].ID > jobs[j].ID
	})

	if len(jobs) > limit {
		jobs = jobs[:limit]
	}

	return jobs, nil
}

// Prune trims archived tasks beyond opts.MaxFailedPerQueue in each asynq lane.
// Completed tasks in asynq expire automatically via asynq.Retention.
func (q *RedisQueue) Prune(ctx context.Context, opts PruneOptions) (PruneResult, error) {
	opts = normalizePruneOptions(opts)
	var res PruneResult

	for _, qName := range allRedisQueues {
		if err := ctx.Err(); err != nil {
			return res, err
		}

		info, err := q.inspector.GetQueueInfo(qName)
		if err != nil {
			if errors.Is(err, asynq.ErrQueueNotFound) {
				continue
			}
			return res, fmt.Errorf("queue: inspect asynq queue %s: %w", qName, err)
		}

		if info.Archived <= opts.MaxFailedPerQueue {
			continue
		}

		excess := info.Archived - opts.MaxFailedPerQueue
		tasks, err := q.inspector.ListArchivedTasks(qName, asynq.PageSize(excess), asynq.Page(1))
		if err != nil {
			if errors.Is(err, asynq.ErrQueueNotFound) {
				continue
			}
			return res, fmt.Errorf("queue: list archived tasks in %s: %w", qName, err)
		}

		for _, t := range tasks {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			if err := q.inspector.DeleteTask(qName, t.ID); err == nil {
				res.FailedDeleted++
			} else if !errors.Is(err, asynq.ErrTaskNotFound) {
				return res, fmt.Errorf("queue: delete archived task %s: %w", t.ID, err)
			}
		}
	}

	return res, nil
}

// Close releases the underlying asynq client and inspector connections.
func (q *RedisQueue) Close() error {
	return errors.Join(q.client.Close(), q.inspector.Close())
}

func jobFromTaskInfo(info *asynq.TaskInfo) Job {
	var completedAt *time.Time
	if !info.CompletedAt.IsZero() {
		t := info.CompletedAt.UTC()
		completedAt = &t
	} else if info.State == asynq.TaskStateArchived && !info.LastFailedAt.IsZero() {
		t := info.LastFailedAt.UTC()
		completedAt = &t
	}

	createdAt, ok := id.Timestamp(info.ID)
	if !ok {
		switch {
		case !info.CompletedAt.IsZero():
			createdAt = info.CompletedAt.UTC()
		case !info.LastFailedAt.IsZero():
			createdAt = info.LastFailedAt.UTC()
		case !info.NextProcessAt.IsZero():
			createdAt = info.NextProcessAt.UTC()
		}
	}

	updatedAt := createdAt
	switch {
	case !info.CompletedAt.IsZero():
		updatedAt = info.CompletedAt.UTC()
	case !info.LastFailedAt.IsZero():
		updatedAt = info.LastFailedAt.UTC()
	}

	var runAt time.Time
	if !info.NextProcessAt.IsZero() {
		runAt = info.NextProcessAt.UTC()
	} else {
		runAt = createdAt
	}

	attempts := info.Retried
	if info.State == asynq.TaskStateArchived && attempts == 0 && !info.LastFailedAt.IsZero() {
		attempts = 1
	}

	return Job{
		ID:          info.ID,
		TaskType:    info.Type,
		Queue:       info.Queue,
		Payload:     info.Payload,
		Status:      mapTaskState(info.State),
		Attempts:    attempts,
		MaxAttempts: info.MaxRetry + 1,
		LastError:   info.LastErr,
		RunAt:       runAt,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
		CompletedAt: completedAt,
	}
}

func mapTaskState(state asynq.TaskState) string {
	switch state {
	case asynq.TaskStateActive:
		return StatusRunning
	case asynq.TaskStateCompleted:
		return StatusCompleted
	case asynq.TaskStateArchived:
		return StatusFailed
	case asynq.TaskStatePending, asynq.TaskStateScheduled, asynq.TaskStateRetry, asynq.TaskStateAggregating:
		return StatusPending
	default:
		return StatusPending
	}
}

type asynqLogger struct {
	logger *slog.Logger
}

func (l *asynqLogger) Debug(args ...any) {
	l.logger.Log(context.Background(), logx.LevelTrace, "asynq", "detail", fmt.Sprint(args...))
}

func (l *asynqLogger) Info(args ...any) {
	l.logger.Log(context.Background(), slog.LevelDebug, "asynq", "detail", fmt.Sprint(args...))
}

func (l *asynqLogger) Warn(args ...any) {
	l.logger.WarnContext(context.Background(), "asynq", "detail", fmt.Sprint(args...))
}

func (l *asynqLogger) Error(args ...any) {
	l.logger.ErrorContext(context.Background(), "asynq", "detail", fmt.Sprint(args...))
}

func (l *asynqLogger) Fatal(args ...any) {
	l.logger.ErrorContext(context.Background(), "asynq", "detail", fmt.Sprint(args...))
}
