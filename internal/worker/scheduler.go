package worker

import (
	"context"
	"sync"
	"time"

	"github.com/user00265/signalbook/internal/logx"
	"github.com/user00265/signalbook/internal/queue"
)

const scheduleLeasePrefix = "sched:v2:"

// ScheduledTask describes a periodic background task guarded by a distributed
// lease so that only one worker replica enqueues it per interval.
type ScheduledTask struct {
	Name          string
	TaskType      string
	Interval      time.Duration
	CheckInterval time.Duration
	LeaseTTL      time.Duration
	MaxAttempts   int
	Payload       []byte
	RunOnStartup  bool
	StartupDelay  time.Duration
	ShouldEnqueue func(ctx context.Context) bool
}

func (r *Runtime) runScheduler(ctx context.Context, tasks []ScheduledTask) {
	if len(tasks) == 0 {
		return
	}

	var wg sync.WaitGroup
	for _, task := range tasks {
		if task.Name == "" || task.TaskType == "" || task.Interval <= 0 {
			r.logger.WarnContext(
				ctx,
				"skipping invalid scheduled task",
				"schedule", task.Name,
				"task_type", task.TaskType,
				"interval", task.Interval,
			)
			continue
		}

		wg.Add(1)
		go func(t ScheduledTask) {
			defer wg.Done()
			r.runScheduledTask(ctx, t)
		}(task)
	}

	wg.Wait()
}

func (r *Runtime) runScheduledTask(ctx context.Context, task ScheduledTask) {
	leaseTTL := task.LeaseTTL
	if leaseTTL <= 0 {
		leaseTTL = task.Interval
	}

	leaseName := scheduleLeasePrefix + task.Name

	if task.RunOnStartup {
		if task.StartupDelay > 0 {
			timer := time.NewTimer(task.StartupDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		r.tryEnqueueScheduledTask(ctx, task, leaseName, leaseTTL)
	}

	tickInterval := task.CheckInterval
	if tickInterval <= 0 {
		tickInterval = task.Interval
	}
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.tryEnqueueScheduledTask(ctx, task, leaseName, leaseTTL)
		}
	}
}

func (r *Runtime) tryEnqueueScheduledTask(ctx context.Context, task ScheduledTask, leaseName string, leaseTTL time.Duration) {
	if task.ShouldEnqueue != nil && !task.ShouldEnqueue(ctx) {
		r.logger.Log(
			ctx,
			logx.LevelTrace,
			"scheduled task skipped by precondition",
			"schedule", task.Name,
			"task_type", task.TaskType,
		)
		return
	}

	acquired, err := r.leases.Acquire(ctx, leaseName, r.opts.InstanceID, leaseTTL)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		r.logger.ErrorContext(
			ctx,
			"failed to acquire schedule lease",
			"schedule", task.Name,
			"task_type", task.TaskType,
			"err", err,
		)
		return
	}
	if !acquired {
		r.logger.Log(
			ctx,
			logx.LevelTrace,
			"schedule lease skipped",
			"schedule", task.Name,
			"task_type", task.TaskType,
		)
		return
	}

	jobID, err := r.queue.Enqueue(ctx, task.TaskType, task.Payload, queue.EnqueueOptions{
		MaxAttempts: task.MaxAttempts,
	})
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		r.logger.ErrorContext(
			ctx,
			"failed to enqueue scheduled task",
			"schedule", task.Name,
			"task_type", task.TaskType,
			"err", err,
		)
		return
	}

	r.logger.DebugContext(
		ctx,
		"schedule lease acquired and task enqueued",
		"schedule", task.Name,
		"task_type", task.TaskType,
		"job_id", jobID,
	)
}
