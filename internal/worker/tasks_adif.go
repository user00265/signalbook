package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/qso"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/store/model"
)

// Task type identifiers for background ADIF import and export jobs.
const (
	TaskADIFImport = "adif.import"
	TaskADIFExport = "adif.export"
)

const (
	adifExportContentType = "text/plain; charset=utf-8"
	adifExportTTL         = 24 * time.Hour
)

// ADIFImportPayload carries the parameters for a background ADIF import job.
type ADIFImportPayload struct {
	LogbookID         string   `json:"logbook_id"`
	StationLocationID string   `json:"station_location_id"`
	OperatorCallsign  string   `json:"operator_callsign"`
	UserID            string   `json:"user_id,omitempty"`
	ImporterUserID    string   `json:"importer_user_id,omitempty"`
	BlobNamespace     string   `json:"blob_namespace,omitempty"`
	BlobKey           string   `json:"blob_key"`
	MarkUploaded      []string `json:"mark_uploaded,omitempty"`
	SkipDedupe        bool     `json:"skip_dedupe,omitempty"`
}

// ADIFExportPayload carries the parameters for a background ADIF export job.
type ADIFExportPayload struct {
	LogbookID         string     `json:"logbook_id,omitempty"`
	LogbookIDs        []string   `json:"logbook_ids,omitempty"`
	StationLocationID string     `json:"station_location_id,omitempty"`
	StationCallsign   string     `json:"station_callsign,omitempty"`
	ExportKey         string     `json:"export_key"`
	Start             *time.Time `json:"start,omitempty"`
	End               *time.Time `json:"end,omitempty"`
}

// RegisterADIFTasks registers the ADIF import and export job handlers on rt.
func RegisterADIFTasks(
	rt *Runtime,
	qsos *qso.Service,
	blobs blobstore.Store,
	version string,
	logger *slog.Logger,
) {
	if rt == nil || qsos == nil || blobs == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	rt.Register(TaskADIFImport, func(ctx context.Context, job queue.Job) error {
		var payload ADIFImportPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return fmt.Errorf("worker: decode adif import payload: %w", err)
		}

		rc, _, err := blobs.Get(ctx, blobstore.NamespaceUploads, payload.BlobKey)
		if err != nil {
			return fmt.Errorf("worker: open adif upload %s: %w", payload.BlobKey, err)
		}

		importerUserID := payload.ImporterUserID
		if importerUserID == "" {
			importerUserID = payload.UserID
		}

		report, importErr := qsos.ImportADIF(
			ctx,
			payload.LogbookID,
			payload.StationLocationID,
			payload.OperatorCallsign,
			rc,
			qso.ImportOptions{
				MarkUploaded:   payload.MarkUploaded,
				ImporterUserID: importerUserID,
				SkipDedupe:     payload.SkipDedupe,
			},
		)
		closeErr := rc.Close()
		if importErr != nil {
			return fmt.Errorf("worker: import adif %s: %w", payload.BlobKey, importErr)
		}
		if closeErr != nil {
			return fmt.Errorf("worker: close adif upload %s: %w", payload.BlobKey, closeErr)
		}

		logger.InfoContext(
			ctx,
			"adif import completed",
			"job_id", job.ID,
			"logbook_id", payload.LogbookID,
			"blob_key", payload.BlobKey,
			"added", report.Added,
			"merged", report.Merged,
			"skipped", report.Skipped,
			"errors", len(report.Errors),
		)

		if err := blobs.Delete(ctx, blobstore.NamespaceUploads, payload.BlobKey); err != nil && !errors.Is(err, blobstore.ErrNotFound) {
			logger.WarnContext(
				ctx,
				"failed to delete temporary adif upload",
				"job_id", job.ID,
				"blob_key", payload.BlobKey,
				"err", err,
			)
		}

		return nil
	})

	rt.Register(TaskADIFExport, func(ctx context.Context, job queue.Job) error {
		var payload ADIFExportPayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return fmt.Errorf("worker: decode adif export payload: %w", err)
		}

		logbookIDs := payload.LogbookIDs
		if len(logbookIDs) == 0 && payload.LogbookID != "" {
			logbookIDs = []string{payload.LogbookID}
		}

		pr, pw := io.Pipe()
		var (
			exported  int
			exportErr error
			wg        sync.WaitGroup
		)
		wg.Add(1)
		go func() {
			defer wg.Done()
			exported, exportErr = qsos.ExportADIF(ctx, model.QSOScope{
				LogbookIDs:        logbookIDs,
				StationLocationID: payload.StationLocationID,
				StationCallsign:   payload.StationCallsign,
				Start:             payload.Start,
				End:               payload.End,
			}, pw, version)
			_ = pw.CloseWithError(exportErr)
		}()

		expiresAt := time.Now().UTC().Add(adifExportTTL)
		_, putErr := blobs.Put(ctx, blobstore.NamespaceExports, payload.ExportKey, pr, blobstore.PutOptions{
			ContentType: adifExportContentType,
			ExpiresAt:   &expiresAt,
		})
		_ = pr.CloseWithError(putErr)
		wg.Wait()

		if exportErr != nil {
			return fmt.Errorf("worker: export adif for logbook %s: %w", payload.LogbookID, exportErr)
		}
		if putErr != nil {
			return fmt.Errorf("worker: store adif export %s: %w", payload.ExportKey, putErr)
		}

		logger.InfoContext(
			ctx,
			"adif export completed",
			"job_id", job.ID,
			"logbook_id", payload.LogbookID,
			"export_key", payload.ExportKey,
			"exported", exported,
		)

		return nil
	})
}
