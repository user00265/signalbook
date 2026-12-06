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

// ScheduleProviderFromLocationProvider maps a station_location_credentials provider key
// to its corresponding sync_schedules provider identifier.
func ScheduleProviderFromLocationProvider(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "qrz_logbook":
		return "qrz"
	case "eqsl_qth":
		return "eqsl"
	default:
		return strings.ToLower(strings.TrimSpace(provider))
	}
}

func locationCredentialProviders(schedProvider string) []string {
	switch strings.ToLower(strings.TrimSpace(schedProvider)) {
	case "qrz":
		return []string{"qrz", "qrz_logbook"}
	case "eqsl":
		return []string{"eqsl", "eqsl_qth"}
	default:
		return []string{strings.ToLower(strings.TrimSpace(schedProvider))}
	}
}

// PruneOrphanedSyncSchedules removes sync_schedules rows that no longer have a backing
// logbook or any configured credentials (linked provider account, active LoTW certificate,
// or station-location credential). Optional logbookID and provider narrow the check;
// passing empty strings sweeps the entire table and also removes dangling provider links.
func PruneOrphanedSyncSchedules(ctx context.Context, db *gorm.DB, logbookID, provider string) (int64, error) {
	if db == nil {
		return 0, nil
	}

	logbookID = strings.TrimSpace(logbookID)
	provider = strings.ToLower(strings.TrimSpace(provider))

	if logbookID == "" && provider == "" {
		if err := db.WithContext(ctx).
			Where("NOT EXISTS (SELECT 1 FROM provider_accounts WHERE provider_accounts.id = logbook_provider_links.provider_account_id)").
			Delete(&model.LogbookProviderLink{}).Error; err != nil {
			return 0, fmt.Errorf("worker: prune dangling provider links: %w", err)
		}
	}

	query := db.WithContext(ctx).Model(&model.SyncSchedule{})
	if logbookID != "" {
		query = query.Where("logbook_id = ?", logbookID)
	}
	if provider != "" {
		query = query.Where("provider = ?", provider)
	}

	var schedules []model.SyncSchedule
	if err := query.Find(&schedules).Error; err != nil {
		return 0, fmt.Errorf("worker: load sync schedules for orphan check: %w", err)
	}
	if len(schedules) == 0 {
		return 0, nil
	}

	orphanIDs := make([]string, 0)
	for _, sched := range schedules {
		backed, err := syncScheduleHasCredentials(ctx, db, sched)
		if err != nil {
			return 0, err
		}
		if !backed {
			orphanIDs = append(orphanIDs, sched.ID)
		}
	}
	if len(orphanIDs) == 0 {
		return 0, nil
	}

	res := db.WithContext(ctx).Where("id IN ?", orphanIDs).Delete(&model.SyncSchedule{})
	if res.Error != nil {
		return 0, fmt.Errorf("worker: delete orphaned sync schedules: %w", res.Error)
	}
	return res.RowsAffected, nil
}

func syncScheduleHasCredentials(ctx context.Context, db *gorm.DB, sched model.SyncSchedule) (bool, error) {
	if strings.TrimSpace(sched.LogbookID) == "" || strings.TrimSpace(sched.Provider) == "" {
		return false, nil
	}

	var lbCount int64
	if err := db.WithContext(ctx).
		Model(&model.Logbook{}).
		Where("id = ?", sched.LogbookID).
		Count(&lbCount).Error; err != nil {
		return false, fmt.Errorf("worker: check logbook for sync schedule %s: %w", sched.ID, err)
	}
	if lbCount == 0 {
		return false, nil
	}

	prov := strings.ToLower(strings.TrimSpace(sched.Provider))

	var linkCount int64
	if err := db.WithContext(ctx).
		Table("logbook_provider_links").
		Joins("JOIN provider_accounts ON provider_accounts.id = logbook_provider_links.provider_account_id").
		Where("logbook_provider_links.logbook_id = ? AND logbook_provider_links.provider = ?", sched.LogbookID, prov).
		Count(&linkCount).Error; err != nil {
		return false, fmt.Errorf("worker: check provider link for sync schedule %s: %w", sched.ID, err)
	}
	if linkCount > 0 {
		return true, nil
	}

	if prov == scheduledSyncProviderLoTW {
		var certCount int64
		if err := db.WithContext(ctx).
			Model(&model.LoTWCert{}).
			Where(
				"((owner_type = ? AND owner_id = ?) OR (owner_type = ? AND owner_id = ?)) AND status <> ?",
				scheduledSyncOwnerTypeUser,
				sched.UserID,
				"logbook",
				sched.LogbookID,
				"superseded",
			).
			Count(&certCount).Error; err != nil {
			return false, fmt.Errorf("worker: check LoTW certs for sync schedule %s: %w", sched.ID, err)
		}
		return certCount > 0, nil
	}

	var locCredCount int64
	if err := db.WithContext(ctx).
		Table("station_location_credentials").
		Joins("JOIN logbook_station_locations ON logbook_station_locations.station_location_id = station_location_credentials.station_location_id").
		Where(
			"logbook_station_locations.logbook_id = ? AND station_location_credentials.provider IN ?",
			sched.LogbookID,
			locationCredentialProviders(prov),
		).
		Count(&locCredCount).Error; err != nil {
		return false, fmt.Errorf("worker: check location credentials for sync schedule %s: %w", sched.ID, err)
	}
	return locCredCount > 0, nil
}
