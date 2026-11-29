package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/syncer"
	"github.com/user00265/signalbook/internal/worker"
)

const (
	oqrsDefaultListLimit   = 100
	oqrsMaxListLimit       = 500
	oqrsCandidateListLimit = 50
)

type oqrsQSOSummary struct {
	ID          string    `json:"id"`
	Call        string    `json:"call"`
	QSOStart    time.Time `json:"qso_start"`
	Band        string    `json:"band"`
	Mode        string    `json:"mode"`
	Submode     string    `json:"submode"`
	QSLSent     string    `json:"qsl_sent"`
	QSLSentVia  string    `json:"qsl_sent_via"`
	LoTWQSLSent string    `json:"lotw_qsl_sent"`
	EQSLQSLSent string    `json:"eqsl_qsl_sent"`
}

type oqrsRequestItem struct {
	model.OQRSRequest
	QSO *oqrsQSOSummary `json:"qso,omitempty"`
}

type oqrsStatusCounts struct {
	Open     int64 `json:"open"`
	NIL      int64 `json:"nil"`
	Pending  int64 `json:"pending"`
	Done     int64 `json:"done"`
	Rejected int64 `json:"rejected"`
	Total    int64 `json:"total"`
}

type oqrsElectronicServices struct {
	LoTW bool `json:"lotw"`
	EQSL bool `json:"eqsl"`
}

type matchOQRSRequestBody struct {
	QSOID string `json:"qso_id"`
	Queue bool   `json:"queue"`
}

type uploadOQRSElectronicBody struct {
	Provider          string `json:"provider"`
	MarkDoneOnConfirm bool   `json:"mark_done_on_confirm"`
}

type bulkOQRSRequestBody struct {
	IDs    []string `json:"ids"`
	Action string   `json:"action"`
}

func toOQRSQSOSummary(q model.QSO) oqrsQSOSummary {
	return oqrsQSOSummary{
		ID:          q.ID,
		Call:        q.Call,
		QSOStart:    q.QSOStart,
		Band:        q.Band,
		Mode:        q.Mode,
		Submode:     q.Submode,
		QSLSent:     q.QSLSent,
		QSLSentVia:  q.QSLSentVia,
		LoTWQSLSent: q.LoTWQSLSent,
		EQSLQSLSent: q.EQSLQSLSent,
	}
}

// reconcileOQRSRequests transitions pending paper requests and opted-in electronic
// requests to done once the linked QSO reflects confirmed dispatch.
func reconcileOQRSRequests(ctx context.Context, db *gorm.DB, logbookID string) error {
	type reconcileRow struct {
		ID                   string
		QSOID                *string
		Status               string
		QSLRoute             string
		AutoCompleteProvider string
		CreatedAt            time.Time
	}

	var rows []reconcileRow
	if err := db.WithContext(ctx).
		Table("oqrs_requests").
		Select("id, qso_id, status, qsl_route, auto_complete_provider, created_at").
		Where(
			"logbook_id = ? AND qso_id IS NOT NULL AND (status = ? OR (status = ? AND qsl_route = ? AND auto_complete_provider IN ?))",
			logbookID,
			model.OQRSStatusPending,
			model.OQRSStatusOpen,
			model.OQRSRouteElectronic,
			[]string{"lotw", syncer.ProviderEQSL},
		).
		Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}

	qsoIDSet := make(map[string]struct{}, len(rows))
	qsoIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.QSOID == nil || *r.QSOID == "" {
			continue
		}
		if _, seen := qsoIDSet[*r.QSOID]; !seen {
			qsoIDSet[*r.QSOID] = struct{}{}
			qsoIDs = append(qsoIDs, *r.QSOID)
		}
	}
	if len(qsoIDs) == 0 {
		return nil
	}

	type reconcileQSO struct {
		ID          string
		QSLSent     string
		QSLSentDate *time.Time
		LoTWQSLSent string
		EQSLQSLSent string
	}

	var qsos []reconcileQSO
	if err := db.WithContext(ctx).
		Table("qsos").
		Select("id, qsl_sent, qsl_sent_date, lotw_qsl_sent, eqsl_qsl_sent").
		Where("logbook_id = ? AND id IN ?", logbookID, qsoIDs).
		Find(&qsos).Error; err != nil {
		return err
	}

	qsoByID := make(map[string]reconcileQSO, len(qsos))
	for _, q := range qsos {
		qsoByID[q.ID] = q
	}

	doneIDs := make([]string, 0)
	for _, r := range rows {
		if r.QSOID == nil || *r.QSOID == "" {
			continue
		}
		q, ok := qsoByID[*r.QSOID]
		if !ok {
			continue
		}
		switch {
		case r.Status == model.OQRSStatusPending:
			if q.QSLSent == radio.QSLSentYes &&
				q.QSLSentDate != nil &&
				!q.QSLSentDate.UTC().Truncate(24*time.Hour).Before(r.CreatedAt.UTC().Truncate(24*time.Hour)) {
				doneIDs = append(doneIDs, r.ID)
			}
		case r.Status == model.OQRSStatusOpen && r.QSLRoute == model.OQRSRouteElectronic:
			if (r.AutoCompleteProvider == "lotw" && q.LoTWQSLSent == radio.QSLSentYes) ||
				(r.AutoCompleteProvider == syncer.ProviderEQSL && q.EQSLQSLSent == radio.QSLSentYes) {
				doneIDs = append(doneIDs, r.ID)
			}
		}
	}
	if len(doneIDs) == 0 {
		return nil
	}

	now := time.Now().UTC()
	return db.WithContext(ctx).
		Model(&model.OQRSRequest{}).
		Where("logbook_id = ? AND id IN ?", logbookID, doneIDs).
		Updates(map[string]any{
			"status":     model.OQRSStatusDone,
			"updated_at": now,
		}).Error
}

// revertQSLIfUnclaimed clears qsl_sent='R' on a QSO when no other pending OQRS
// request still references it. It never modifies qsl_sent='Y'.
func revertQSLIfUnclaimed(tx *gorm.DB, logbookID, qsoID, excludeReqID string) error {
	if qsoID == "" {
		return nil
	}

	var otherPending int64
	if err := tx.Model(&model.OQRSRequest{}).
		Where("logbook_id = ? AND qso_id = ? AND status = ? AND id <> ?", logbookID, qsoID, model.OQRSStatusPending, excludeReqID).
		Count(&otherPending).Error; err != nil {
		return err
	}
	if otherPending > 0 {
		return nil
	}

	return tx.Model(&model.QSO{}).
		Where("id = ? AND logbook_id = ? AND qsl_sent = ?", qsoID, logbookID, radio.QSLSentRequested).
		Updates(map[string]any{
			"qsl_sent":     radio.QSLSentNo,
			"qsl_sent_via": "",
			"updated_at":   time.Now().UTC(),
		}).Error
}

func detectConfiguredElectronicServices(
	ctx context.Context,
	db *gorm.DB,
	logbookID, userID string,
) (oqrsElectronicServices, string, string, error) {
	var (
		services      oqrsElectronicServices
		lotwOwnerType string
		lotwOwnerID   string
		now           = time.Now().UTC()
	)

	var lbCertCount int64
	if err := db.WithContext(ctx).
		Model(&model.LoTWCert{}).
		Where("owner_type = ? AND owner_id = ? AND status = ? AND not_after > ?", providerOwnerLogbook, logbookID, "active", now).
		Count(&lbCertCount).Error; err != nil {
		return services, "", "", err
	}
	if lbCertCount > 0 {
		services.LoTW = true
		lotwOwnerType = providerOwnerLogbook
		lotwOwnerID = logbookID
	} else if userID != "" {
		var userCertCount int64
		if err := db.WithContext(ctx).
			Model(&model.LoTWCert{}).
			Where("owner_type = ? AND owner_id = ? AND status = ? AND not_after > ?", providerOwnerUser, userID, "active", now).
			Count(&userCertCount).Error; err != nil {
			return services, "", "", err
		}
		if userCertCount > 0 {
			services.LoTW = true
			lotwOwnerType = providerOwnerUser
			lotwOwnerID = userID
		}
	}

	var eqslLink model.LogbookProviderLink
	err := db.WithContext(ctx).
		Where("logbook_id = ? AND provider = ?", logbookID, syncer.ProviderEQSL).
		First(&eqslLink).Error
	if err == nil && eqslLink.ProviderAccountID != "" {
		var acctCount int64
		if err := db.WithContext(ctx).
			Model(&model.ProviderAccount{}).
			Where("id = ?", eqslLink.ProviderAccountID).
			Count(&acctCount).Error; err != nil {
			return services, "", "", err
		}
		services.EQSL = acctCount > 0
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return services, "", "", err
	}

	return services, lotwOwnerType, lotwOwnerID, nil
}

func (s *server) handleListOQRSRequests(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	statusFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("status")))
	switch statusFilter {
	case "", "all", model.OQRSStatusOpen, model.OQRSStatusNIL, model.OQRSStatusPending, model.OQRSStatusDone, model.OQRSStatusRejected:
	default:
		writeError(w, http.StatusBadRequest, "status must be all, open, nil, pending, done, or rejected")
		return
	}

	routeFilter := strings.TrimSpace(r.URL.Query().Get("route"))
	switch strings.ToLower(routeFilter) {
	case "", "all":
		routeFilter = ""
	case "nil":
		routeFilter = "nil"
	case "b":
		routeFilter = model.OQRSRouteBureau
	case "d":
		routeFilter = model.OQRSRouteDirect
	case "e":
		routeFilter = model.OQRSRouteElectronic
	default:
		writeError(w, http.StatusBadRequest, "route must be all, B, D, E, or nil")
		return
	}

	callFilter := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("call")))

	limit := oqrsDefaultListLimit
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil {
			writeError(w, http.StatusBadRequest, "limit must be an integer")
			return
		}
		if parsed < 1 {
			limit = 1
		} else if parsed > oqrsMaxListLimit {
			limit = oqrsMaxListLimit
		} else {
			limit = parsed
		}
	}

	if s.deps.DB == nil {
		items, counts := demoOQRSRequestList(logbookID, statusFilter, routeFilter, callFilter, limit)
		writeJSON(w, http.StatusOK, map[string]any{
			"items":                        items,
			"counts":                       counts,
			"configured_electronic_services": oqrsElectronicServices{LoTW: true, EQSL: true},
		})
		return
	}

	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageOQRS)
	if !ok {
		return
	}

	ctx := r.Context()
	if err := reconcileOQRSRequests(ctx, s.deps.DB, logbookID); err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to reconcile OQRS requests", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to reconcile OQRS requests")
		return
	}

	q := s.deps.DB.WithContext(ctx).Model(&model.OQRSRequest{}).Where("logbook_id = ?", logbookID)
	if statusFilter != "" && statusFilter != "all" {
		q = q.Where("status = ?", statusFilter)
	}
	if routeFilter == "nil" {
		q = q.Where("qsl_route = ''")
	} else if routeFilter != "" {
		q = q.Where("qsl_route = ?", routeFilter)
	}
	if callFilter != "" {
		q = q.Where("UPPER(requester_callsign) LIKE ?", "%"+callFilter+"%")
	}

	var rows []model.OQRSRequest
	if err := q.Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to list OQRS requests", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load OQRS requests")
		return
	}

	qsoIDSet := make(map[string]struct{})
	qsoIDs := make([]string, 0)
	for _, row := range rows {
		if row.QSOID != nil && *row.QSOID != "" {
			if _, seen := qsoIDSet[*row.QSOID]; !seen {
				qsoIDSet[*row.QSOID] = struct{}{}
				qsoIDs = append(qsoIDs, *row.QSOID)
			}
		}
	}

	qsoMap := make(map[string]oqrsQSOSummary, len(qsoIDs))
	if len(qsoIDs) > 0 {
		var qsos []model.QSO
		if err := s.deps.DB.WithContext(ctx).
			Select("id, call, qso_start, band, mode, submode, qsl_sent, qsl_sent_via, lotw_qsl_sent, eqsl_qsl_sent").
			Where("logbook_id = ? AND id IN ?", logbookID, qsoIDs).
			Find(&qsos).Error; err != nil {
			s.deps.Logger.ErrorContext(ctx, "failed to load linked QSOs for OQRS requests", "logbook_id", logbookID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load OQRS requests")
			return
		}
		for _, qsoRow := range qsos {
			qsoMap[qsoRow.ID] = toOQRSQSOSummary(qsoRow)
		}
	}

	items := make([]oqrsRequestItem, 0, len(rows))
	for _, row := range rows {
		item := oqrsRequestItem{OQRSRequest: row}
		if row.QSOID != nil && *row.QSOID != "" {
			if summary, found := qsoMap[*row.QSOID]; found {
				sCopy := summary
				item.QSO = &sCopy
			}
		}
		items = append(items, item)
	}

	type countRow struct {
		Status string
		Cnt    int64
	}
	var countRows []countRow
	if err := s.deps.DB.WithContext(ctx).
		Table("oqrs_requests").
		Select("status, COUNT(*) AS cnt").
		Where("logbook_id = ?", logbookID).
		Group("status").
		Scan(&countRows).Error; err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to count OQRS requests", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load OQRS request counts")
		return
	}

	var counts oqrsStatusCounts
	for _, cr := range countRows {
		counts.Total += cr.Cnt
		switch cr.Status {
		case model.OQRSStatusOpen:
			counts.Open = cr.Cnt
		case model.OQRSStatusNIL:
			counts.NIL = cr.Cnt
		case model.OQRSStatusPending:
			counts.Pending = cr.Cnt
		case model.OQRSStatusDone:
			counts.Done = cr.Cnt
		case model.OQRSStatusRejected:
			counts.Rejected = cr.Cnt
		}
	}

	configured, _, _, err := detectConfiguredElectronicServices(ctx, s.deps.DB, logbookID, userID)
	if err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to detect electronic services for OQRS", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to check configured electronic services")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items":                        items,
		"counts":                       counts,
		"configured_electronic_services": configured,
	})
}

func (s *server) handleOQRSCandidates(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	reqID := strings.TrimSpace(chi.URLParam(r, "reqId"))
	if logbookID == "" || reqID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and request ID are required")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	if mode == "" {
		mode = "call"
	}
	if mode != "call" && mode != "window" {
		writeError(w, http.StatusBadRequest, "mode must be call or window")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"candidates": demoOQRSCandidates(),
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageOQRS); !ok {
		return
	}

	ctx := r.Context()
	var req model.OQRSRequest
	if err := s.deps.DB.WithContext(ctx).
		Select("id, logbook_id, requester_callsign, qso_date, qso_time").
		Where("id = ? AND logbook_id = ?", reqID, logbookID).
		First(&req).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "OQRS request not found")
			return
		}
		s.deps.Logger.ErrorContext(ctx, "failed to load OQRS request for candidate search", "logbook_id", logbookID, "request_id", reqID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load OQRS request")
		return
	}

	var qsos []model.QSO
	q := s.deps.DB.WithContext(ctx).
		Select("id, call, qso_start, band, mode, submode, qsl_sent, qsl_sent_via, lotw_qsl_sent, eqsl_qsl_sent").
		Where("logbook_id = ?", logbookID)

	if mode == "call" {
		callPattern := "%" + strings.ToUpper(strings.TrimSpace(req.RequesterCallsign)) + "%"
		q = q.Where("UPPER(call) LIKE ?", callPattern).Order("qso_start DESC")
	} else {
		parsedDate, err := time.Parse("2006-01-02", strings.TrimSpace(req.QSODate))
		if err != nil {
			writeError(w, http.StatusBadRequest, "request has an invalid QSO date")
			return
		}
		_, hour, minute, err := parseOQRSTime(req.QSOTime)
		if err != nil {
			writeError(w, http.StatusBadRequest, "request has an invalid QSO time")
			return
		}
		reqTime := time.Date(parsedDate.Year(), parsedDate.Month(), parsedDate.Day(), hour, minute, 0, 0, time.UTC)
		q = q.Where("qso_start >= ? AND qso_start <= ?", reqTime.Add(-oqrsMatchWindow), reqTime.Add(oqrsMatchWindow)).
			Order("qso_start ASC")
	}

	if err := q.Limit(oqrsCandidateListLimit).Find(&qsos).Error; err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to search OQRS candidate QSOs", "logbook_id", logbookID, "request_id", reqID, "mode", mode, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to search candidate QSOs")
		return
	}

	candidates := make([]oqrsQSOSummary, 0, len(qsos))
	for _, row := range qsos {
		candidates = append(candidates, toOQRSQSOSummary(row))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"candidates": candidates,
	})
}

func (s *server) handleMatchOQRSRequest(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	reqID := strings.TrimSpace(chi.URLParam(r, "reqId"))
	if logbookID == "" || reqID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and request ID are required")
		return
	}

	var body matchOQRSRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	body.QSOID = strings.TrimSpace(body.QSOID)
	if body.QSOID == "" {
		writeError(w, http.StatusBadRequest, "qso_id is required")
		return
	}

	if s.deps.DB == nil {
		items, _ := demoOQRSRequestList(logbookID, "all", "", "", 10)
		item := items[0]
		item.ID = reqID
		item.QSOID = &body.QSOID
		if body.Queue && (item.QSLRoute == model.OQRSRouteBureau || item.QSLRoute == model.OQRSRouteDirect) {
			item.Status = model.OQRSStatusPending
		}
		writeJSON(w, http.StatusOK, map[string]any{"request": item})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageOQRS); !ok {
		return
	}

	ctx := r.Context()
	var (
		updatedReq model.OQRSRequest
		matchedQSO model.QSO
		errNotFound = errors.New("not found")
		notFoundMsg string
	)

	err := s.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND logbook_id = ?", reqID, logbookID).First(&updatedReq).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				notFoundMsg = "OQRS request not found"
				return errNotFound
			}
			return err
		}

		if err := tx.Select("id, logbook_id, call, qso_start, band, mode, submode, qsl_sent, qsl_sent_via, lotw_qsl_sent, eqsl_qsl_sent").
			Where("id = ? AND logbook_id = ?", body.QSOID, logbookID).
			First(&matchedQSO).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				notFoundMsg = "QSO not found in this logbook"
				return errNotFound
			}
			return err
		}

		now := time.Now().UTC()
		prevQSOID := ""
		if updatedReq.QSOID != nil {
			prevQSOID = *updatedReq.QSOID
		}

		rematched := prevQSOID != "" && prevQSOID != matchedQSO.ID
		newStatus := updatedReq.Status
		if rematched && newStatus == model.OQRSStatusPending {
			newStatus = model.OQRSStatusOpen
		}
		if body.Queue && (updatedReq.QSLRoute == model.OQRSRouteBureau || updatedReq.QSLRoute == model.OQRSRouteDirect) {
			if matchedQSO.QSLSent != radio.QSLSentYes {
				if err := tx.Model(&model.QSO{}).
					Where("id = ? AND logbook_id = ?", matchedQSO.ID, logbookID).
					Updates(map[string]any{
						"qsl_sent":     radio.QSLSentRequested,
						"qsl_sent_via": updatedReq.QSLRoute,
						"updated_at":   now,
					}).Error; err != nil {
					return err
				}
				matchedQSO.QSLSent = radio.QSLSentRequested
				matchedQSO.QSLSentVia = updatedReq.QSLRoute
				newStatus = model.OQRSStatusPending
			}
		}

		updates := map[string]any{
			"qso_id":     matchedQSO.ID,
			"status":     newStatus,
			"updated_at": now,
		}
		if rematched {
			updates["auto_complete_provider"] = ""
		}

		if err := tx.Model(&model.OQRSRequest{}).
			Where("id = ? AND logbook_id = ?", updatedReq.ID, logbookID).
			Updates(updates).Error; err != nil {
			return err
		}

		if rematched {
			if err := revertQSLIfUnclaimed(tx, logbookID, prevQSOID, updatedReq.ID); err != nil {
				return err
			}
			updatedReq.AutoCompleteProvider = ""
		}

		qID := matchedQSO.ID
		updatedReq.QSOID = &qID
		updatedReq.Status = newStatus
		updatedReq.UpdatedAt = now
		return nil
	})
	if err != nil {
		if errors.Is(err, errNotFound) {
			writeError(w, http.StatusNotFound, notFoundMsg)
			return
		}
		s.deps.Logger.ErrorContext(ctx, "failed to match OQRS request", "logbook_id", logbookID, "request_id", reqID, "qso_id", body.QSOID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to match OQRS request")
		return
	}

	summary := toOQRSQSOSummary(matchedQSO)
	writeJSON(w, http.StatusOK, map[string]any{
		"request": oqrsRequestItem{
			OQRSRequest: updatedReq,
			QSO:         &summary,
		},
	})
}

func (s *server) handleUnmatchOQRSRequest(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	reqID := strings.TrimSpace(chi.URLParam(r, "reqId"))
	if logbookID == "" || reqID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and request ID are required")
		return
	}

	if s.deps.DB == nil {
		items, _ := demoOQRSRequestList(logbookID, "all", "", "", 10)
		item := items[0]
		item.ID = reqID
		item.QSOID = nil
		item.QSO = nil
		if item.Status == model.OQRSStatusPending {
			item.Status = model.OQRSStatusOpen
		}
		writeJSON(w, http.StatusOK, map[string]any{"request": item})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageOQRS); !ok {
		return
	}

	ctx := r.Context()
	var updatedReq model.OQRSRequest
	err := s.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND logbook_id = ?", reqID, logbookID).First(&updatedReq).Error; err != nil {
			return err
		}

		prevQSOID := ""
		if updatedReq.QSOID != nil {
			prevQSOID = *updatedReq.QSOID
		}

		newStatus := updatedReq.Status
		if newStatus == model.OQRSStatusPending {
			newStatus = model.OQRSStatusOpen
		}
		now := time.Now().UTC()

		if err := tx.Model(&model.OQRSRequest{}).
			Where("id = ? AND logbook_id = ?", updatedReq.ID, logbookID).
			Updates(map[string]any{
				"qso_id":                 nil,
				"status":                 newStatus,
				"auto_complete_provider": "",
				"updated_at":             now,
			}).Error; err != nil {
			return err
		}

		if prevQSOID != "" {
			if err := revertQSLIfUnclaimed(tx, logbookID, prevQSOID, updatedReq.ID); err != nil {
				return err
			}
		}

		updatedReq.QSOID = nil
		updatedReq.Status = newStatus
		updatedReq.AutoCompleteProvider = ""
		updatedReq.UpdatedAt = now
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "OQRS request not found")
			return
		}
		s.deps.Logger.ErrorContext(ctx, "failed to unmatch OQRS request", "logbook_id", logbookID, "request_id", reqID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to unmatch OQRS request")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"request": oqrsRequestItem{OQRSRequest: updatedReq},
	})
}

func (s *server) handleUploadOQRSElectronic(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	reqID := strings.TrimSpace(chi.URLParam(r, "reqId"))
	if logbookID == "" || reqID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID and request ID are required")
		return
	}

	var body uploadOQRSElectronicBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	if provider != "lotw" && provider != syncer.ProviderEQSL {
		writeError(w, http.StatusBadRequest, "provider must be lotw or eqsl")
		return
	}

	if s.deps.DB == nil {
		jobID, err := id.New()
		if err != nil {
			jobID = "01950000-0000-7000-8000-00000000e201"
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"job_id":               jobID,
			"provider":             provider,
			"mark_done_on_confirm": body.MarkDoneOnConfirm,
		})
		return
	}

	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageOQRS)
	if !ok {
		return
	}
	if s.deps.Queue == nil {
		writeError(w, http.StatusServiceUnavailable, "background job queue is not configured")
		return
	}

	ctx := r.Context()
	var req model.OQRSRequest
	if err := s.deps.DB.WithContext(ctx).
		Select("id, logbook_id, qso_id, qsl_route, status").
		Where("id = ? AND logbook_id = ?", reqID, logbookID).
		First(&req).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "OQRS request not found")
			return
		}
		s.deps.Logger.ErrorContext(ctx, "failed to load OQRS request for electronic upload", "logbook_id", logbookID, "request_id", reqID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load OQRS request")
		return
	}

	if req.QSOID == nil || *req.QSOID == "" {
		writeError(w, http.StatusBadRequest, "request must be matched to a QSO before uploading")
		return
	}

	configured, lotwOwnerType, lotwOwnerID, err := detectConfiguredElectronicServices(ctx, s.deps.DB, logbookID, userID)
	if err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to check electronic service configuration", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to check electronic service configuration")
		return
	}

	var (
		taskType     string
		payloadBytes []byte
	)
	switch provider {
	case "lotw":
		if !configured.LoTW {
			writeError(w, http.StatusBadRequest, "LoTW certificate is not configured for this logbook")
			return
		}
		taskType = worker.TaskLoTWUpload
		payloadBytes, err = json.Marshal(worker.LoTWUploadPayload{
			LogbookID: logbookID,
			OwnerType: lotwOwnerType,
			OwnerID:   lotwOwnerID,
		})
	case syncer.ProviderEQSL:
		if !configured.EQSL {
			writeError(w, http.StatusBadRequest, "eQSL account is not configured for this logbook")
			return
		}
		taskType = worker.TaskSyncUpload
		payloadBytes, err = json.Marshal(worker.SyncPayload{
			LogbookID: logbookID,
			Provider:  syncer.ProviderEQSL,
		})
	}
	if err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to encode electronic upload payload", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue electronic upload")
		return
	}

	jobID, err := s.deps.Queue.Enqueue(ctx, taskType, payloadBytes, queue.EnqueueOptions{})
	if err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to enqueue electronic upload job", "logbook_id", logbookID, "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue electronic upload")
		return
	}

	if body.MarkDoneOnConfirm {
		if err := s.deps.DB.WithContext(ctx).
			Model(&model.OQRSRequest{}).
			Where("id = ? AND logbook_id = ?", req.ID, logbookID).
			Updates(map[string]any{
				"auto_complete_provider": provider,
				"updated_at":             time.Now().UTC(),
			}).Error; err != nil {
			s.deps.Logger.ErrorContext(ctx, "failed to persist auto_complete_provider on OQRS request", "logbook_id", logbookID, "request_id", reqID, "provider", provider, "error", err)
			writeError(w, http.StatusInternalServerError, "upload queued but failed to save auto-complete preference")
			return
		}
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job_id":               jobID,
		"provider":             provider,
		"mark_done_on_confirm": body.MarkDoneOnConfirm,
	})
}

func (s *server) handleBulkOQRSRequests(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	var body bulkOQRSRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	action := strings.ToLower(strings.TrimSpace(body.Action))
	switch action {
	case "queue", "done", "reject", "delete":
	default:
		writeError(w, http.StatusBadRequest, "action must be queue, done, reject, or delete")
		return
	}

	seen := make(map[string]struct{}, len(body.IDs))
	ids := make([]string, 0, len(body.IDs))
	for _, rawID := range body.IDs {
		trimmed := strings.TrimSpace(rawID)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; !dup {
			seen[trimmed] = struct{}{}
			ids = append(ids, trimmed)
		}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "ids must contain at least one request ID")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"action":   action,
			"affected": len(ids),
		})
		return
	}

	if _, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionManageOQRS); !ok {
		return
	}

	ctx := r.Context()
	var affected int64
	err := s.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()

		if action == "done" {
			res := tx.Model(&model.OQRSRequest{}).
				Where("logbook_id = ? AND id IN ?", logbookID, ids).
				Updates(map[string]any{
					"status":     model.OQRSStatusDone,
					"updated_at": now,
				})
			affected = res.RowsAffected
			return res.Error
		}

		type bulkRow struct {
			ID       string
			QSOID    *string
			QSLRoute string
			Status   string
		}

		var rows []bulkRow
		if err := tx.Table("oqrs_requests").
			Select("id, qso_id, qsl_route, status").
			Where("logbook_id = ? AND id IN ?", logbookID, ids).
			Find(&rows).Error; err != nil {
			return err
		}

		for _, row := range rows {
			switch action {
			case "queue":
				if row.QSOID == nil || *row.QSOID == "" {
					continue
				}
				if row.QSLRoute != model.OQRSRouteBureau && row.QSLRoute != model.OQRSRouteDirect {
					continue
				}
				var qsoRow struct {
					ID      string
					QSLSent string
				}
				if err := tx.Table("qsos").
					Select("id, qsl_sent").
					Where("id = ? AND logbook_id = ?", *row.QSOID, logbookID).
					First(&qsoRow).Error; err != nil {
					if errors.Is(err, gorm.ErrRecordNotFound) {
						continue
					}
					return err
				}
				if qsoRow.QSLSent == radio.QSLSentYes {
					continue
				}
				if err := tx.Model(&model.QSO{}).
					Where("id = ? AND logbook_id = ?", qsoRow.ID, logbookID).
					Updates(map[string]any{
						"qsl_sent":     radio.QSLSentRequested,
						"qsl_sent_via": row.QSLRoute,
						"updated_at":   now,
					}).Error; err != nil {
					return err
				}
				if err := tx.Model(&model.OQRSRequest{}).
					Where("id = ? AND logbook_id = ?", row.ID, logbookID).
					Updates(map[string]any{
						"status":     model.OQRSStatusPending,
						"updated_at": now,
					}).Error; err != nil {
					return err
				}
				affected++

			case "reject":
				if err := tx.Model(&model.OQRSRequest{}).
					Where("id = ? AND logbook_id = ?", row.ID, logbookID).
					Updates(map[string]any{
						"status":                 model.OQRSStatusRejected,
						"auto_complete_provider": "",
						"updated_at":             now,
					}).Error; err != nil {
					return err
				}
				if row.QSOID != nil && *row.QSOID != "" {
					if err := revertQSLIfUnclaimed(tx, logbookID, *row.QSOID, row.ID); err != nil {
						return err
					}
				}
				affected++

			case "delete":
				if err := tx.Where("id = ? AND logbook_id = ?", row.ID, logbookID).
					Delete(&model.OQRSRequest{}).Error; err != nil {
					return err
				}
				if row.QSOID != nil && *row.QSOID != "" {
					if err := revertQSLIfUnclaimed(tx, logbookID, *row.QSOID, row.ID); err != nil {
						return err
					}
				}
				affected++
			}
		}

		return nil
	})
	if err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to execute bulk OQRS action", "logbook_id", logbookID, "action", action, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update OQRS requests")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"action":   action,
		"affected": affected,
	})
}

func demoOQRSRequestList(
	logbookID, statusFilter, routeFilter, callFilter string,
	limit int,
) ([]oqrsRequestItem, oqrsStatusCounts) {
	now := time.Now().UTC()
	qso1 := "01950000-0000-7000-8000-00000000q001"
	qso2 := "01950000-0000-7000-8000-00000000q002"

	all := []oqrsRequestItem{
		{
			OQRSRequest: model.OQRSRequest{
				ID:                "01950000-0000-7000-8000-00000000o001",
				LogbookID:         logbookID,
				QSOID:             &qso1,
				StationCallsign:   "W0NE",
				RequesterCallsign: "K1ABC",
				QSODate:           now.AddDate(0, 0, -3).Format("2006-01-02"),
				QSOTime:           "14:22",
				Band:              "20m",
				Mode:              "FT8",
				QSLRoute:          model.OQRSRouteBureau,
				Status:            model.OQRSStatusPending,
				RequesterEmail:    "k1abc@example.org",
				Note:              "Thanks for the new grid!",
				CreatedAt:         now.Add(-12 * time.Hour),
				UpdatedAt:         now.Add(-12 * time.Hour),
			},
			QSO: &oqrsQSOSummary{
				ID:          qso1,
				Call:        "K1ABC",
				QSOStart:    now.AddDate(0, 0, -3),
				Band:        "20m",
				Mode:        "FT8",
				QSLSent:     radio.QSLSentRequested,
				QSLSentVia:  model.OQRSRouteBureau,
				LoTWQSLSent: radio.QSLSentYes,
				EQSLQSLSent: radio.QSLSentNo,
			},
		},
		{
			OQRSRequest: model.OQRSRequest{
				ID:                "01950000-0000-7000-8000-00000000o002",
				LogbookID:         logbookID,
				QSOID:             &qso2,
				StationCallsign:   "W0NE",
				RequesterCallsign: "JA1XYZ",
				QSODate:           now.AddDate(0, 0, -5).Format("2006-01-02"),
				QSOTime:           "03:15",
				Band:              "40m",
				Mode:              "CW",
				QSLRoute:          model.OQRSRouteElectronic,
				Status:            model.OQRSStatusOpen,
				RequesterEmail:    "ja1xyz@example.jp",
				Note:              "Please confirm on LoTW if possible.",
				CreatedAt:         now.Add(-6 * time.Hour),
				UpdatedAt:         now.Add(-6 * time.Hour),
			},
			QSO: &oqrsQSOSummary{
				ID:          qso2,
				Call:        "JA1XYZ",
				QSOStart:    now.AddDate(0, 0, -5),
				Band:        "40m",
				Mode:        "CW",
				QSLSent:     radio.QSLSentNo,
				LoTWQSLSent: radio.QSLSentNo,
				EQSLQSLSent: radio.QSLSentNo,
			},
		},
		{
			OQRSRequest: model.OQRSRequest{
				ID:                "01950000-0000-7000-8000-00000000o003",
				LogbookID:         logbookID,
				StationCallsign:   "W0NE",
				RequesterCallsign: "DL2TEST",
				QSODate:           now.AddDate(0, 0, -2).Format("2006-01-02"),
				QSOTime:           "19:40",
				Band:              "15m",
				Mode:              "SSB",
				QSLRoute:          "",
				Status:            model.OQRSStatusNIL,
				RequesterEmail:    "dl2test@example.de",
				Note:              "Worked around 1940Z on 21.285 MHz, maybe busted call?",
				CreatedAt:         now.Add(-2 * time.Hour),
				UpdatedAt:         now.Add(-2 * time.Hour),
			},
		},
	}

	var counts oqrsStatusCounts
	filtered := make([]oqrsRequestItem, 0, len(all))
	for _, item := range all {
		counts.Total++
		switch item.Status {
		case model.OQRSStatusOpen:
			counts.Open++
		case model.OQRSStatusNIL:
			counts.NIL++
		case model.OQRSStatusPending:
			counts.Pending++
		case model.OQRSStatusDone:
			counts.Done++
		case model.OQRSStatusRejected:
			counts.Rejected++
		}

		if statusFilter != "" && statusFilter != "all" && item.Status != statusFilter {
			continue
		}
		if routeFilter == "nil" && item.QSLRoute != "" {
			continue
		}
		if routeFilter != "" && routeFilter != "nil" && item.QSLRoute != routeFilter {
			continue
		}
		if callFilter != "" && !strings.Contains(strings.ToUpper(item.RequesterCallsign), callFilter) {
			continue
		}
		if len(filtered) < limit {
			filtered = append(filtered, item)
		}
	}

	return filtered, counts
}

func demoOQRSCandidates() []oqrsQSOSummary {
	now := time.Now().UTC()
	return []oqrsQSOSummary{
		{
			ID:          "01950000-0000-7000-8000-00000000q001",
			Call:        "K1ABC",
			QSOStart:    now.AddDate(0, 0, -3),
			Band:        "20m",
			Mode:        "FT8",
			QSLSent:     radio.QSLSentNo,
			LoTWQSLSent: radio.QSLSentYes,
			EQSLQSLSent: radio.QSLSentNo,
		},
		{
			ID:          "01950000-0000-7000-8000-00000000q002",
			Call:        "JA1XYZ",
			QSOStart:    now.AddDate(0, 0, -5),
			Band:        "40m",
			Mode:        "CW",
			QSLSent:     radio.QSLSentNo,
			LoTWQSLSent: radio.QSLSentNo,
			EQSLQSLSent: radio.QSLSentNo,
		},
	}
}
