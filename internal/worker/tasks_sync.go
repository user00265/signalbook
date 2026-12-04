package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/lotw"
	"github.com/user00265/signalbook/internal/mailer"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/syncer"
)

// Task type identifiers for background external logbook sync and eQSL image jobs.
const (
	TaskSyncUpload      = "sync.upload"
	TaskSyncDownload    = "sync.download"
	TaskSyncRealtimeQSO = "sync.realtime_qso"
	TaskSyncUpdateQSO   = "sync.update_qso"
	TaskSyncDeleteQSO   = "sync.delete_qso"
	TaskEQSLFetchImage  = "eqsl.fetch_image"

	eqslImagePaceLeaseKey     = "pace:eqsl:geteqsl"
	eqslImagePaceTTL          = 12 * time.Second
	eqslImageRateLimitBackoff = 60 * time.Second
)

// SyncPayload carries the parameters for a background external logbook sync job.
type SyncPayload struct {
	LogbookID     string `json:"logbook_id"`
	Provider      string `json:"provider"`
	FullReconcile bool   `json:"full_reconcile,omitempty"`
	FullReplace   bool   `json:"full_replace,omitempty"`
}

// RealtimeQSOPayload carries the parameters for a single-QSO realtime upload job.
type RealtimeQSOPayload struct {
	LogbookID string `json:"logbook_id"`
	QSOID     string `json:"qso_id"`
}

// UpdateQSOPayload carries the parameters for a remote QSO update propagation job.
type UpdateQSOPayload struct {
	LogbookID string             `json:"logbook_id"`
	QSOID     string             `json:"qso_id"`
	Prior     syncer.QSOSnapshot `json:"prior"`
}

// DeleteQSOPayload carries the parameters for a remote QSO delete propagation job.
type DeleteQSOPayload struct {
	Snapshot syncer.QSOSnapshot `json:"snapshot"`
}

// EQSLImagePayload carries the parameters for a background eQSL card image fetch job.
type EQSLImagePayload struct {
	LogbookID string `json:"logbook_id"`
	QSOID     string `json:"qso_id"`
}

// RegisterSyncTasks registers the external logbook upload, confirmation download,
// realtime push/update/delete, and eQSL card image fetch handlers on rt.
func RegisterSyncTasks(rt *Runtime, svc *syncer.Service, lotwSvc *lotw.Service, db *gorm.DB, mail *mailer.Service, logger *slog.Logger) {
	if rt == nil || svc == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	notifyCredFailure := func(ctx context.Context, logbookID, provider string, syncErr error) {
		if mail == nil || db == nil || syncErr == nil || !looksLikeCredentialError(syncErr) {
			return
		}
		var lb model.Logbook
		if err := db.WithContext(ctx).Where("id = ?", logbookID).First(&lb).Error; err != nil {
			return
		}
		var user model.User
		if err := db.WithContext(ctx).Where("id = ?", lb.CreatedBy).First(&user).Error; err != nil {
			return
		}
		mail.SendCredentialErrorAlert(ctx, user, provider, syncErr.Error())
	}

	disableBrokenSchedule := func(ctx context.Context, logbookID, provider string, syncErr error) {
		if db == nil || syncErr == nil || !shouldDisableSyncSchedule(syncErr) {
			return
		}
		prov := strings.ToLower(strings.TrimSpace(provider))
		if strings.TrimSpace(logbookID) == "" || prov == "" {
			return
		}
		now := time.Now().UTC()
		res := db.WithContext(ctx).
			Model(&model.SyncSchedule{}).
			Where("logbook_id = ? AND provider = ? AND enabled = ?", logbookID, prov, true).
			Updates(map[string]any{
				"enabled":     false,
				"last_result": "auto-disabled: " + syncErr.Error(),
				"updated_at":  now,
			})
		if res.Error != nil {
			logger.WarnContext(ctx, "failed to auto-disable broken sync schedule",
				"logbook_id", logbookID,
				"provider", prov,
				"error", res.Error,
			)
			return
		}
		if res.RowsAffected > 0 {
			logger.WarnContext(ctx, "auto-disabled sync schedule after permanent credential or configuration error",
				"logbook_id", logbookID,
				"provider", prov,
				"schedules_disabled", res.RowsAffected,
				"reason", syncErr.Error(),
			)
		}
	}

	rt.Register(TaskSyncUpload, func(ctx context.Context, job queue.Job) error {
		var payload SyncPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return queue.NoRetry(fmt.Errorf("worker: decode sync upload payload: %w", err))
		}

		start := time.Now()
		report, err := svc.Upload(ctx, payload.LogbookID, payload.Provider, syncer.UploadOptions{
			FullReplace: payload.FullReplace,
		})
		if err != nil {
			notifyCredFailure(ctx, payload.LogbookID, payload.Provider, err)
			disableBrokenSchedule(ctx, payload.LogbookID, payload.Provider, err)
			return classifySyncError(fmt.Errorf("worker: sync upload for logbook %s provider %s: %w", payload.LogbookID, payload.Provider, err))
		}

		logger.InfoContext(
			ctx,
			"sync upload completed",
			"job_id", job.ID,
			"logbook_id", payload.LogbookID,
			"provider", report.Provider,
			"uploaded", report.Uploaded,
			"skipped", report.Skipped,
			"errors", report.Errors,
			"duration", time.Since(start),
		)
		return nil
	})

	rt.Register(TaskSyncDownload, func(ctx context.Context, job queue.Job) error {
		var payload SyncPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return queue.NoRetry(fmt.Errorf("worker: decode sync download payload: %w", err))
		}

		start := time.Now()
		report, err := svc.Download(ctx, payload.LogbookID, payload.Provider, payload.FullReconcile)
		if err != nil {
			notifyCredFailure(ctx, payload.LogbookID, payload.Provider, err)
			disableBrokenSchedule(ctx, payload.LogbookID, payload.Provider, err)
			return classifySyncError(fmt.Errorf("worker: sync download for logbook %s provider %s: %w", payload.LogbookID, payload.Provider, err))
		}

		logger.InfoContext(
			ctx,
			"sync download completed",
			"job_id", job.ID,
			"logbook_id", payload.LogbookID,
			"provider", report.Provider,
			"full_reconcile", payload.FullReconcile,
			"confirmed", report.Confirmed,
			"reconciled", report.Reconciled,
			"skipped", report.Skipped,
			"errors", report.Errors,
			"duration", time.Since(start),
		)
		return nil
	})

	rt.Register(TaskSyncRealtimeQSO, func(ctx context.Context, job queue.Job) error {
		var payload RealtimeQSOPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return queue.NoRetry(fmt.Errorf("worker: decode realtime QSO sync payload: %w", err))
		}

		start := time.Now()
		report, err := svc.PushRealtimeQSO(ctx, payload.LogbookID, payload.QSOID)
		if err != nil {
			return classifySyncError(fmt.Errorf("worker: realtime QSO sync for logbook %s qso %s: %w", payload.LogbookID, payload.QSOID, err))
		}

		if lotwSvc != nil && db != nil {
			var lotwLink model.LogbookProviderLink
			linkErr := db.WithContext(ctx).
				Where("logbook_id = ? AND provider = ? AND realtime_enabled = ?", payload.LogbookID, scheduledSyncProviderLoTW, true).
				First(&lotwLink).Error
			if linkErr == nil {
				ownerType, ownerID := resolveLoTWRealtimeOwner(ctx, db, payload.LogbookID, lotwLink)
				if ownerType != "" && ownerID != "" {
					lotwReport, lotwErr := lotwSvc.UploadQSOs(ctx, payload.LogbookID, ownerType, ownerID)
					if lotwErr != nil {
						report.Errors++
						logger.WarnContext(ctx, "realtime LoTW QSO upload failed",
							"job_id", job.ID,
							"logbook_id", payload.LogbookID,
							"qso_id", payload.QSOID,
							"error", lotwErr,
						)
					} else if lotwReport.Signed > 0 {
						report.Pushed = append(report.Pushed, scheduledSyncProviderLoTW)
					}
				}
			} else if !errors.Is(linkErr, gorm.ErrRecordNotFound) {
				logger.WarnContext(ctx, "failed to check LoTW realtime provider link",
					"job_id", job.ID,
					"logbook_id", payload.LogbookID,
					"qso_id", payload.QSOID,
					"error", linkErr,
				)
			}
		}

		logger.InfoContext(
			ctx,
			"realtime QSO sync completed",
			"job_id", job.ID,
			"logbook_id", payload.LogbookID,
			"qso_id", payload.QSOID,
			"pushed", report.Pushed,
			"disabled", report.Disabled,
			"errors", report.Errors,
			"duration", time.Since(start),
		)
		return nil
	})

	rt.Register(TaskSyncUpdateQSO, func(ctx context.Context, job queue.Job) error {
		var payload UpdateQSOPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return queue.NoRetry(fmt.Errorf("worker: decode update QSO sync payload: %w", err))
		}

		start := time.Now()
		report, err := svc.UpdateRemoteQSO(ctx, payload.LogbookID, payload.QSOID, payload.Prior)
		if err != nil {
			return classifySyncError(fmt.Errorf("worker: remote QSO update for logbook %s qso %s: %w", payload.LogbookID, payload.QSOID, err))
		}

		logger.InfoContext(
			ctx,
			"remote QSO update completed",
			"job_id", job.ID,
			"logbook_id", payload.LogbookID,
			"qso_id", payload.QSOID,
			"updated", report.Updated,
			"skipped", report.Skipped,
			"disabled", report.Disabled,
			"errors", report.Errors,
			"duration", time.Since(start),
		)
		return nil
	})

	rt.Register(TaskSyncDeleteQSO, func(ctx context.Context, job queue.Job) error {
		var payload DeleteQSOPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return queue.NoRetry(fmt.Errorf("worker: decode delete QSO sync payload: %w", err))
		}

		start := time.Now()
		report, err := svc.DeleteRemoteQSO(ctx, payload.Snapshot)
		if err != nil {
			return classifySyncError(fmt.Errorf("worker: remote QSO delete for logbook %s qso %s: %w", payload.Snapshot.LogbookID, payload.Snapshot.ID, err))
		}

		logger.InfoContext(
			ctx,
			"remote QSO delete completed",
			"job_id", job.ID,
			"logbook_id", payload.Snapshot.LogbookID,
			"qso_id", payload.Snapshot.ID,
			"deleted", report.Deleted,
			"skipped", report.Skipped,
			"disabled", report.Disabled,
			"errors", report.Errors,
			"duration", time.Since(start),
		)
		return nil
	})

	rt.Register(TaskEQSLFetchImage, func(ctx context.Context, job queue.Job) error {
		var payload EQSLImagePayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return queue.NoRetry(fmt.Errorf("worker: decode eqsl image payload: %w", err))
		}

		if leases := rt.Leases(); leases != nil {
			acquired, leaseErr := leases.Acquire(ctx, eqslImagePaceLeaseKey, job.ID, eqslImagePaceTTL)
			if leaseErr == nil && !acquired {
				return queue.Defer(eqslImagePaceTTL, errors.New("eQSL card image fetch pacing active"))
			}
		}

		img, err := svc.FetchEQSLCardImage(ctx, payload.LogbookID, payload.QSOID)
		if err != nil {
			if errors.Is(err, syncer.ErrRateLimited) {
				if leases := rt.Leases(); leases != nil {
					_, _ = leases.Renew(ctx, eqslImagePaceLeaseKey, job.ID, eqslImageRateLimitBackoff)
				}
				return queue.Defer(eqslImageRateLimitBackoff, err)
			}
			return classifySyncError(fmt.Errorf("worker: fetch eqsl image for logbook %s qso %s: %w", payload.LogbookID, payload.QSOID, err))
		}

		logger.InfoContext(
			ctx,
			"eqsl card image fetched",
			"job_id", job.ID,
			"logbook_id", payload.LogbookID,
			"qso_id", payload.QSOID,
			"image_id", img.ID,
			"size", img.Size,
		)
		return nil
	})
}

func resolveLoTWRealtimeOwner(ctx context.Context, db *gorm.DB, logbookID string, link model.LogbookProviderLink) (string, string) {
	if acctID := strings.TrimSpace(link.ProviderAccountID); acctID != "" {
		var acct model.ProviderAccount
		if err := db.WithContext(ctx).Select("owner_type", "owner_id").Where("id = ?", acctID).First(&acct).Error; err == nil {
			if ot, oid := strings.TrimSpace(acct.OwnerType), strings.TrimSpace(acct.OwnerID); ot != "" && oid != "" {
				return ot, oid
			}
		}
	}
	var lb model.Logbook
	if err := db.WithContext(ctx).Select("id", "is_club", "created_by").Where("id = ?", logbookID).First(&lb).Error; err == nil {
		if createdBy := strings.TrimSpace(lb.CreatedBy); createdBy != "" {
			return scheduledSyncOwnerTypeUser, createdBy
		}
		if lb.IsClub && strings.TrimSpace(lb.ID) != "" {
			return "logbook", strings.TrimSpace(lb.ID)
		}
	}
	return "", ""
}

func classifySyncError(err error) error {
	if isPermanentSyncError(err) {
		return queue.NoRetry(err)
	}
	return err
}

func shouldDisableSyncSchedule(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, syncer.ErrNoCredentials) ||
		errors.Is(err, syncer.ErrAccountDisabled) ||
		errors.Is(err, syncer.ErrDownloadUnsupported) ||
		errors.Is(err, syncer.ErrUnsupportedProvider) ||
		errors.Is(err, syncer.ErrMissingClubLogAPIKey) ||
		errors.Is(err, syncer.ErrMissingDxQSOVendorToken)
}

func isPermanentSyncError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, syncer.ErrAccountDisabled) ||
		errors.Is(err, syncer.ErrRateLimited) ||
		errors.Is(err, syncer.ErrPermanentRejection) ||
		errors.Is(err, syncer.ErrEQSLRejected) ||
		errors.Is(err, syncer.ErrNoCredentials) ||
		errors.Is(err, syncer.ErrInvalidInput) ||
		errors.Is(err, syncer.ErrUnsupportedProvider) ||
		errors.Is(err, syncer.ErrDownloadUnsupported) ||
		errors.Is(err, syncer.ErrMissingClubLogAPIKey) ||
		errors.Is(err, syncer.ErrMissingDxQSOVendorToken) ||
		errors.Is(err, syncer.ErrQSONotFound) ||
		looksLikeCredentialError(err)
}
