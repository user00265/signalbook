package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/qso"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/syncer"
	"github.com/user00265/signalbook/internal/worker"
)

const (
	maxADIFUploadBytes    = 64 << 20 // 64 MiB
	adifMultipartMemBytes = 32 << 20 // 32 MiB
	adifUploadTTL         = 24 * time.Hour
)

func (s *server) requireQSOService(w http.ResponseWriter) bool {
	if s.deps.QSOs == nil {
		writeError(w, http.StatusServiceUnavailable, "QSO service is not configured")
		return false
	}
	return true
}

func (s *server) handleListQSOs(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		s.handleDemoLogbookListQSOs(w, r, logbookID)
		return
	}
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionViewLogbook); !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	q := r.URL.Query()
	filter := qso.ListFilter{
		LogbookID:         logbookID,
		StationLocationID: strings.TrimSpace(q.Get("station_location_id")),
		Search:            strings.TrimSpace(q.Get("search")),
		Band:      strings.TrimSpace(q.Get("band")),
		Mode:      strings.TrimSpace(q.Get("mode")),
		CursorID:  strings.TrimSpace(q.Get("cursor_id")),
	}

	if rawCursorTime := strings.TrimSpace(q.Get("cursor_time")); rawCursorTime != "" {
		t, err := parseQueryTimeUTC(rawCursorTime)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid cursor_time format")
			return
		}
		filter.CursorTime = &t
	}

	if rawConfirmed := strings.TrimSpace(q.Get("qsl_confirmed")); rawConfirmed != "" {
		b, err := strconv.ParseBool(rawConfirmed)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid qsl_confirmed value")
			return
		}
		filter.QSLConfirmed = b
	}

	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "invalid limit value")
			return
		}
		filter.Limit = n
	}

	res, err := s.deps.QSOs.List(r.Context(), filter)
	if err != nil {
		if errors.Is(err, qso.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to list QSOs", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load QSOs")
		return
	}

	items := res.Items
	if items == nil {
		items = make([]model.QSO, 0)
	}
	s.attachQSOActivity(r.Context(), items)

	writeJSON(w, http.StatusOK, map[string]any{
		"items":            items,
		"has_more":         res.HasMore,
		"next_cursor_time": res.NextCursorTime,
		"next_cursor_id":   res.NextCursorID,
	})
}

func (s *server) attachQSOActivity(ctx context.Context, items []model.QSO) {
	if s.deps.RefData == nil || len(items) == 0 {
		return
	}
	calls := make([]string, 0, len(items))
	for i := range items {
		if c := strings.TrimSpace(items[i].Call); c != "" {
			calls = append(calls, c)
		}
	}
	if len(calls) == 0 {
		return
	}
	actMap, err := s.deps.RefData.LookupActivities(ctx, calls)
	if err != nil {
		s.deps.Logger.WarnContext(ctx, "failed to load QSO service activity", "error", err)
		return
	}
	for i := range items {
		key := strings.ToUpper(strings.TrimSpace(items[i].Call))
		if act, ok := actMap[key]; ok {
			items[i].Activity = act
		}
	}
}

type qsoRequest struct {
	model.QSO
	ExplicitEquipment bool `json:"explicit_equipment"`
}

func (s *server) handleCreateQSO(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		s.handleDemoLogbookCreateQSO(w, r, logbookID)
		return
	}
	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionLogQSO)
	if !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	var req qsoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid QSO payload")
		return
	}
	input := req.QSO
	input.RadioID = normalizeOptionalID(input.RadioID)
	input.AntennaID = normalizeOptionalID(input.AntennaID)

	if s.deps.Settings != nil {
		modes, err := s.deps.Settings.ListModes(r.Context())
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load configured modes for QSO validation", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate QSO mode")
			return
		}
		if isModeDisabled(modes, input.Mode, input.Submode) {
			writeError(w, http.StatusBadRequest, "mode is disabled by the instance administrator")
			return
		}
	}

	if input.RadioID != nil || input.AntennaID != nil {
		var lb model.Logbook
		if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", logbookID).First(&lb).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeError(w, http.StatusNotFound, "logbook not found")
				return
			}
			s.deps.Logger.ErrorContext(r.Context(), "failed to load logbook for QSO equipment validation", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate QSO equipment")
			return
		}
		validationErr, err := s.validateEquipmentVisibleForQSO(r.Context(), lb, userID, input.RadioID, input.AntennaID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate QSO equipment", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate QSO equipment")
			return
		}
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
	}

	input.LogbookID = logbookID

	if strings.TrimSpace(input.Operator) == "" {
		callsign, err := s.loadUserActiveCallsign(r.Context(), userID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load operator active callsign", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to resolve operator callsign")
			return
		}
		input.Operator = callsign
	}

	if strings.TrimSpace(input.StationLocationID) == "" {
		locID, err := s.defaultLocationID(r.Context(), logbookID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to resolve default station location", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to resolve station location")
			return
		}
		input.StationLocationID = locID
	}

	saved, action, err := s.deps.QSOs.Upsert(r.Context(), &input, qso.UpsertOptions{
		SkipLocationEquipmentDefaults: req.ExplicitEquipment,
	})
	if err != nil {
		switch {
		case errors.Is(err, qso.ErrInvalidInput), errors.Is(err, qso.ErrStationLocationNotFound):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to upsert QSO", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to save QSO")
		}
		return
	}

	savedSlice := []model.QSO{saved}
	s.attachQSOActivity(r.Context(), savedSlice)
	saved = savedSlice[0]

	status := http.StatusOK
	if action == qso.ActionAdded {
		status = http.StatusCreated
		s.enqueueRealtimeQSOIfEnabled(r.Context(), logbookID, saved)
	}
	writeJSON(w, status, map[string]any{
		"qso":    saved,
		"action": action,
	})
}

func (s *server) hasRealtimeSyncEnabled(ctx context.Context, logbookID, stationLocationID string) bool {
	if s.deps.Queue == nil || s.deps.DB == nil {
		return false
	}
	if locID := strings.TrimSpace(stationLocationID); locID != "" {
		var credCount int64
		if err := s.deps.DB.WithContext(ctx).
			Model(&model.StationLocationCredential{}).
			Where("station_location_id = ? AND realtime_enabled = ? AND disabled = ?", locID, true, false).
			Count(&credCount).Error; err == nil && credCount > 0 {
			return true
		}
	}
	if lbID := strings.TrimSpace(logbookID); lbID != "" {
		var linkCount int64
		if err := s.deps.DB.WithContext(ctx).
			Model(&model.LogbookProviderLink{}).
			Where("logbook_id = ? AND realtime_enabled = ?", lbID, true).
			Count(&linkCount).Error; err == nil && linkCount > 0 {
			return true
		}
	}
	return false
}

// enqueueRealtimeQSOIfEnabled schedules a background per-QSO realtime push when the
// QSO's station location or logbook has at least one realtime-enabled credential or link.
// Bulk imports (ADIF, SimpleFLE, CLI) do not call this and use scheduled batch uploaders instead.
func (s *server) enqueueRealtimeQSOIfEnabled(ctx context.Context, logbookID string, saved model.QSO) {
	if !s.hasRealtimeSyncEnabled(ctx, logbookID, saved.StationLocationID) {
		return
	}
	payload, err := json.Marshal(worker.RealtimeQSOPayload{
		LogbookID: logbookID,
		QSOID:     saved.ID,
	})
	if err != nil {
		return
	}
	if _, err := s.deps.Queue.Enqueue(ctx, worker.TaskSyncRealtimeQSO, payload, queue.EnqueueOptions{
		MaxAttempts: 3,
	}); err != nil {
		s.deps.Logger.WarnContext(ctx, "failed to enqueue realtime QSO sync job",
			"logbook_id", logbookID,
			"qso_id", saved.ID,
			"error", err,
		)
	}
}

func (s *server) enqueueRealtimeUpdateIfEnabled(ctx context.Context, logbookID string, updated model.QSO, prior syncer.QSOSnapshot) {
	if !s.hasRealtimeSyncEnabled(ctx, logbookID, updated.StationLocationID) {
		return
	}
	payload, err := json.Marshal(worker.UpdateQSOPayload{
		LogbookID: logbookID,
		QSOID:     updated.ID,
		Prior:     prior,
	})
	if err != nil {
		return
	}
	if _, err := s.deps.Queue.Enqueue(ctx, worker.TaskSyncUpdateQSO, payload, queue.EnqueueOptions{
		MaxAttempts: 3,
	}); err != nil {
		s.deps.Logger.WarnContext(ctx, "failed to enqueue remote QSO update job",
			"logbook_id", logbookID,
			"qso_id", updated.ID,
			"error", err,
		)
	}
}

func (s *server) enqueueRealtimeDeleteIfEnabled(ctx context.Context, snap syncer.QSOSnapshot) {
	if !s.hasRealtimeSyncEnabled(ctx, snap.LogbookID, snap.StationLocationID) {
		return
	}
	payload, err := json.Marshal(worker.DeleteQSOPayload{
		Snapshot: snap,
	})
	if err != nil {
		return
	}
	if _, err := s.deps.Queue.Enqueue(ctx, worker.TaskSyncDeleteQSO, payload, queue.EnqueueOptions{
		MaxAttempts: 3,
	}); err != nil {
		s.deps.Logger.WarnContext(ctx, "failed to enqueue remote QSO delete job",
			"logbook_id", snap.LogbookID,
			"qso_id", snap.ID,
			"error", err,
		)
	}
}

func (s *server) handleGetQSO(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
		if qsoID == "" {
			writeError(w, http.StatusBadRequest, "QSO ID is required")
			return
		}
		for _, item := range demoQSOFixtures() {
			if item.ID == qsoID && (logbookID == "" || item.LogbookID == logbookID) {
				writeJSON(w, http.StatusOK, map[string]any{"qso": item})
				return
			}
		}
		writeError(w, http.StatusNotFound, "QSO not found")
		return
	}
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionViewLogbook); !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
	if qsoID == "" {
		writeError(w, http.StatusBadRequest, "QSO ID is required")
		return
	}

	item, err := s.deps.QSOs.Get(r.Context(), logbookID, qsoID)
	if err != nil {
		if errors.Is(err, qso.ErrNotFound) {
			writeError(w, http.StatusNotFound, "QSO not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to get QSO", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load QSO")
		return
	}

	itemSlice := []model.QSO{item}
	s.attachQSOActivity(r.Context(), itemSlice)
	item = itemSlice[0]

	writeJSON(w, http.StatusOK, map[string]any{
		"qso": item,
	})
}

func (s *server) handleUpdateQSO(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		s.handleDemoLogbookUpdateQSO(w, r, logbookID)
		return
	}
	userID, role, ok := s.requireLogbookMember(w, r, logbookID)
	if !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
	if qsoID == "" {
		writeError(w, http.StatusBadRequest, "QSO ID is required")
		return
	}

	existing, err := s.deps.QSOs.Get(r.Context(), logbookID, qsoID)
	if err != nil {
		if errors.Is(err, qso.ErrNotFound) {
			writeError(w, http.StatusNotFound, "QSO not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load QSO for update", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load QSO")
		return
	}

	if !authz.Can(role, authz.ActionEditAnyQSO) {
		if !authz.Can(role, authz.ActionEditOwnQSO) {
			writeError(w, http.StatusForbidden, "insufficient permissions")
			return
		}
		operatorCall, err := s.loadUserActiveCallsign(r.Context(), userID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to load operator callsign for edit check", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to verify permissions")
			return
		}
		if operatorCall == "" || !strings.EqualFold(existing.Operator, operatorCall) {
			writeError(w, http.StatusForbidden, "insufficient permissions")
			return
		}
	}

	var req qsoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid QSO payload")
		return
	}
	patch := req.QSO
	patch.RadioID = normalizeOptionalID(patch.RadioID)
	patch.AntennaID = normalizeOptionalID(patch.AntennaID)

	var radioToValidate, antennaToValidate *string
	if patch.RadioID != nil && !equalStringPtr(patch.RadioID, existing.RadioID) {
		radioToValidate = patch.RadioID
	}
	if patch.AntennaID != nil && !equalStringPtr(patch.AntennaID, existing.AntennaID) {
		antennaToValidate = patch.AntennaID
	}
	if radioToValidate != nil || antennaToValidate != nil {
		var lb model.Logbook
		if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", logbookID).First(&lb).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeError(w, http.StatusNotFound, "logbook not found")
				return
			}
			s.deps.Logger.ErrorContext(r.Context(), "failed to load logbook for QSO equipment validation", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate QSO equipment")
			return
		}
		validationErr, err := s.validateEquipmentVisibleForQSO(r.Context(), lb, userID, radioToValidate, antennaToValidate)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate QSO equipment", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate QSO equipment")
			return
		}
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
	}

	prior := syncer.SnapshotFromQSO(existing)
	updated, err := s.deps.QSOs.Update(r.Context(), logbookID, qsoID, &patch)
	if err != nil {
		switch {
		case errors.Is(err, qso.ErrNotFound):
			writeError(w, http.StatusNotFound, "QSO not found")
		case errors.Is(err, qso.ErrInvalidInput), errors.Is(err, qso.ErrStationLocationNotFound):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to update QSO", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to update QSO")
		}
		return
	}

	s.enqueueRealtimeUpdateIfEnabled(r.Context(), logbookID, updated, prior)

	updatedSlice := []model.QSO{updated}
	s.attachQSOActivity(r.Context(), updatedSlice)
	updated = updatedSlice[0]

	writeJSON(w, http.StatusOK, map[string]any{
		"qso": updated,
	})
}

func (s *server) handleDeleteQSO(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
		if qsoID == "" {
			writeError(w, http.StatusBadRequest, "QSO ID is required")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      qsoID,
			"deleted": true,
		})
		return
	}
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionDeleteQSO); !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
	if qsoID == "" {
		writeError(w, http.StatusBadRequest, "QSO ID is required")
		return
	}

	existing, err := s.deps.QSOs.Get(r.Context(), logbookID, qsoID)
	if err != nil {
		if errors.Is(err, qso.ErrNotFound) {
			writeError(w, http.StatusNotFound, "QSO not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to load QSO for delete", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete QSO")
		return
	}

	if err := s.deps.QSOs.Delete(r.Context(), logbookID, qsoID); err != nil {
		if errors.Is(err, qso.ErrNotFound) {
			writeError(w, http.StatusNotFound, "QSO not found")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to delete QSO", "logbook_id", logbookID, "qso_id", qsoID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete QSO")
		return
	}

	s.enqueueRealtimeDeleteIfEnabled(r.Context(), syncer.SnapshotFromQSO(existing))

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      qsoID,
		"deleted": true,
	})
}

type moveQSOsRequest struct {
	QSOIDs                  []string `json:"qso_ids"`
	TargetLogbookID         string   `json:"target_logbook_id"`
	TargetStationLocationID string   `json:"target_station_location_id"`
}

func (s *server) handleMoveQSOs(w http.ResponseWriter, r *http.Request) {
	sourceLogbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if sourceLogbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	var req moveQSOsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	targetLogbookID := strings.TrimSpace(req.TargetLogbookID)
	if targetLogbookID == "" {
		writeError(w, http.StatusBadRequest, "target_logbook_id is required")
		return
	}
	if len(req.QSOIDs) == 0 {
		writeError(w, http.StatusBadRequest, "qso_ids must not be empty")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"moved":             len(req.QSOIDs),
			"target_logbook_id": targetLogbookID,
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, sourceLogbookID, authz.ActionDeleteQSO); !ok {
		return
	}
	if _, _, ok := s.requireLogbookRole(w, r, targetLogbookID, authz.ActionLogQSO); !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	moved, err := s.deps.QSOs.Move(
		r.Context(),
		sourceLogbookID,
		targetLogbookID,
		req.TargetStationLocationID,
		req.QSOIDs,
	)
	if err != nil {
		switch {
		case errors.Is(err, qso.ErrInvalidInput), errors.Is(err, qso.ErrStationLocationNotFound):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			s.deps.Logger.ErrorContext(
				r.Context(),
				"failed to move QSOs between logbooks",
				"source_logbook_id", sourceLogbookID,
				"target_logbook_id", targetLogbookID,
				"error", err,
			)
			writeError(w, http.StatusInternalServerError, "failed to move QSOs")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"moved":             moved,
		"target_logbook_id": targetLogbookID,
	})
}

func (s *server) handleBulkEditQSOs(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{"updated": 0})
		return
	}
	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionEditAnyQSO)
	if !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	var req struct {
		QSOIDs                 []string `json:"qso_ids"`
		StationLocationID      string   `json:"station_location_id"`
		ReapplyStationSnapshot bool     `json:"reapply_station_snapshot"`
		RadioID                *string  `json:"radio_id"`
		MyRig                  *string  `json:"my_rig"`
		AntennaID              *string  `json:"antenna_id"`
		MyAntenna              *string  `json:"my_antenna"`
		PowerWatts             *float64 `json:"power_watts"`
		PropMode               *string  `json:"prop_mode"`
		ContestID              *string  `json:"contest_id"`
		MyPOTARef              *string  `json:"my_pota_ref"`
		MySOTARef              *string  `json:"my_sota_ref"`
		MyWWFFRef              *string  `json:"my_wwff_ref"`
		QSLAction              string   `json:"qsl_action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	patch := qso.BulkPatch{
		StationLocationID:      strings.TrimSpace(req.StationLocationID),
		ReapplyStationSnapshot: req.ReapplyStationSnapshot,
		PowerWatts:             req.PowerWatts,
		PropMode:               req.PropMode,
		ContestID:              req.ContestID,
		MyPOTARef:              req.MyPOTARef,
		MySOTARef:              req.MySOTARef,
		MyWWFFRef:              req.MyWWFFRef,
		QSLAction:              strings.TrimSpace(req.QSLAction),
	}

	var validateRadioID, validateAntennaID *string
	if req.RadioID != nil || req.MyRig != nil {
		patch.SetRadio = true
		if req.RadioID != nil {
			if trimmed := strings.TrimSpace(*req.RadioID); trimmed != "" {
				patch.RadioID = &trimmed
				validateRadioID = &trimmed
			}
		}
		if req.MyRig != nil {
			patch.MyRig = strings.TrimSpace(*req.MyRig)
		}
	}
	if req.AntennaID != nil || req.MyAntenna != nil {
		patch.SetAntenna = true
		if req.AntennaID != nil {
			if trimmed := strings.TrimSpace(*req.AntennaID); trimmed != "" {
				patch.AntennaID = &trimmed
				validateAntennaID = &trimmed
			}
		}
		if req.MyAntenna != nil {
			patch.MyAntenna = strings.TrimSpace(*req.MyAntenna)
		}
	}

	if validateRadioID != nil || validateAntennaID != nil {
		var lb model.Logbook
		if err := s.deps.DB.WithContext(r.Context()).Where("id = ?", logbookID).First(&lb).Error; err != nil {
			writeError(w, http.StatusNotFound, "logbook not found")
			return
		}
		validationErr, err := s.validateEquipmentVisibleForQSO(r.Context(), lb, userID, validateRadioID, validateAntennaID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to validate bulk QSO equipment", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to validate equipment")
			return
		}
		if validationErr != "" {
			writeError(w, http.StatusBadRequest, validationErr)
			return
		}
		if validateRadioID != nil {
			var radioRow model.Radio
			if err := s.deps.DB.WithContext(r.Context()).Select("name").Where("id = ?", *validateRadioID).First(&radioRow).Error; err == nil {
				patch.MyRig = radioRow.Name
			}
		}
		if validateAntennaID != nil {
			var antRow model.Antenna
			if err := s.deps.DB.WithContext(r.Context()).Select("name").Where("id = ?", *validateAntennaID).First(&antRow).Error; err == nil {
				patch.MyAntenna = antRow.Name
			}
		}
	}

	updated, err := s.deps.QSOs.BulkUpdate(r.Context(), logbookID, req.QSOIDs, patch)
	if err != nil {
		switch {
		case errors.Is(err, qso.ErrInvalidInput), errors.Is(err, qso.ErrStationLocationNotFound):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			s.deps.Logger.ErrorContext(r.Context(), "failed to bulk update QSOs", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to update selected QSOs")
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"updated": updated,
	})
}

func (s *server) handleExportSelectedADIF(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionExportADIF); !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	var req struct {
		QSOIDs []string `json:"qso_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var buf bytes.Buffer
	exported, err := s.deps.QSOs.ExportSelectedADIF(r.Context(), logbookID, req.QSOIDs, &buf, s.deps.Version)
	if err != nil {
		if errors.Is(err, qso.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to export selected QSOs as ADIF", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to export selected QSOs")
		return
	}

	filename := fmt.Sprintf("signalbook-selected-%d.adi", exported)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (s *server) handleImportADIF(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		s.handleDemoImport(w, r)
		return
	}
	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionImportADIF)
	if !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxADIFUploadBytes)
	if err := r.ParseMultipartForm(adifMultipartMemBytes); err != nil {
		writeError(w, http.StatusBadRequest, "failed to parse multipart upload")
		return
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file upload field is required")
		return
	}
	defer func() {
		_ = file.Close()
	}()

	locID := strings.TrimSpace(r.FormValue("station_location_id"))
	if locID == "" {
		locID, err = s.defaultLocationID(r.Context(), logbookID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to resolve default station location for ADIF import", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to resolve station location")
			return
		}
	}
	if locID == "" {
		writeError(w, http.StatusBadRequest, "station_location_id is required")
		return
	}

	var locCount int64
	if err := s.deps.DB.WithContext(r.Context()).
		Model(&model.LogbookStationLocation{}).
		Where("station_location_id = ? AND logbook_id = ?", locID, logbookID).
		Count(&locCount).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to verify station location for ADIF import", "logbook_id", logbookID, "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to verify station location")
		return
	}
	if locCount == 0 {
		writeError(w, http.StatusBadRequest, "station location not found in this logbook")
		return
	}

	operatorCall, err := s.loadUserActiveCallsign(r.Context(), userID)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to load operator callsign for ADIF import", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to resolve operator callsign")
		return
	}

	markUploaded := parseMarkUploadedForm(r)
	ignoreDupesRaw := strings.ToLower(strings.TrimSpace(r.FormValue("ignore_duplicates")))
	skipDedupe := ignoreDupesRaw == "0" || ignoreDupesRaw == "false" || ignoreDupesRaw == "no"
	syncParam := strings.TrimSpace(r.URL.Query().Get("sync"))
	modeParam := strings.TrimSpace(r.FormValue("mode"))
	if syncParam == "1" || strings.EqualFold(syncParam, "true") || strings.EqualFold(modeParam, "sync") {
		report, err := s.deps.QSOs.ImportADIF(r.Context(), logbookID, locID, operatorCall, file, qso.ImportOptions{
			MarkUploaded:   markUploaded,
			ImporterUserID: userID,
			SkipDedupe:     skipDedupe,
		})
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "inline ADIF import failed", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, report)
		return
	}

	if s.deps.Blobs == nil || s.deps.Queue == nil {
		writeError(w, http.StatusServiceUnavailable, "background import queue or blob storage is not configured")
		return
	}

	uploadID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate ADIF upload ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to stage ADIF upload")
		return
	}

	blobKey := fmt.Sprintf("adif/%s/%s.adi", logbookID, uploadID)
	expiresAt := time.Now().UTC().Add(adifUploadTTL)
	if _, err := s.deps.Blobs.Put(r.Context(), blobstore.NamespaceUploads, blobKey, file, blobstore.PutOptions{
		ContentType: "text/plain; charset=utf-8",
		ExpiresAt:   &expiresAt,
	}); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to store staged ADIF upload", "logbook_id", logbookID, "blob_key", blobKey, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to store ADIF upload")
		return
	}

	payloadBytes, err := json.Marshal(worker.ADIFImportPayload{
		LogbookID:         logbookID,
		StationLocationID: locID,
		OperatorCallsign:  operatorCall,
		UserID:            userID,
		ImporterUserID:    userID,
		BlobNamespace:     string(blobstore.NamespaceUploads),
		BlobKey:           blobKey,
		MarkUploaded:      markUploaded,
		SkipDedupe:        skipDedupe,
	})
	if err != nil {
		_ = s.deps.Blobs.Delete(r.Context(), blobstore.NamespaceUploads, blobKey)
		s.deps.Logger.ErrorContext(r.Context(), "failed to encode ADIF import job payload", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue ADIF import")
		return
	}

	jobID, err := s.deps.Queue.Enqueue(r.Context(), worker.TaskADIFImport, payloadBytes, queue.EnqueueOptions{})
	if err != nil {
		_ = s.deps.Blobs.Delete(r.Context(), blobstore.NamespaceUploads, blobKey)
		s.deps.Logger.ErrorContext(r.Context(), "failed to enqueue ADIF import job", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue ADIF import")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id": jobID,
		"status": queue.StatusPending,
	})
}

func parseMarkUploadedForm(r *http.Request) []string {
	var rawVals []string
	if r.MultipartForm != nil {
		rawVals = append(rawVals, r.MultipartForm.Value["mark_uploaded"]...)
	} else if r.Form != nil {
		rawVals = append(rawVals, r.Form["mark_uploaded"]...)
	}
	if len(rawVals) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(rawVals))
	out := make([]string, 0, len(rawVals))
	for _, entry := range rawVals {
		for _, part := range strings.Split(entry, ",") {
			svc := strings.ToLower(strings.TrimSpace(part))
			if svc == "" {
				continue
			}
			if _, dup := seen[svc]; dup {
				continue
			}
			seen[svc] = struct{}{}
			out = append(out, svc)
		}
	}
	return out
}

func isAllPersonalExportScope(r *http.Request) bool {
	q := r.URL.Query()
	if strings.EqualFold(strings.TrimSpace(q.Get("scope")), "all_personal") {
		return true
	}
	raw := strings.TrimSpace(q.Get("personal_scope"))
	return raw == "1" || strings.EqualFold(raw, "true")
}

func (s *server) resolveExportLogbookIDs(w http.ResponseWriter, r *http.Request, logbookID string) ([]string, bool) {
	if !isAllPersonalExportScope(r) {
		if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionExportADIF); !ok {
			return nil, false
		}
		return []string{logbookID}, true
	}

	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return nil, false
	}

	type memberLogbook struct {
		LogbookID string
		Role      string
	}
	var rows []memberLogbook
	err := s.deps.DB.WithContext(r.Context()).
		Table("logbook_members").
		Select("logbook_members.logbook_id, logbook_members.role").
		Joins("JOIN logbooks ON logbooks.id = logbook_members.logbook_id").
		Where("logbook_members.user_id = ? AND logbooks.is_club = ?", userID, false).
		Order("logbooks.created_at ASC").
		Scan(&rows).Error
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to resolve personal export logbooks", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to resolve export scope")
		return nil, false
	}

	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if authz.Can(row.Role, authz.ActionExportADIF) {
			ids = append(ids, row.LogbookID)
		}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusForbidden, "no exportable personal logbooks found")
		return nil, false
	}
	return ids, true
}

func (s *server) parseExportScope(w http.ResponseWriter, r *http.Request, logbookID string) (model.QSOScope, bool) {
	logbookIDs, ok := s.resolveExportLogbookIDs(w, r, logbookID)
	if !ok {
		return model.QSOScope{}, false
	}
	startPtr, endPtr, ok := parseOptionalTimeRange(w, r)
	if !ok {
		return model.QSOScope{}, false
	}
	q := r.URL.Query()
	return model.QSOScope{
		LogbookIDs:        logbookIDs,
		StationLocationID: strings.TrimSpace(q.Get("station_location_id")),
		StationCallsign:   strings.ToUpper(strings.TrimSpace(q.Get("station_callsign"))),
		Start:             startPtr,
		End:               endPtr,
	}, true
}

func (s *server) handleExportADIF(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		if isAllPersonalExportScope(r) {
			logbookID = ""
		}
		s.handleDemoLogbookExportADIF(w, r, logbookID)
		return
	}
	scope, ok := s.parseExportScope(w, r, logbookID)
	if !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook.adi"`)
	w.WriteHeader(http.StatusOK)

	if _, err := s.deps.QSOs.ExportADIF(r.Context(), scope, w, s.deps.Version); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to stream ADIF export", "logbook_id", logbookID, "error", err)
	}
}

func (s *server) handleEnqueueADIFExport(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if s.deps.DB == nil {
		s.handleDemoExport(w, r)
		return
	}
	scope, ok := s.parseExportScope(w, r, logbookID)
	if !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}
	if s.deps.Blobs == nil || s.deps.Queue == nil {
		writeError(w, http.StatusServiceUnavailable, "background export queue or blob storage is not configured")
		return
	}

	exportID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate ADIF export ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue ADIF export")
		return
	}

	exportKey := fmt.Sprintf("adif/%s/%s.adi", logbookID, exportID)
	payloadBytes, err := json.Marshal(worker.ADIFExportPayload{
		LogbookID:         logbookID,
		LogbookIDs:        scope.LogbookIDs,
		StationLocationID: scope.StationLocationID,
		StationCallsign:   scope.StationCallsign,
		ExportKey:         exportKey,
		Start:             scope.Start,
		End:               scope.End,
	})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to encode ADIF export job payload", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue ADIF export")
		return
	}

	jobID, err := s.deps.Queue.Enqueue(r.Context(), worker.TaskADIFExport, payloadBytes, queue.EnqueueOptions{})
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to enqueue ADIF export job", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue ADIF export")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id":       jobID,
		"export_id":    exportID,
		"status":       queue.StatusPending,
		"download_url": fmt.Sprintf("/api/logbooks/%s/export/adif/%s", logbookID, exportID),
	})
}

func (s *server) handleDownloadADIFExport(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	exportID := strings.TrimSpace(chi.URLParam(r, "exportId"))
	if logbookID == "" || exportID == "" || strings.ContainsAny(exportID, "/\\") || strings.Contains(exportID, "..") {
		writeError(w, http.StatusBadRequest, "invalid export identifier")
		return
	}
	if s.deps.DB == nil {
		s.handleDemoLogbookExportADIF(w, r, logbookID)
		return
	}
	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionExportADIF); !ok {
		return
	}
	if s.deps.Blobs == nil {
		writeError(w, http.StatusServiceUnavailable, "blob storage is not configured")
		return
	}

	exportKey := fmt.Sprintf("adif/%s/%s.adi", logbookID, exportID)
	rc, meta, err := s.deps.Blobs.Get(r.Context(), blobstore.NamespaceExports, exportKey)
	if err != nil {
		if errors.Is(err, blobstore.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ADIF export not found or expired")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to read ADIF export blob", "logbook_id", logbookID, "export_key", exportKey, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load ADIF export")
		return
	}
	defer func() {
		_ = rc.Close()
	}()

	contentType := meta.ContentType
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook.adi"`)
	if meta.Size > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(meta.Size, 10))
	}
	w.WriteHeader(http.StatusOK)

	if _, err := io.Copy(w, rc); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to stream ADIF export blob", "logbook_id", logbookID, "export_key", exportKey, "error", err)
	}
}

func (s *server) loadUserActiveCallsign(ctx context.Context, userID string) (string, error) {
	var user model.User
	if err := s.deps.DB.WithContext(ctx).Select("active_callsign").Where("id = ?", userID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return user.ActiveCallsign, nil
}

func (s *server) defaultLocationID(ctx context.Context, logbookID string) (string, error) {
	var link model.LogbookStationLocation
	err := s.deps.DB.WithContext(ctx).
		Select("station_location_id").
		Where("logbook_id = ?", logbookID).
		Order("is_default DESC, created_at ASC").
		First(&link).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return link.StationLocationID, nil
}

func parseQueryTimeUTC(raw string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, errors.New("unsupported timestamp format")
}

func (s *server) handleDemoLogbookListQSOs(w http.ResponseWriter, r *http.Request, logbookID string) {
	q := r.URL.Query()
	search := strings.ToUpper(strings.TrimSpace(q.Get("search")))
	if search == "" {
		search = strings.ToUpper(strings.TrimSpace(q.Get("q")))
	}
	band := strings.ToLower(strings.TrimSpace(q.Get("band")))
	mode := strings.ToUpper(strings.TrimSpace(q.Get("mode")))

	var confirmedOnly bool
	if rawConfirmed := strings.TrimSpace(q.Get("qsl_confirmed")); rawConfirmed != "" {
		b, err := strconv.ParseBool(rawConfirmed)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid qsl_confirmed value")
			return
		}
		confirmedOnly = b
	}

	all := demoQSOFixtures()
	filtered := make([]demoQSO, 0, len(all))
	for _, item := range all {
		if logbookID != "" && item.LogbookID != logbookID {
			continue
		}
		if search != "" &&
			!strings.Contains(strings.ToUpper(item.Call), search) &&
			!strings.Contains(strings.ToUpper(item.Country), search) &&
			!strings.Contains(strings.ToUpper(item.Grid), search) &&
			!strings.Contains(strings.ToUpper(item.Comment), search) {
			continue
		}
		if band != "" && strings.ToLower(item.Band) != band {
			continue
		}
		if mode != "" && strings.ToUpper(item.Mode) != mode && strings.ToUpper(item.Submode) != mode {
			continue
		}
		if confirmedOnly && !demoQSOConfirmed(item.QSL) {
			continue
		}
		filtered = append(filtered, item)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":            filtered,
		"has_more":         false,
		"next_cursor_time": "",
		"next_cursor_id":   "",
	})
}

func demoQSOConfirmed(qsl demoQSLSet) bool {
	return strings.EqualFold(qsl.LoTW.Rcvd, "Y") ||
		strings.EqualFold(qsl.Paper.Rcvd, "Y") ||
		strings.EqualFold(qsl.EQSL.Rcvd, "Y") ||
		strings.EqualFold(qsl.QRZ.Rcvd, "Y") ||
		strings.EqualFold(qsl.ClubLog.Rcvd, "Y") ||
		strings.EqualFold(qsl.HRDlog.Rcvd, "Y") ||
		strings.EqualFold(qsl.DCL.Rcvd, "Y")
}

func (s *server) handleDemoLogbookCreateQSO(w http.ResponseWriter, r *http.Request, logbookID string) {
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid QSO payload")
		return
	}

	call := strings.ToUpper(strings.TrimSpace(stringField(payload, "call")))
	band := strings.ToLower(strings.TrimSpace(stringField(payload, "band")))
	mode := strings.ToUpper(strings.TrimSpace(stringField(payload, "mode")))
	if call == "" {
		writeError(w, http.StatusBadRequest, "call is required")
		return
	}
	if band == "" {
		writeError(w, http.StatusBadRequest, "band is required")
		return
	}
	if mode == "" {
		writeError(w, http.StatusBadRequest, "mode is required")
		return
	}

	payload["call"] = call
	payload["band"] = band
	payload["mode"] = mode
	if logbookID != "" {
		payload["logbook_id"] = logbookID
	} else if strings.TrimSpace(stringField(payload, "logbook_id")) == "" {
		payload["logbook_id"] = demoActiveLogbookID
	}
	if strings.TrimSpace(stringField(payload, "id")) == "" {
		newID, err := id.New()
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to generate demo QSO ID", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to allocate QSO ID")
			return
		}
		payload["id"] = newID
	}
	if strings.TrimSpace(stringField(payload, "qso_start")) == "" {
		payload["qso_start"] = time.Now().UTC().Format(time.RFC3339)
	}
	if strings.TrimSpace(stringField(payload, "station_callsign")) == "" {
		payload["station_callsign"] = "KF0ACN"
	}
	if strings.TrimSpace(stringField(payload, "operator")) == "" {
		payload["operator"] = "KF0ACN"
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"qso":    payload,
		"action": qso.ActionAdded,
	})
}

func (s *server) handleDemoLogbookUpdateQSO(w http.ResponseWriter, r *http.Request, logbookID string) {
	qsoID := strings.TrimSpace(chi.URLParam(r, "qsoId"))
	if qsoID == "" {
		writeError(w, http.StatusBadRequest, "QSO ID is required")
		return
	}

	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid QSO payload")
		return
	}

	if call := strings.ToUpper(strings.TrimSpace(stringField(payload, "call"))); call != "" {
		payload["call"] = call
	}
	if band := strings.ToLower(strings.TrimSpace(stringField(payload, "band"))); band != "" {
		payload["band"] = band
	}
	if mode := strings.ToUpper(strings.TrimSpace(stringField(payload, "mode"))); mode != "" {
		payload["mode"] = mode
	}
	payload["id"] = qsoID
	if logbookID != "" {
		payload["logbook_id"] = logbookID
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"qso": payload,
	})
}

func (s *server) handleDemoLogbookExportADIF(w http.ResponseWriter, r *http.Request, logbookID string) {
	var startPtr, endPtr *time.Time
	if rawStart := strings.TrimSpace(r.URL.Query().Get("start")); rawStart != "" {
		t, err := parseQueryTimeUTC(rawStart)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid start time format")
			return
		}
		startPtr = &t
	}
	if rawEnd := strings.TrimSpace(r.URL.Query().Get("end")); rawEnd != "" {
		t, err := parseQueryTimeUTC(rawEnd)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid end time format")
			return
		}
		endPtr = &t
	}

	stationCall := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("station_callsign")))
	all := demoQSOFixtures()
	records := make([]demoQSO, 0, len(all))
	for _, item := range all {
		if logbookID != "" && item.LogbookID != logbookID {
			continue
		}
		if stationCall != "" && !strings.EqualFold(item.StationCallsign, stationCall) {
			continue
		}
		records = append(records, item)
	}
	if len(records) == 0 && stationCall == "" {
		records = all
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook-demo.adi"`)
	w.WriteHeader(http.StatusOK)

	writer := adif.NewWriter(w)
	if err := writer.WriteHeader("SignalBook", s.deps.Version); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to write demo ADIF header", "logbook_id", logbookID, "error", err)
		return
	}

	for _, item := range records {
		qsoTime, err := time.Parse(time.RFC3339, item.QSOStart)
		if err != nil {
			qsoTime = time.Now().UTC()
		}
		if startPtr != nil && qsoTime.Before(*startPtr) {
			continue
		}
		if endPtr != nil && !qsoTime.Before(*endPtr) {
			continue
		}
		qsoDate, timeOn := adif.FormatDateTime(qsoTime)
		fields := map[string]string{
			"CALL":             item.Call,
			"QSO_DATE":         qsoDate,
			"TIME_ON":          timeOn,
			"BAND":             item.Band,
			"MODE":             item.Mode,
			"SUBMODE":          item.Submode,
			"RST_SENT":         item.RSTSent,
			"RST_RCVD":         item.RSTRcvd,
			"GRIDSQUARE":       item.Grid,
			"COUNTRY":          item.Country,
			"STATE":            item.State,
			"IOTA":             item.IOTA,
			"SOTA_REF":         item.SOTARef,
			"POTA_REF":         item.POTARef,
			"PROP_MODE":        item.PropMode,
			"SAT_NAME":         item.SatName,
			"STATION_CALLSIGN": item.StationCallsign,
			"OPERATOR":         item.Operator,
			"MY_GRIDSQUARE":    item.MyGridsquare,
			"MY_POTA_REF":      item.MyPOTARef,
			"COMMENT":          item.Comment,
			"QSL_SENT":         item.QSL.Paper.Sent,
			"QSL_RCVD":         item.QSL.Paper.Rcvd,
			"LOTW_QSL_SENT":    item.QSL.LoTW.Sent,
			"LOTW_QSL_RCVD":    item.QSL.LoTW.Rcvd,
			"EQSL_QSL_SENT":    item.QSL.EQSL.Sent,
			"EQSL_QSL_RCVD":    item.QSL.EQSL.Rcvd,
		}
		if item.FreqHz > 0 {
			fields["FREQ"] = adif.FormatHzToMHz(item.FreqHz)
		}
		if item.DXCC > 0 {
			fields["DXCC"] = strconv.Itoa(item.DXCC)
		}
		if item.CQZone > 0 {
			fields["CQZ"] = strconv.Itoa(item.CQZone)
		}
		if item.ITUZone > 0 {
			fields["ITUZ"] = strconv.Itoa(item.ITUZone)
		}
		if err := writer.WriteRecord(fields); err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to write demo ADIF record", "logbook_id", logbookID, "call", item.Call, "error", err)
			return
		}
	}
}

func isModeDisabled(modes []model.AppMode, rawMode, rawSubmode string) bool {
	if len(modes) == 0 {
		return false
	}
	mode := strings.ToUpper(strings.TrimSpace(rawMode))
	submode := strings.ToUpper(strings.TrimSpace(rawSubmode))
	if mode == "" && submode == "" {
		return false
	}

	disabledPairs := make(map[string]bool)
	disabledSubmodes := make(map[string]bool)
	for _, m := range modes {
		if m.Enabled {
			continue
		}
		mm := strings.ToUpper(strings.TrimSpace(m.Mode))
		sm := strings.ToUpper(strings.TrimSpace(m.Submode))
		disabledPairs[mm+"|"+sm] = true
		if sm != "" {
			disabledSubmodes[sm] = true
		}
	}
	if len(disabledPairs) == 0 {
		return false
	}
	if submode != "" {
		return disabledPairs[mode+"|"+submode]
	}
	return disabledPairs[mode+"|"] || disabledSubmodes[mode]
}

func stringField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}
