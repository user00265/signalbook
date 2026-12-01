package worker

import (
	"context"
	"sync"
	"time"

	"github.com/user00265/signalbook/internal/logx"
	"github.com/user00265/signalbook/internal/queue"
)

const scheduleLeasePrefix = "sched:"

// ScheduledTask describes a periodic background task guarded by a distributed
// lease so that only one worker replica enqueues it per interval.
type ScheduledTask struct {
	Name     string
	TaskType string
	Interval time.Duration
	LeaseTTL time.Duration
	Payload  []byte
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
	ticker := time.NewTicker(task.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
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
				continue
			}
			if !acquired {
				r.logger.Log(
					ctx,
					logx.LevelTrace,
					"schedule lease skipped",
					"schedule", task.Name,
					"task_type", task.TaskType,
				)
				continue
			}

			jobID, err := r.queue.Enqueue(ctx, task.TaskType, task.Payload, queue.EnqueueOptions{})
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
				continue
			}

			r.logger.DebugContext(
				ctx,
				"schedule lease acquired and task enqueued",
				"schedule", task.Name,
				"task_type", task.TaskType,
				"job_id", jobID,
			)
		}
	}
}
