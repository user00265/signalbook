package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/queue"
)

// TaskMaintenancePruneBlobs is the task type identifier for periodic blob expiry cleanup.
const TaskMaintenancePruneBlobs = "maintenance.prune_blobs"

// TaskMaintenancePruneJobs is the task type identifier for periodic queue job pruning.
const TaskMaintenancePruneJobs = "maintenance.prune_jobs"

// TaskMaintenancePruneOrphanedSchedules is the task type identifier for periodic
// cleanup of sync_schedules rows whose backing credentials or logbooks were removed.
const TaskMaintenancePruneOrphanedSchedules = "maintenance.prune_orphaned_schedules"

const (
	pruneBlobsInterval             = 6 * time.Hour
	pruneBlobsLeaseTTL             = 5 * time.Hour
	pruneJobsInterval              = time.Hour
	pruneJobsLeaseTTL              = 50 * time.Minute
	pruneOrphanedSchedulesInterval = time.Hour
	pruneOrphanedSchedulesLeaseTTL = 50 * time.Minute
)

// RegisterMaintenanceTasks registers periodic maintenance handlers and schedules on rt.
func RegisterMaintenanceTasks(rt *Runtime, db *gorm.DB, blobs blobstore.Store, logger *slog.Logger) {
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

	if db != nil {
		rt.Register(TaskMaintenancePruneOrphanedSchedules, func(ctx context.Context, job queue.Job) error {
			deleted, err := PruneOrphanedSyncSchedules(ctx, db, "", "")
			if err != nil {
				return err
			}
			if deleted > 0 {
				logger.InfoContext(
					ctx,
					"pruned orphaned sync schedules",
					"job_id", job.ID,
					"deleted", deleted,
				)
			} else {
				logger.DebugContext(
					ctx,
					"orphaned sync schedule prune found nothing to delete",
					"job_id", job.ID,
				)
			}
			return nil
		})

		rt.RegisterSchedule(ScheduledTask{
			Name:     TaskMaintenancePruneOrphanedSchedules,
			TaskType: TaskMaintenancePruneOrphanedSchedules,
			Interval: pruneOrphanedSchedulesInterval,
			LeaseTTL: pruneOrphanedSchedulesLeaseTTL,
		})
	}
}
