package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/callbook"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/syncer"
	"github.com/user00265/signalbook/internal/worker"
)

const (
	maxQSLImageUploadBytes = 10 << 20 // 10 MiB
	qslImageSourceManual   = "manual"
)

type locationCredentialResponse struct {
	ID                string     `json:"id"`
	StationLocationID string     `json:"station_location_id"`
	Provider          string     `json:"provider"`
	Username          string     `json:"username"`
	HasSecret         bool       `json:"has_secret"`
	EndpointURL       string     `json:"endpoint_url"`
	RealtimeEnabled   bool       `json:"realtime_enabled"`
	Disabled          bool       `json:"disabled"`
	DisabledReason    string     `json:"disabled_reason,omitempty"`
	DisabledAt        *time.Time `json:"disabled_at,omitempty"`
	LastSyncAt        *time.Time `json:"last_sync_at,omitempty"`
	LastSyncResult    string     `json:"last_sync_result,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type upsertLocationCredentialRequest struct {
	Provider        string `json:"provider"`
	Username        string `json:"username"`
	Secret          string `json:"secret"`
	EndpointURL     string `json:"endpoint_url"`
	RealtimeEnabled bool   `json:"realtime_enabled"`
}

type deleteLocationCredentialRequest struct {
	Provider string `json:"provider"`
}

func toLocationCredentialResponse(c model.StationLocationCredential) locationCredentialResponse {
	return locationCredentialResponse{
		ID:                c.ID,
		StationLocationID: c.StationLocationID,
		Provider:          c.Provider,
		Username:          c.Username,
		HasSecret:         c.Secret != "",
		EndpointURL:       c.EndpointURL,
		RealtimeEnabled:   c.RealtimeEnabled,
		Disabled:          c.Disabled,
		DisabledReason:    c.DisabledReason,
		DisabledAt:        c.DisabledAt,
		LastSyncAt:        c.LastSyncAt,
		LastSyncResult:    c.LastSyncResult,
		CreatedAt:         c.CreatedAt,
		UpdatedAt:         c.UpdatedAt,
	}
}

func isValidLocationCredentialProvider(p string) bool {
	switch p {
	case "qrz_logbook", "hrdlog", "eqsl_qth", "webadif", "potacat", "dxqso", "dcl", "hamqth", "clublog":
		return true
	default:
		return false
	}
}

func demoLocationCredentials(locID string) []locationCredentialResponse {
	now := time.Now().UTC()
	return []locationCredentialResponse{
		{
			ID:                "01950000-0000-7000-8000-00000000f001",
			StationLocationID: locID,
			Provider:          "qrz_logbook",
			Username:          "KF0ACN",
			HasSecret:         true,
			RealtimeEnabled:   true,
			CreatedAt:         now.AddDate(0, -1, 0),
			UpdatedAt:         now.Add(-24 * time.Hour),
		},
	}
}

func demoCallbookResult(call string) callbook.Result {
	for _, fixture := range demoQSOFixtures() {
		if strings.EqualFold(fixture.Call, call) {
			return callbook.Result{
				Callsign: fixture.Call,
				Name:     "Demo Operator",
				QTH:      fixture.State,
				Grid:     fixture.Grid,
				State:    fixture.State,
				Country:     fixture.Country,
				CountryCode: fixture.CountryCode,
				DXCC:        fixture.DXCC,
				CQZone:      fixture.CQZone,
				ITUZone:     fixture.ITUZone,
				Source:      "demo",
			}
		}
	}

	return callbook.Result{
		Callsign:    call,
		Name:        "ARRL Headquarters Station",
		QTH:         "Newington",
		Grid:        "FN31pr",
		State:       "CT",
		County:      "Hartford",
		Country:     "United States",
		CountryCode: "us",
		DXCC:        291,
		CQZone:      5,
		ITUZone:     8,
		QSLInfo:     "LoTW, Bureau, Direct",
		Source:      "demo",
	}
}

func (s *server) handleLookupCallbook(w http.ResponseWriter, r *http.Request) {
	call := strings.ToUpper(strings.TrimSpace(chi.URLParam(r, "call")))
	if call == "" {
		writeError(w, http.StatusBadRequest, "callsign is required")
		return
	}

	if s.deps.Callbook == nil {
		writeJSON(w, http.StatusOK, demoCallbookResult(call))
		return
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	forceRaw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("force")))
	force := forceRaw == "1" || forceRaw == "true" || forceRaw == "yes"

	res, err := s.deps.Callbook.Lookup(r.Context(), userID, call, callbook.LookupOptions{Force: force})
	if err != nil {
		writeLookupErr := func(status int, message string) {
			if len(res.Warnings) > 0 {
				writeJSON(w, status, map[string]any{
					"error":    message,
					"warnings": res.Warnings,
				})
				return
			}
			writeError(w, status, message)
		}
		if errors.Is(err, callbook.ErrNotFound) {
			writeLookupErr(http.StatusNotFound, "callsign not found")
			return
		}
		if errors.Is(err, callbook.ErrProvidersUnavailable) {
			writeLookupErr(http.StatusServiceUnavailable, "callbook providers temporarily unavailable")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to look up callbook record", "callsign", call, "user_id", userID, "error", err)
		writeLookupErr(http.StatusInternalServerError, "failed to look up callsign")
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (s *server) handleListLocationCredentials(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	locID := strings.TrimSpace(chi.URLParam(r, "locId"))
	if logbookID == "" || locID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and location ID are required")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"credentials": demoLocationCredentials(locID),
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials); !ok {
		return
	}

	if !s.requireStationLocation(w, r, logbookID, locID) {
		return
	}

	var rows []model.StationLocationCredential
	if err := s.deps.DB.WithContext(r.Context()).
		Where("station_location_id = ?", locID).
		Order("provider ASC").
		Find(&rows).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list location credentials", "logbook_id", logbookID, "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load location credentials")
		return
	}

	creds := make([]locationCredentialResponse, 0, len(rows))
	for _, row := range rows {
		creds = append(creds, toLocationCredentialResponse(row))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"credentials": creds,
	})
}

func (s *server) handleUpsertLocationCredential(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	locID := strings.TrimSpace(chi.URLParam(r, "locId"))
	if logbookID == "" || locID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and location ID are required")
		return
	}

	var req upsertLocationCredentialRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if !isValidLocationCredentialProvider(provider) {
		writeError(w, http.StatusBadRequest, "unsupported location credential provider")
		return
	}

	if s.deps.DB == nil {
		now := time.Now().UTC()
		credID, err := id.New()
		if err != nil {
			credID = "01950000-0000-7000-8000-00000000f099"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"credential": locationCredentialResponse{
				ID:                credID,
				StationLocationID: locID,
				Provider:          provider,
				Username:          strings.TrimSpace(req.Username),
				HasSecret:         req.Secret != "",
				EndpointURL:       strings.TrimSpace(req.EndpointURL),
				RealtimeEnabled:   req.RealtimeEnabled,
				CreatedAt:         now,
				UpdatedAt:         now,
			},
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials); !ok {
		return
	}

	if !s.requireStationLocation(w, r, logbookID, locID) {
		return
	}

	now := time.Now().UTC()
	var (
		cred    model.StationLocationCredential
		created bool
	)
	err := s.deps.DB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		err := tx.Where("station_location_id = ? AND provider = ?", locID, provider).First(&cred).Error
		if err == nil {
			cred.Username = strings.TrimSpace(req.Username)
			if req.Secret != "" {
				cred.Secret = req.Secret
			}
			cred.EndpointURL = strings.TrimSpace(req.EndpointURL)
			cred.RealtimeEnabled = req.RealtimeEnabled
			cred.Disabled = false
			cred.DisabledReason = ""
			cred.DisabledAt = nil
			cred.UpdatedAt = now
			return tx.Save(&cred).Error
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		credID, err := id.New()
		if err != nil {
			return err
		}
		cred = model.StationLocationCredential{
			ID:                credID,
			StationLocationID: locID,
			Provider:          provider,
			Username:          strings.TrimSpace(req.Username),
			Secret:            req.Secret,
			EndpointURL:       strings.TrimSpace(req.EndpointURL),
			RealtimeEnabled:   req.RealtimeEnabled,
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		created = true
		return tx.Create(&cred).Error
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to save location credential", "logbook_id", logbookID, "location_id", locID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save location credential")
		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{
		"credential": toLocationCredentialResponse(cred),
	})
}

func (s *server) handleDeleteLocationCredential(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	locID := strings.TrimSpace(chi.URLParam(r, "locId"))
	if logbookID == "" || locID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and location ID are required")
		return
	}

	provider := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	if provider == "" && r.Body != nil {
		var req deleteLocationCredentialRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil {
			provider = strings.ToLower(strings.TrimSpace(req.Provider))
		}
	}
	if !isValidLocationCredentialProvider(provider) {
		writeError(w, http.StatusBadRequest, "unsupported location credential provider")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"station_location_id": locID,
			"provider":            provider,
			"deleted":             true,
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials); !ok {
		return
	}

	if !s.requireStationLocation(w, r, logbookID, locID) {
		return
	}

	res := s.deps.DB.WithContext(r.Context()).
		Where("station_location_id = ? AND provider = ?", locID, provider).
		Delete(&model.StationLocationCredential{})
	if res.Error != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete location credential", "logbook_id", logbookID, "location_id", locID, "provider", provider, "error", res.Error)
		writeError(w, http.StatusInternalServerError, "failed to delete location credential")
		return
	}
	if res.RowsAffected == 0 {
		writeError(w, http.StatusNotFound, "location credential not found")
		return
	}

	if _, err := worker.PruneOrphanedSyncSchedules(
		r.Context(),
		s.deps.DB,
		logbookID,
		worker.ScheduleProviderFromLocationProvider(provider),
	); err != nil {
		s.deps.Logger.WarnContext(r.Context(), "failed to prune orphaned sync schedules after location credential delete", "logbook_id", logbookID, "location_id", locID, "provider", provider, "error", err)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"station_location_id": locID,
		"provider":            provider,
		"deleted":             true,
	})
}

func (s *server) handleSyncUpload(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	provider := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "provider")))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}
	if !syncer.IsSupportedProvider(provider) {
		writeError(w, http.StatusBadRequest, "unsupported sync provider")
		return
	}
	if provider == "dcl" {
		appCfg, err := s.settingsService().Load(r.Context())
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load instance settings for DCL sync check", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to check instance settings")
			return
		}
		if !appCfg.EnableDCL {
			writeError(w, http.StatusForbidden, "DCL sync is disabled by the instance administrator")
			return
		}
	}

	var req struct {
		FullReplace bool `json:"full_replace"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	if req.FullReplace && provider != "hamqth" {
		writeError(w, http.StatusBadRequest, "full_replace is only supported for hamqth")
		return
	}

	if s.deps.DB == nil {
		jobID, err := id.New()
		if err != nil {
			jobID = "01950000-0000-7000-8000-00000000e101"
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"job_id":   jobID,
			"provider": provider,
			"status":   queue.StatusPending,
		})
		return
	}

	_, role, ok := s.requireLogbookMember(w, r, logbookID)
	if !ok {
		return
	}
	if !authz.Can(role, authz.ActionManageCredentials) && !authz.Can(role, authz.ActionLogQSO) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	if s.deps.Queue == nil {
		writeError(w, http.StatusServiceUnavailable, "background job queue is not configured")
		return
	}

	payloadBytes, err := json.Marshal(worker.SyncPayload{
		LogbookID:   logbookID,
		Provider:    provider,
		FullReplace: req.FullReplace,
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to encode sync upload payload", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue sync upload")
		return
	}

	jobID, err := s.deps.Queue.Enqueue(r.Context(), worker.TaskSyncUpload, payloadBytes, queue.EnqueueOptions{})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to enqueue sync upload job", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue sync upload")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id":   jobID,
		"provider": provider,
		"status":   queue.StatusPending,
	})
}

func (s *server) handleSyncDownload(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	provider := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "provider")))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}
	if !syncer.IsSupportedProvider(provider) {
		writeError(w, http.StatusBadRequest, "unsupported sync provider")
		return
	}
	if provider == "dcl" || provider == "eqsl" {
		appCfg, err := s.settingsService().Load(r.Context())
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load instance settings for sync download check", "provider", provider, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to check instance settings")
			return
		}
		if provider == "dcl" && !appCfg.EnableDCL {
			writeError(w, http.StatusForbidden, "DCL sync is disabled by the instance administrator")
			return
		}
		if provider == "eqsl" && !appCfg.EnableEQSLMassDownload {
			writeError(w, http.StatusForbidden, "eQSL mass download is disabled by the instance administrator")
			return
		}
	}
	if !syncer.SupportsDownload(provider) {
		writeError(w, http.StatusBadRequest, "provider does not support confirmation downloads")
		return
	}

	if s.deps.DB == nil {
		jobID, err := id.New()
		if err != nil {
			jobID = "01950000-0000-7000-8000-00000000e102"
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"job_id":   jobID,
			"provider": provider,
			"status":   queue.StatusPending,
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageCredentials); !ok {
		return
	}
	if s.deps.Queue == nil {
		writeError(w, http.StatusServiceUnavailable, "background job queue is not configured")
		return
	}

	var req struct {
		FullReconcile bool `json:"full_reconcile"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	payloadBytes, err := json.Marshal(worker.SyncPayload{
		LogbookID:     logbookID,
		Provider:      provider,
		FullReconcile: req.FullReconcile,
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to encode sync download payload", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue sync download")
		return
	}

	jobID, err := s.deps.Queue.Enqueue(r.Context(), worker.TaskSyncDownload, payloadBytes, queue.EnqueueOptions{})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to enqueue sync download job", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue sync download")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id":   jobID,
		"provider": provider,
		"status":   queue.StatusPending,
	})
}

func (s *server) handleListQSLImages(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
	if logbookID == "" || qsoID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and QSO ID are required")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"images": make([]model.QSLImage, 0),
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionViewLogbook); !ok {
		return
	}
	if !s.requireQSOInLogbook(w, r, logbookID, qsoID) {
		return
	}

	var images []model.QSLImage
	if err := s.deps.DB.WithContext(r.Context()).
		Where("logbook_id = ? AND qso_id = ?", logbookID, qsoID).
		Order("created_at ASC").
		Find(&images).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list QSL images", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load QSL images")
		return
	}
	if images == nil {
		images = make([]model.QSLImage, 0)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"images": images,
	})
}

func (s *server) handleUploadQSLImage(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
	if logbookID == "" || qsoID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and QSO ID are required")
		return
	}

	if s.deps.DB != nil {
		_, role, ok := s.requireLogbookMember(w, r, logbookID)
		if !ok {
			return
		}
		if !authz.Can(role, authz.ActionEditAnyQSO) && !authz.Can(role, authz.ActionEditOwnQSO) && !authz.Can(role, authz.ActionLogQSO) {
			writeError(w, http.StatusForbidden, "insufficient permissions")
			return
		}
		if s.deps.Blobs == nil {
			writeError(w, http.StatusServiceUnavailable, "object storage is not configured")
			return
		}
		if !s.requireQSOInLogbook(w, r, logbookID, qsoID) {
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxQSLImageUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(maxQSLImageUploadBytes); err != nil {
		writeError(w, http.StatusBadRequest, "failed to parse multipart upload")
		return
	}

	side := strings.ToLower(strings.TrimSpace(r.FormValue("side")))
	if side == "" {
		side = "front"
	}
	if side != "front" && side != "back" {
		writeError(w, http.StatusBadRequest, "side must be front or back")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file upload field is required")
		return
	}
	defer func() {
		_ = file.Close()
	}()

	imgBytes, err := io.ReadAll(io.LimitReader(file, maxQSLImageUploadBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read uploaded file")
		return
	}
	if len(imgBytes) == 0 {
		writeError(w, http.StatusBadRequest, "uploaded file is empty")
		return
	}
	if len(imgBytes) > maxQSLImageUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "image file exceeds 10 MiB limit")
		return
	}

	contentType := http.DetectContentType(imgBytes)
	ext, ok := validQSLImageExt(contentType)
	if !ok {
		writeError(w, http.StatusBadRequest, "file must be a JPEG, PNG, GIF, or WebP image")
		return
	}

	imgID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate QSL image ID", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to store QSL image")
		return
	}

	filename := strings.TrimSpace(filepath.Base(header.Filename))
	if filename == "" || filename == "." || filename == "/" {
		filename = fmt.Sprintf("qsl-%s-%s%s", qsoID, side, ext)
	}
	blobKey := fmt.Sprintf("qsl/%s/%s%s", logbookID, imgID, ext)
	now := time.Now().UTC()

	if s.deps.DB == nil {
		writeJSON(w, http.StatusCreated, map[string]any{
			"image": model.QSLImage{
				ID:          imgID,
				QSOID:       qsoID,
				LogbookID:   logbookID,
				Source:      qslImageSourceManual,
				Side:        side,
				BlobKey:     blobKey,
				Filename:    filename,
				ContentType: contentType,
				Size:        int64(len(imgBytes)),
				CreatedAt:   now,
			},
		})
		return
	}

	meta, err := s.deps.Blobs.Put(r.Context(), blobstore.NamespaceUploads, blobKey, bytes.NewReader(imgBytes), blobstore.PutOptions{
		ContentType: contentType,
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to store QSL image blob", "logbook_id", logbookID, "qso_id", qsoID, "blob_key", blobKey, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to store QSL image")
		return
	}

	record := model.QSLImage{
		ID:          imgID,
		QSOID:       qsoID,
		LogbookID:   logbookID,
		Source:      qslImageSourceManual,
		Side:        side,
		BlobKey:     blobKey,
		Filename:    filename,
		ContentType: meta.ContentType,
		Size:        meta.Size,
		CreatedAt:   now,
	}
	if err := s.deps.DB.WithContext(r.Context()).Create(&record).Error; err != nil {
		if delErr := s.deps.Blobs.Delete(r.Context(), blobstore.NamespaceUploads, blobKey); delErr != nil && !errors.Is(delErr, blobstore.ErrNotFound) {
			s.deps.Logger.WarnContext(r.Context(), "failed to clean up QSL image blob after DB error", "blob_key", blobKey, "error", delErr)
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to save QSL image record", "logbook_id", logbookID, "qso_id", qsoID, "image_id", imgID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to save QSL image")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"image": record,
	})
}

func (s *server) handleFetchEQSLImage(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
	if logbookID == "" || qsoID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and QSO ID are required")
		return
	}

	if s.deps.DB == nil {
		jobID, err := id.New()
		if err != nil {
			jobID = "01950000-0000-7000-8000-00000000e103"
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"job_id": jobID,
			"status": queue.StatusPending,
		})
		return
	}

	_, role, ok := s.requireLogbookMember(w, r, logbookID)
	if !ok {
		return
	}
	if !authz.Can(role, authz.ActionManageCredentials) && !authz.Can(role, authz.ActionLogQSO) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	if !s.requireQSOInLogbook(w, r, logbookID, qsoID) {
		return
	}
	if s.deps.Queue == nil {
		writeError(w, http.StatusServiceUnavailable, "background job queue is not configured")
		return
	}

	payloadBytes, err := json.Marshal(worker.EQSLImagePayload{
		LogbookID: logbookID,
		QSOID:     qsoID,
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to encode eQSL image fetch payload", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue eQSL image fetch")
		return
	}

	jobID, err := s.deps.Queue.Enqueue(r.Context(), worker.TaskEQSLFetchImage, payloadBytes, queue.EnqueueOptions{})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to enqueue eQSL image fetch job", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue eQSL image fetch")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id": jobID,
		"status": queue.StatusPending,
	})
}

func (s *server) handleGetQSLImage(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
	imgID := strings.TrimSpace(chi.URLParam(r, "imgId"))
	if logbookID == "" || qsoID == "" || imgID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID, QSO ID, and image ID are required")
		return
	}

	if s.deps.DB == nil {
		writeError(w, http.StatusNotFound, "QSL image not found")
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionViewLogbook); !ok {
		return
	}
	if s.deps.Blobs == nil {
		writeError(w, http.StatusServiceUnavailable, "object storage is not configured")
		return
	}

	var img model.QSLImage
	if err := s.deps.DB.WithContext(r.Context()).
		Where("id = ? AND qso_id = ? AND logbook_id = ?", imgID, qsoID, logbookID).
		First(&img).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "QSL image not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load QSL image metadata", "logbook_id", logbookID, "qso_id", qsoID, "image_id", imgID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load QSL image")
		return
	}

	rc, meta, err := s.deps.Blobs.Get(r.Context(), blobstore.NamespaceUploads, img.BlobKey)
	if err != nil {
		if errors.Is(err, blobstore.ErrNotFound) {
			writeError(w, http.StatusNotFound, "QSL image not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to read QSL image blob", "logbook_id", logbookID, "qso_id", qsoID, "image_id", imgID, "blob_key", img.BlobKey, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to read QSL image")
		return
	}
	defer func() {
		if closeErr := rc.Close(); closeErr != nil {
			s.deps.Logger.WarnContext(r.Context(), "failed to close QSL image stream", "image_id", imgID, "error", closeErr)
		}
	}()

	contentType := strings.TrimSpace(img.ContentType)
	if contentType == "" {
		contentType = strings.TrimSpace(meta.ContentType)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, rc); err != nil {
		s.deps.Logger.WarnContext(r.Context(), "failed to stream QSL image response", "image_id", imgID, "error", err)
	}
}

func (s *server) handleDeleteQSLImage(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
	imgID := strings.TrimSpace(chi.URLParam(r, "imgId"))
	if logbookID == "" || qsoID == "" || imgID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID, QSO ID, and image ID are required")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      imgID,
			"deleted": true,
		})
		return
	}

	_, role, ok := s.requireLogbookMember(w, r, logbookID)
	if !ok {
		return
	}
	if !authz.Can(role, authz.ActionDeleteQSO) && !authz.Can(role, authz.ActionEditAnyQSO) && !authz.Can(role, authz.ActionEditOwnQSO) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}

	var img model.QSLImage
	if err := s.deps.DB.WithContext(r.Context()).
		Where("id = ? AND qso_id = ? AND logbook_id = ?", imgID, qsoID, logbookID).
		First(&img).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "QSL image not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load QSL image for delete", "logbook_id", logbookID, "qso_id", qsoID, "image_id", imgID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete QSL image")
		return
	}

	if s.deps.Blobs != nil {
		if err := s.deps.Blobs.Delete(r.Context(), blobstore.NamespaceUploads, img.BlobKey); err != nil && !errors.Is(err, blobstore.ErrNotFound) {
			s.deps.Logger.ErrorContext(r.Context(), "failed to delete QSL image blob", "logbook_id", logbookID, "qso_id", qsoID, "image_id", imgID, "blob_key", img.BlobKey, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to delete QSL image")
			return
		}
	}

	if err := s.deps.DB.WithContext(r.Context()).
		Where("id = ? AND qso_id = ? AND logbook_id = ?", imgID, qsoID, logbookID).
		Delete(&model.QSLImage{}).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete QSL image record", "logbook_id", logbookID, "qso_id", qsoID, "image_id", imgID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete QSL image")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      imgID,
		"deleted": true,
	})
}

func (s *server) requireStationLocation(w http.ResponseWriter, r *http.Request, logbookID, locID string) bool {
	var link model.LogbookStationLocation
	if err := s.deps.DB.WithContext(r.Context()).
		Select("id").
		Where("station_location_id = ? AND logbook_id = ?", locID, logbookID).
		First(&link).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "station location not found")
			return false
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to verify station location", "logbook_id", logbookID, "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to verify station location")
		return false
	}
	return true
}

func (s *server) requireQSOInLogbook(w http.ResponseWriter, r *http.Request, logbookID, qsoID string) bool {
	var q model.QSO
	if err := s.deps.DB.WithContext(r.Context()).
		Select("id").
		Where("id = ? AND logbook_id = ?", qsoID, logbookID).
		First(&q).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "QSO not found")
			return false
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to verify QSO", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to verify QSO")
		return false
	}
	return true
}

func validQSLImageExt(contentType string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(contentType)) {
	case "image/jpeg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	case "image/gif":
		return ".gif", true
	case "image/webp":
		return ".webp", true
	default:
		return "", false
	}
}
