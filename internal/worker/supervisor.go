package worker

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/anthdm/hollywood/actor"

	"github.com/user00265/signalbook/internal/queue"
)

// jobMsg carries a claimed queue job from the queue consumer bridge into a
// task-type supervisor actor and its per-job child actor.
type jobMsg struct {
	ctx  context.Context
	job  queue.Job
	done chan error
}

// supervisorActor supervises execution of all jobs for a single task type by
// spawning a fresh, non-restarting child actor per incoming job.
type supervisorActor struct {
	taskType string
	fn       TaskFunc
	logger   *slog.Logger
	childSeq atomic.Uint64
}

func newSupervisor(taskType string, fn TaskFunc, logger *slog.Logger) actor.Producer {
	return func() actor.Receiver {
		return &supervisorActor{
			taskType: taskType,
			fn:       fn,
			logger:   logger,
		}
	}
}

func (s *supervisorActor) Receive(c *actor.Context) {
	switch msg := c.Message().(type) {
	case actor.Started, actor.Stopped:
		return
	case jobMsg:
		seq := s.childSeq.Add(1)
		childID := fmt.Sprintf("%s-%d", msg.job.ID, seq)
		if msg.job.ID == "" {
			childID = fmt.Sprintf("job-%d", seq)
		}

		// MaxRestarts(0) prevents Hollywood from silently looping on a panicking
		// handler; the child recovers panics explicitly and reports them on msg.done.
		childPID := c.SpawnChild(
			newJobRunner(s.fn, s.logger),
			"job",
			actor.WithID(childID),
			actor.WithMaxRestarts(0),
		)
		c.Engine().Send(childPID, msg)
	}
}

type jobRunnerActor struct {
	fn     TaskFunc
	logger *slog.Logger
}

func newJobRunner(fn TaskFunc, logger *slog.Logger) actor.Producer {
	return func() actor.Receiver {
		return &jobRunnerActor{
			fn:     fn,
			logger: logger,
		}
	}
}

func (r *jobRunnerActor) Receive(c *actor.Context) {
	switch msg := c.Message().(type) {
	case actor.Started, actor.Stopped:
		return
	case jobMsg:
		err := r.execute(msg)
		msg.done <- err
		c.Engine().Poison(c.PID())
	}
}

func (r *jobRunnerActor) execute(msg jobMsg) (err error) {
	start := time.Now()
	r.logger.DebugContext(
		msg.ctx,
		"dispatching job",
		"job_id", msg.job.ID,
		"task_type", msg.job.TaskType,
		"attempt", msg.job.Attempts,
	)

	defer func() {
		if rec := recover(); rec != nil {
			r.logger.ErrorContext(
				msg.ctx,
				"worker job panicked",
				"task_type", msg.job.TaskType,
				"job_id", msg.job.ID,
				"panic", rec,
			)
			err = fmt.Errorf("worker: task %q panicked: %v", msg.job.TaskType, rec)
		}
	}()

	err = r.fn(msg.ctx, msg.job)
	if err == nil {
		r.logger.DebugContext(
			msg.ctx,
			"job completed",
			"job_id", msg.job.ID,
			"task_type", msg.job.TaskType,
			"attempt", msg.job.Attempts,
			"duration", time.Since(start),
		)
	}
	return err
}
