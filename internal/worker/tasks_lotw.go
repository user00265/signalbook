package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	gabbi "github.com/user00265/go-gabbi"
	gabbisvc "github.com/user00265/go-gabbi/service"

	"github.com/user00265/signalbook/internal/lotw"
	"github.com/user00265/signalbook/internal/queue"
)

// Task type identifiers for background LoTW sync jobs.
const (
	TaskLoTWUpload   = "lotw.upload"
	TaskLoTWDownload = "lotw.download"
)

// LoTWUploadPayload carries the parameters for a background LoTW QSO upload job.
type LoTWUploadPayload struct {
	LogbookID string `json:"logbook_id"`
	OwnerType string `json:"owner_type"`
	OwnerID   string `json:"owner_id"`
}

// LoTWDownloadPayload carries the parameters for a background LoTW confirmation download job.
type LoTWDownloadPayload struct {
	LogbookID     string `json:"logbook_id"`
	FullReconcile bool   `json:"full_reconcile,omitempty"`
}

// RegisterLoTWTasks registers the LoTW upload and confirmation download job handlers on rt.
func RegisterLoTWTasks(rt *Runtime, svc *lotw.Service, logger *slog.Logger) {
	if rt == nil || svc == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	rt.Register(TaskLoTWUpload, func(ctx context.Context, job queue.Job) error {
		var payload LoTWUploadPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return queue.NoRetry(fmt.Errorf("worker: decode lotw upload payload: %w", err))
		}

		start := time.Now()
		report, err := svc.UploadQSOs(ctx, payload.LogbookID, payload.OwnerType, payload.OwnerID)
		if err != nil {
			return classifyLoTWError(fmt.Errorf("worker: lotw upload for logbook %s: %w", payload.LogbookID, err))
		}

		logger.InfoContext(
			ctx,
			"lotw upload completed",
			"job_id", job.ID,
			"logbook_id", payload.LogbookID,
			"owner_type", payload.OwnerType,
			"owner_id", payload.OwnerID,
			"signed", report.Signed,
			"duplicates", report.Duplicates,
			"errors", report.Errors,
			"duration", time.Since(start),
		)
		return nil
	})

	rt.Register(TaskLoTWDownload, func(ctx context.Context, job queue.Job) error {
		var payload LoTWDownloadPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return queue.NoRetry(fmt.Errorf("worker: decode lotw download payload: %w", err))
		}

		start := time.Now()
		report, err := svc.DownloadConfirmations(ctx, payload.LogbookID, payload.FullReconcile)
		if err != nil {
			return classifyLoTWError(fmt.Errorf("worker: lotw download for logbook %s: %w", payload.LogbookID, err))
		}

		logger.InfoContext(
			ctx,
			"lotw download completed",
			"job_id", job.ID,
			"logbook_id", payload.LogbookID,
			"full_reconcile", payload.FullReconcile,
			"total", report.Total,
			"confirmed", report.Confirmed,
			"reconciled", report.Reconciled,
			"unmatched", report.Unmatched,
			"duration", time.Since(start),
		)
		return nil
	})
}

func classifyLoTWError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gabbisvc.ErrBadLogin) ||
		errors.Is(err, gabbisvc.ErrRejected) ||
		errors.Is(err, lotw.ErrAccountDisabled) ||
		errors.Is(err, lotw.ErrInvalidInput) ||
		errors.Is(err, lotw.ErrNoCertificates) ||
		errors.Is(err, lotw.ErrNoProviderAccount) ||
		errors.Is(err, lotw.ErrCertExpired) ||
		errors.Is(err, gabbi.ErrNoCertificate) {
		return queue.NoRetry(err)
	}
	return err
}
