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

const (
	pruneBlobsInterval = 6 * time.Hour
	pruneBlobsLeaseTTL = 5 * time.Hour
)

// RegisterMaintenanceTasks registers periodic maintenance handlers and schedules on rt.
func RegisterMaintenanceTasks(rt *Runtime, blobs blobstore.Store, logger *slog.Logger) {
	if rt == nil || blobs == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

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
