package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/store/model"
)

// TaskScheduledSyncDispatch is the task type identifier for periodic user sync schedule dispatch.
const TaskScheduledSyncDispatch = "sync.scheduled_dispatch"

const (
	scheduledSyncInterval        = 5 * time.Minute
	scheduledSyncLeaseTTL        = 4 * time.Minute
	defaultSyncIntervalMinutes   = 60
	scheduledSyncOwnerTypeUser   = "user"
	scheduledSyncProviderLoTW    = "lotw"
	scheduledSyncDirectionUpload = "upload"
	scheduledSyncDirectionDown   = "download"
	scheduledSyncDirectionBoth   = "both"
)

// RegisterScheduledSyncTask registers the periodic scheduled-sync dispatcher handler
// and its lease-guarded 5-minute schedule on rt.
func RegisterScheduledSyncTask(rt *Runtime, db *gorm.DB, q queue.Queue, logger *slog.Logger) {
	if rt == nil || db == nil || q == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	rt.Register(TaskScheduledSyncDispatch, func(ctx context.Context, job queue.Job) error {
		return dispatchDueSyncSchedules(ctx, db, q, logger, job.ID)
	})

	rt.RegisterSchedule(ScheduledTask{
		Name:     TaskScheduledSyncDispatch,
		TaskType: TaskScheduledSyncDispatch,
		Interval: scheduledSyncInterval,
		LeaseTTL: scheduledSyncLeaseTTL,
		ShouldEnqueue: func(ctx context.Context) bool {
			var count int64
			if err := db.WithContext(ctx).
				Model(&model.SyncSchedule{}).
				Where("enabled = ?", true).
				Count(&count).Error; err != nil {
				logger.WarnContext(ctx, "failed to check enabled sync schedules", "err", err)
				return false
			}
			return count > 0
		},
	})
}

func dispatchDueSyncSchedules(
	ctx context.Context,
	db *gorm.DB,
	q queue.Queue,
	logger *slog.Logger,
	jobID string,
) error {
	var schedules []model.SyncSchedule
	if err := db.WithContext(ctx).Where("enabled = ?", true).Find(&schedules).Error; err != nil {
		return fmt.Errorf("worker: load enabled sync schedules: %w", err)
	}

	now := time.Now().UTC()
	var dispatched int

	for _, sched := range schedules {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		intervalMinutes := sched.IntervalMinutes
		if intervalMinutes <= 0 {
			intervalMinutes = defaultSyncIntervalMinutes
		}
		cutoff := now.Add(-time.Duration(intervalMinutes) * time.Minute)
		if sched.LastRunAt != nil && sched.LastRunAt.UTC().After(cutoff) {
			continue
		}

		result, err := EnqueueSyncSchedule(ctx, q, sched)
		if err != nil {
			logger.ErrorContext(
				ctx,
				"failed to dispatch scheduled sync",
				"job_id", jobID,
				"schedule_id", sched.ID,
				"logbook_id", sched.LogbookID,
				"provider", sched.Provider,
				"direction", sched.Direction,
				"err", err,
			)
			result = "error: " + err.Error()
		} else {
			dispatched++
		}

		updates := map[string]any{
			"last_run_at": now,
			"last_result": result,
			"updated_at":  now,
		}
		if err := db.WithContext(ctx).Model(&model.SyncSchedule{}).Where("id = ?", sched.ID).Updates(updates).Error; err != nil {
			logger.WarnContext(
				ctx,
				"failed to update sync schedule status",
				"job_id", jobID,
				"schedule_id", sched.ID,
				"err", err,
			)
		}
	}

	logger.InfoContext(
		ctx,
		"scheduled sync dispatch completed",
		"job_id", jobID,
		"checked", len(schedules),
		"dispatched", dispatched,
	)
	return nil
}

// EnqueueSyncSchedule enqueues the upload and/or download sync jobs for a single schedule.
func EnqueueSyncSchedule(ctx context.Context, q queue.Queue, sched model.SyncSchedule) (string, error) {
	provider := strings.ToLower(strings.TrimSpace(sched.Provider))
	if provider == "" {
		return "", fmt.Errorf("empty provider for schedule %s", sched.ID)
	}

	direction := strings.ToLower(strings.TrimSpace(sched.Direction))
	if direction == "" {
		direction = scheduledSyncDirectionUpload
	}

	var wantUpload, wantDownload bool
	switch direction {
	case scheduledSyncDirectionUpload:
		wantUpload = true
	case scheduledSyncDirectionDown:
		wantDownload = true
	case scheduledSyncDirectionBoth:
		wantUpload = true
		wantDownload = true
	default:
		return "", fmt.Errorf("unsupported direction %q", sched.Direction)
	}

	var enqueued []string

	if wantUpload {
		taskType, payloadBytes, err := buildSyncJobPayload(provider, true, sched)
		if err != nil {
			return "", err
		}
		id, err := q.Enqueue(ctx, taskType, payloadBytes, queue.EnqueueOptions{})
		if err != nil {
			return "", fmt.Errorf("enqueue %s: %w", taskType, err)
		}
		enqueued = append(enqueued, taskType+":"+id)
	}

	if wantDownload {
		taskType, payloadBytes, err := buildSyncJobPayload(provider, false, sched)
		if err != nil {
			return "", err
		}
		id, err := q.Enqueue(ctx, taskType, payloadBytes, queue.EnqueueOptions{})
		if err != nil {
			return "", fmt.Errorf("enqueue %s: %w", taskType, err)
		}
		enqueued = append(enqueued, taskType+":"+id)
	}

	return "enqueued " + strings.Join(enqueued, ", "), nil
}

func buildSyncJobPayload(provider string, upload bool, sched model.SyncSchedule) (string, []byte, error) {
	if provider == scheduledSyncProviderLoTW {
		if upload {
			payload, err := json.Marshal(LoTWUploadPayload{
				LogbookID: sched.LogbookID,
				OwnerType: scheduledSyncOwnerTypeUser,
				OwnerID:   sched.UserID,
			})
			if err != nil {
				return "", nil, fmt.Errorf("marshal lotw upload payload: %w", err)
			}
			return TaskLoTWUpload, payload, nil
		}

		payload, err := json.Marshal(LoTWDownloadPayload{
			LogbookID: sched.LogbookID,
		})
		if err != nil {
			return "", nil, fmt.Errorf("marshal lotw download payload: %w", err)
		}
		return TaskLoTWDownload, payload, nil
	}

	payload, err := json.Marshal(SyncPayload{
		LogbookID: sched.LogbookID,
		Provider:  provider,
	})
	if err != nil {
		return "", nil, fmt.Errorf("marshal sync payload: %w", err)
	}
	if upload {
		return TaskSyncUpload, payload, nil
	}
	return TaskSyncDownload, payload, nil
}
