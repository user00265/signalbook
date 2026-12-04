package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/queue"
)

// TaskMaintenancePruneBlobs is the task type identifier for periodic blob expiry cleanup.
const TaskMaintenancePruneBlobs = "maintenance.prune_blobs"

// TaskMaintenancePruneJobs is the task type identifier for periodic queue job pruning.
const TaskMaintenancePruneJobs = "maintenance.prune_jobs"

const (
	pruneBlobsInterval = 6 * time.Hour
	pruneBlobsLeaseTTL = 5 * time.Hour
	pruneJobsInterval  = time.Hour
	pruneJobsLeaseTTL  = 50 * time.Minute
)

// RegisterMaintenanceTasks registers periodic maintenance handlers and schedules on rt.
func RegisterMaintenanceTasks(rt *Runtime, blobs blobstore.Store, logger *slog.Logger) {
	if rt == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	if blobs != nil {
		rt.Register(TaskMaintenancePruneBlobs, func(ctx context.Context, job queue.Job) error {
			pruned, err := blobs.PruneExpired(ctx, time.Now().UTC())
			if err != nil {
				return fmt.Errorf("worker: prune expired blobs: %w", err)
			}
			logger.InfoContext(
				ctx,
				"pruned expired blobs",
				"job_id", job.ID,
				"pruned", pruned,
			)
			return nil
		})

		rt.RegisterSchedule(ScheduledTask{
			Name:     TaskMaintenancePruneBlobs,
			TaskType: TaskMaintenancePruneBlobs,
			Interval: pruneBlobsInterval,
			LeaseTTL: pruneBlobsLeaseTTL,
		})
	}

	if rt.queue != nil {
		rt.Register(TaskMaintenancePruneJobs, func(ctx context.Context, job queue.Job) error {
			res, err := rt.queue.Prune(ctx, queue.DefaultPruneOptions())
			if err != nil {
				return fmt.Errorf("worker: prune old queue jobs: %w", err)
			}
			if res.CompletedDeleted > 0 || res.FailedDeleted > 0 {
				logger.InfoContext(
					ctx,
					"pruned old queue jobs",
					"job_id", job.ID,
					"completed_deleted", res.CompletedDeleted,
					"failed_deleted", res.FailedDeleted,
				)
			} else {
				logger.DebugContext(
					ctx,
					"queue prune found nothing to delete",
					"job_id", job.ID,
				)
			}
			return nil
		})

		rt.RegisterSchedule(ScheduledTask{
			Name:     TaskMaintenancePruneJobs,
			TaskType: TaskMaintenancePruneJobs,
			Interval: pruneJobsInterval,
			LeaseTTL: pruneJobsLeaseTTL,
		})
	}
}
