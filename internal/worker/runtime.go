// Package worker runs background jobs through an in-process Hollywood actor
// supervision tree, coordinates scheduled tasks via distributed leases, and
// publishes worker instance heartbeats.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/anthdm/hollywood/actor"

	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/lease"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	workerRole               = "worker"
	defaultHeartbeatInterval = 15 * time.Second
	defaultHeartbeatTTL      = 45 * time.Second
	shutdownTimeout          = 10 * time.Second
)

// TaskFunc executes a single background job.
type TaskFunc func(ctx context.Context, job queue.Job) error

// Options configures worker identity, heartbeat cadence, and optional error hooks.
type Options struct {
	InstanceID        string
	Version           string
	Hostname          string
	HeartbeatInterval time.Duration
	HeartbeatTTL      time.Duration
	OnTaskError       func(ctx context.Context, taskType string, err error)
}

// Runtime bridges the backend-agnostic queue, lease store, and Hollywood actor
// supervision tree for a worker process.
type Runtime struct {
	queue  queue.Queue
	leases lease.Store
	opts   Options
	logger *slog.Logger

	mu        sync.RWMutex
	tasks     map[string]TaskFunc
	schedules []ScheduledTask
}

// NewRuntime constructs a worker Runtime with validated dependencies and defaults.
func NewRuntime(q queue.Queue, leases lease.Store, opts Options, logger *slog.Logger) (*Runtime, error) {
	if q == nil {
		return nil, errors.New("worker: queue is required")
	}
	if leases == nil {
		return nil, errors.New("worker: lease store is required")
	}

	if opts.InstanceID == "" {
		generatedID, err := id.New()
		if err != nil {
			return nil, fmt.Errorf("worker: generate instance id: %w", err)
		}
		opts.InstanceID = generatedID
	}
	if opts.Hostname == "" {
		if hostname, err := os.Hostname(); err == nil {
			opts.Hostname = hostname
		}
	}
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = defaultHeartbeatInterval
	}
	if opts.HeartbeatTTL <= 0 {
		opts.HeartbeatTTL = max(3*opts.HeartbeatInterval, defaultHeartbeatTTL)
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &Runtime{
		queue:  q,
		leases: leases,
		opts:   opts,
		logger: logger,
		tasks:  make(map[string]TaskFunc),
	}, nil
}

// Leases returns the runtime's distributed lease store.
func (r *Runtime) Leases() lease.Store { return r.leases }

// Register binds a TaskFunc to a queue task type.
func (r *Runtime) Register(taskType string, fn TaskFunc) {
	if taskType == "" || fn == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tasks[taskType] = fn
}

// RegisterSchedule adds a periodic task to the worker's lease-guarded scheduler.
func (r *Runtime) RegisterSchedule(task ScheduledTask) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.schedules = append(r.schedules, task)
}

// Run starts the Hollywood actor engine, worker heartbeats, scheduled task
// loops, and queue consumption, draining cleanly when ctx is cancelled.
func (r *Runtime) Run(ctx context.Context) error {
	engine, err := actor.NewEngine(actor.NewEngineConfig())
	if err != nil {
		return fmt.Errorf("worker: start actor engine: %w", err)
	}

	r.mu.RLock()
	tasks := make(map[string]TaskFunc, len(r.tasks))
	for taskType, fn := range r.tasks {
		tasks[taskType] = fn
	}
	schedules := make([]ScheduledTask, len(r.schedules))
	copy(schedules, r.schedules)
	r.mu.RUnlock()

	supervisors := make(map[string]*actor.PID, len(tasks))
	for taskType, fn := range tasks {
		supervisors[taskType] = engine.Spawn(
			newSupervisor(taskType, fn, r.logger),
			"supervisor",
			actor.WithID(taskType),
		)
	}

	bgCtx, cancelBg := context.WithCancel(ctx)
	var bgWG sync.WaitGroup

	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		r.runHeartbeat(bgCtx)
	}()

	bgWG.Add(1)
	go func() {
		defer bgWG.Done()
		r.runScheduler(bgCtx, schedules)
	}()

	handler := func(jobCtx context.Context, job queue.Job) error {
		pid, ok := supervisors[job.TaskType]
		if !ok {
			return fmt.Errorf("worker: no handler registered for task type %q", job.TaskType)
		}

		done := make(chan error, 1)
		engine.Send(pid, jobMsg{
			ctx:  jobCtx,
			job:  job,
			done: done,
		})

		select {
		case err := <-done:
			if err != nil {
				if delay, isDefer := queue.AsDefer(err); isDefer {
					r.logger.DebugContext(
						jobCtx,
						"job deferred",
						"job_id", job.ID,
						"task_type", job.TaskType,
						"delay", delay,
						"reason", err,
					)
					return err
				}
				if r.opts.OnTaskError != nil {
					r.opts.OnTaskError(jobCtx, job.TaskType, err)
				}
			}
			return err
		case <-jobCtx.Done():
			return jobCtx.Err()
		}
	}

	r.logger.InfoContext(
		ctx,
		"worker runtime started",
		"instance_id", r.opts.InstanceID,
		"registered_tasks", len(supervisors),
		"scheduled_tasks", len(schedules),
	)

	consumeErr := r.queue.Consume(ctx, handler)

	cancelBg()
	bgWG.Wait()

	stopCtx, cancelStop := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelStop()
	for _, pid := range supervisors {
		<-engine.PoisonCtx(stopCtx, pid).Done()
	}

	r.logger.InfoContext(
		context.Background(),
		"worker runtime stopped",
		"instance_id", r.opts.InstanceID,
	)

	return consumeErr
}

func (r *Runtime) runHeartbeat(ctx context.Context) {
	hb := model.InstanceHeartbeat{
		InstanceID: r.opts.InstanceID,
		Role:       workerRole,
		Version:    r.opts.Version,
		Hostname:   r.opts.Hostname,
	}

	r.recordHeartbeat(ctx, hb)

	ticker := time.NewTicker(r.opts.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.recordHeartbeat(ctx, hb)
		}
	}
}

func (r *Runtime) recordHeartbeat(ctx context.Context, hb model.InstanceHeartbeat) {
	if err := r.leases.Heartbeat(ctx, hb, r.opts.HeartbeatTTL); err != nil {
		if ctx.Err() != nil {
			return
		}
		r.logger.WarnContext(
			ctx,
			"failed to record worker heartbeat",
			"instance_id", hb.InstanceID,
			"error", err,
		)
		return
	}
	r.logger.DebugContext(
		ctx,
		"recorded worker heartbeat",
		"instance_id", hb.InstanceID,
		"ttl", r.opts.HeartbeatTTL,
	)
}
