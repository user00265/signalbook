package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/mailer"
	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	oqrsMaxCallsignLen = 32
	oqrsMaxQSOsPerReq  = 50
	oqrsMaxBandLen     = 16
	oqrsMaxModeLen     = 32
	oqrsMatchWindow    = 50 * time.Minute
	oqrsInstanceName   = "Signal Book"
)

type publicOQRSSlot struct {
	Band  string `json:"band"`
	Mode  string `json:"mode"`
	Count int    `json:"count"`
}

type publicOQRSLogbookResult struct {
	LogbookID       string           `json:"logbook_id"`
	Name            string           `json:"name"`
	StationCallsign string           `json:"station_callsign"`
	OQRSNote        string           `json:"oqrs_note"`
	AllowBureau     bool             `json:"allow_bureau"`
	AllowDirect     bool             `json:"allow_direct"`
	AllowElectronic bool             `json:"allow_electronic"`
	Bands           []string         `json:"bands"`
	Modes           []string         `json:"modes"`
	Slots           []publicOQRSSlot `json:"slots"`
	TotalQSOs       int              `json:"total_qsos"`
}

type publicOQRSLookupResponse struct {
	Station      string                    `json:"station"`
	Call         string                    `json:"call"`
	StationFound bool                      `json:"station_found"`
	Logbooks     []publicOQRSLogbookResult `json:"logbooks"`
}

type publicOQRSQSOInput struct {
	Date string `json:"date"`
	Time string `json:"time"`
	Band string `json:"band"`
	Mode string `json:"mode"`
}

type publicOQRSCreateRequest struct {
	LogbookID         string               `json:"logbook_id"`
	StationCallsign   string               `json:"station_callsign"`
	RequesterCallsign string               `json:"requester_callsign"`
	QSLRoute          string               `json:"qsl_route"`
	RequesterEmail    string               `json:"requester_email"`
	MailingAddress    string               `json:"mailing_address"`
	Note              string               `json:"note"`
	RerequestReason   string               `json:"rerequest_reason"`
	Website           string               `json:"website"`
	QSOs              []publicOQRSQSOInput `json:"qsos"`
}

type publicOQRSNILRequest struct {
	LogbookID         string               `json:"logbook_id"`
	StationCallsign   string               `json:"station_callsign"`
	RequesterCallsign string               `json:"requester_callsign"`
	RequesterEmail    string               `json:"requester_email"`
	Note              string               `json:"note"`
	Website           string               `json:"website"`
	QSOs              []publicOQRSQSOInput `json:"qsos"`
}

type parsedOQRSQSO struct {
	Date    string
	Time    string
	Band    string
	Mode    string
	ReqTime time.Time
	Matched *model.QSO
}

func (s *server) isOQRSEnabled(ctx context.Context) (bool, error) {
	if s.deps.DB == nil {
		return true, nil
	}
	appCfg, err := s.settingsService().Load(ctx)
	if err != nil {
		return false, err
	}
	return appCfg.EnableOQRS, nil
}

func (s *server) requireOQRSEnabled(w http.ResponseWriter, r *http.Request) bool {
	enabled, err := s.isOQRSEnabled(r.Context())
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to check OQRS status", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to check OQRS availability")
		return false
	}
	if !enabled {
		writeError(w, http.StatusNotFound, "OQRS is disabled on this instance")
		return false
	}
	return true
}

func (s *server) handlePublicOQRSStatus(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":       true,
			"instance_name": oqrsInstanceName,
		})
		return
	}

	appCfg, err := s.settingsService().Load(r.Context())
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to load settings for OQRS status", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load OQRS status")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":       appCfg.EnableOQRS,
		"instance_name": oqrsInstanceName,
	})
}

func (s *server) handlePublicOQRSLookup(w http.ResponseWriter, r *http.Request) {
	if !s.requireOQRSEnabled(w, r) {
		return
	}

	station := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("station")))
	call := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("call")))
	if station == "" || len(station) > oqrsMaxCallsignLen {
		writeError(w, http.StatusBadRequest, "station callsign must be between 1 and 32 characters")
		return
	}
	if call == "" || len(call) > oqrsMaxCallsignLen {
		writeError(w, http.StatusBadRequest, "your callsign must be between 1 and 32 characters")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, demoOQRSLookup(station, call))
		return
	}

	ctx := r.Context()
	var logbooks []model.Logbook
	if err := s.deps.DB.WithContext(ctx).
		Where(
			"oqrs_enabled = ? AND (UPPER(callsign) = ? OR EXISTS (SELECT 1 FROM qsos WHERE qsos.logbook_id = logbooks.id AND UPPER(qsos.station_callsign) = ?))",
			true, station, station,
		).
		Order("name ASC").
		Find(&logbooks).Error; err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to query OQRS logbooks", "station", station, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to search station logbooks")
		return
	}

	if len(logbooks) == 0 {
		writeJSON(w, http.StatusOK, publicOQRSLookupResponse{
			Station:      station,
			Call:         call,
			StationFound: false,
			Logbooks:     []publicOQRSLogbookResult{},
		})
		return
	}

	logbookIDs := make([]string, 0, len(logbooks))
	directStationMatch := make(map[string]bool, len(logbooks))
	for _, lb := range logbooks {
		logbookIDs = append(logbookIDs, lb.ID)
		if strings.EqualFold(strings.TrimSpace(lb.Callsign), station) {
			directStationMatch[lb.ID] = true
		}
	}

	type lookupQSORow struct {
		LogbookID       string
		Band            string
		Mode            string
		Submode         string
		PropMode        string
		StationCallsign string
	}

	var qsoRows []lookupQSORow
	if err := s.deps.DB.WithContext(ctx).
		Table("qsos").
		Select("logbook_id, band, mode, submode, prop_mode, station_callsign").
		Where("logbook_id IN ? AND UPPER(call) = ?", logbookIDs, call).
		Find(&qsoRows).Error; err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to query OQRS QSOs", "station", station, "call", call, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to search QSOs")
		return
	}

	type slotKey struct {
		band string
		mode string
	}
	countsByLogbook := make(map[string]map[slotKey]int, len(logbooks))
	totalsByLogbook := make(map[string]int, len(logbooks))
	for _, row := range qsoRows {
		if !directStationMatch[row.LogbookID] && !strings.EqualFold(strings.TrimSpace(row.StationCallsign), station) {
			continue
		}
		band := oqrsDisplayBand(row.Band, row.PropMode)
		mode := oqrsDisplayMode(row.Mode, row.Submode)
		if band == "" || mode == "" {
			continue
		}
		if countsByLogbook[row.LogbookID] == nil {
			countsByLogbook[row.LogbookID] = make(map[slotKey]int)
		}
		countsByLogbook[row.LogbookID][slotKey{band: band, mode: mode}]++
		totalsByLogbook[row.LogbookID]++
	}

	bandOrder := oqrsBandOrderMap()
	results := make([]publicOQRSLogbookResult, 0, len(logbooks))
	for _, lb := range logbooks {
		slotCounts := countsByLogbook[lb.ID]
		bandSet := make(map[string]struct{})
		modeSet := make(map[string]struct{})
		slots := make([]publicOQRSSlot, 0, len(slotCounts))

		for k, c := range slotCounts {
			bandSet[k.band] = struct{}{}
			modeSet[k.mode] = struct{}{}
			slots = append(slots, publicOQRSSlot{
				Band:  k.band,
				Mode:  k.mode,
				Count: c,
			})
		}

		bands := make([]string, 0, len(bandSet))
		for b := range bandSet {
			bands = append(bands, b)
		}
		sort.Slice(bands, func(i, j int) bool {
			return compareOQRSBands(bands[i], bands[j], bandOrder)
		})

		modes := make([]string, 0, len(modeSet))
		for m := range modeSet {
			modes = append(modes, m)
		}
		sort.Strings(modes)

		sort.Slice(slots, func(i, j int) bool {
			if slots[i].Band != slots[j].Band {
				return compareOQRSBands(slots[i].Band, slots[j].Band, bandOrder)
			}
			return slots[i].Mode < slots[j].Mode
		})

		results = append(results, publicOQRSLogbookResult{
			LogbookID:       lb.ID,
			Name:            lb.Name,
			StationCallsign: station,
			OQRSNote:        lb.OQRSNote,
			AllowBureau:     lb.OQRSAllowBureau,
			AllowDirect:     lb.OQRSAllowDirect,
			AllowElectronic: lb.OQRSAllowElectronic,
			Bands:           bands,
			Modes:           modes,
			Slots:           slots,
			TotalQSOs:       totalsByLogbook[lb.ID],
		})
	}

	writeJSON(w, http.StatusOK, publicOQRSLookupResponse{
		Station:      station,
		Call:         call,
		StationFound: true,
		Logbooks:     results,
	})
}

func (s *server) handlePublicOQRSRequest(w http.ResponseWriter, r *http.Request) {
	if !s.requireOQRSEnabled(w, r) {
		return
	}

	var req publicOQRSCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// Honeypot field: bots filling hidden input receive a silent 201 with no side effects.
	if strings.TrimSpace(req.Website) != "" {
		s.deps.Logger.WarnContext(
			r.Context(),
			"OQRS honeypot triggered",
			"client_ip", ClientIP(r.Context()),
			"station", strings.ToUpper(strings.TrimSpace(req.StationCallsign)),
			"call", strings.ToUpper(strings.TrimSpace(req.RequesterCallsign)),
		)
		writeJSON(w, http.StatusCreated, map[string]any{
			"created":            0,
			"matched":            0,
			"skipped_duplicates": 0,
		})
		return
	}

	logbookID := strings.TrimSpace(req.LogbookID)
	station := strings.ToUpper(strings.TrimSpace(req.StationCallsign))
	requester := strings.ToUpper(strings.TrimSpace(req.RequesterCallsign))
	route := strings.ToUpper(strings.TrimSpace(req.QSLRoute))
	mailingAddr := strings.TrimSpace(req.MailingAddress)
	note := strings.TrimSpace(req.Note)
	rerequestReason := strings.TrimSpace(req.RerequestReason)

	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook_id is required")
		return
	}
	if station == "" || len(station) > oqrsMaxCallsignLen {
		writeError(w, http.StatusBadRequest, "station_callsign must be between 1 and 32 characters")
		return
	}
	if requester == "" || len(requester) > oqrsMaxCallsignLen {
		writeError(w, http.StatusBadRequest, "requester_callsign must be between 1 and 32 characters")
		return
	}
	if route != model.OQRSRouteBureau && route != model.OQRSRouteDirect && route != model.OQRSRouteElectronic {
		writeError(w, http.StatusBadRequest, "qsl_route must be B, D, or E")
		return
	}
	email, err := parseOQRSEmail(req.RequesterEmail)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if route == model.OQRSRouteDirect && mailingAddr == "" {
		writeError(w, http.StatusBadRequest, "mailing_address is required for Direct QSL requests")
		return
	}

	parsedQSOs, err := parseOQRSQSOInputs(req.QSOs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusCreated, map[string]any{
			"created":            len(parsedQSOs),
			"matched":            len(parsedQSOs),
			"skipped_duplicates": 0,
		})
		return
	}

	ctx := r.Context()
	var logbook model.Logbook
	if err := s.deps.DB.WithContext(ctx).
		Where("id = ? AND oqrs_enabled = ?", logbookID, true).
		First(&logbook).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "logbook not found or OQRS is disabled")
			return
		}
		s.deps.Logger.ErrorContext(ctx, "failed to load logbook for OQRS request", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load logbook")
		return
	}

	if !isOQRSRouteAllowed(logbook, route) {
		writeError(w, http.StatusBadRequest, "selected QSL delivery method is not enabled for this logbook")
		return
	}

	shouldAutoMatch := logbook.OQRSAutoMatch && (route != model.OQRSRouteDirect || logbook.OQRSAutoMatchDirect)
	alreadySentSlots := make([]publicOQRSQSOInput, 0)

	if shouldAutoMatch {
		for i := range parsedQSOs {
			matchedQSO, matchErr := findClosestOQRSQSO(ctx, s.deps.DB, logbook.ID, requester, parsedQSOs[i])
			if matchErr != nil {
				s.deps.Logger.ErrorContext(ctx, "failed to auto-match OQRS QSO", "logbook_id", logbook.ID, "error", matchErr)
				writeError(w, http.StatusInternalServerError, "failed to verify QSO details")
				return
			}
			parsedQSOs[i].Matched = matchedQSO
			if matchedQSO != nil &&
				(route == model.OQRSRouteBureau || route == model.OQRSRouteDirect) &&
				strings.EqualFold(strings.TrimSpace(matchedQSO.QSLSent), "Y") {
				alreadySentSlots = append(alreadySentSlots, publicOQRSQSOInput{
					Date: parsedQSOs[i].Date,
					Time: parsedQSOs[i].Time,
					Band: parsedQSOs[i].Band,
					Mode: parsedQSOs[i].Mode,
				})
			}
		}
	}

	// Prompt for a re-request reason only after proof-of-contact matching succeeds.
	if len(alreadySentSlots) > 0 && rerequestReason == "" {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "A QSL card was already sent for this QSO. Please provide a reason to request another card.",
			"code":  "already_sent",
			"slots": alreadySentSlots,
		})
		return
	}

	var (
		created           int
		matchedCount      int
		skippedDuplicates int
		hasRerequest      bool
		notifiedQSOs      = make([]mailer.OQRSNotificationQSO, 0, len(parsedQSOs))
	)

	if err := s.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, slot := range parsedQSOs {
			isRerequest := slot.Matched != nil &&
				(route == model.OQRSRouteBureau || route == model.OQRSRouteDirect) &&
				strings.EqualFold(strings.TrimSpace(slot.Matched.QSLSent), "Y") &&
				rerequestReason != ""

			var dupCount int64
			dupQuery := tx.Model(&model.OQRSRequest{}).
				Where(
					"logbook_id = ? AND requester_callsign = ? AND qso_date = ? AND band = ? AND mode = ? AND qsl_route = ?",
					logbook.ID, requester, slot.Date, slot.Band, slot.Mode, route,
				)
			if isRerequest {
				dupQuery = dupQuery.Where("status IN ?", []string{model.OQRSStatusOpen, model.OQRSStatusPending})
			} else {
				dupQuery = dupQuery.Where("status <> ?", model.OQRSStatusRejected)
			}
			if err := dupQuery.Count(&dupCount).Error; err != nil {
				return err
			}
			if dupCount > 0 {
				skippedDuplicates++
				continue
			}

			row := model.OQRSRequest{
				LogbookID:         logbook.ID,
				StationCallsign:   station,
				RequesterCallsign: requester,
				QSODate:           slot.Date,
				QSOTime:           slot.Time,
				Band:              slot.Band,
				Mode:              slot.Mode,
				QSLRoute:          route,
				Status:            model.OQRSStatusOpen,
				RequesterEmail:    email,
				MailingAddress:    mailingAddr,
				Note:              note,
			}

			if slot.Matched != nil {
				qsoID := slot.Matched.ID
				row.QSOID = &qsoID
				matchedCount++

				if route == model.OQRSRouteBureau || route == model.OQRSRouteDirect {
					if isRerequest {
						row.Status = model.OQRSStatusOpen
						row.IsRerequest = true
						row.RerequestReason = rerequestReason
						hasRerequest = true
					} else {
						row.Status = model.OQRSStatusPending
						if err := tx.Model(&model.QSO{}).
							Where("id = ? AND qsl_sent <> ?", slot.Matched.ID, "Y").
							Updates(map[string]any{
								"qsl_sent":     "R",
								"qsl_sent_via": route,
							}).Error; err != nil {
							return err
						}
					}
				}
			}

			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			created++
			notifiedQSOs = append(notifiedQSOs, mailer.OQRSNotificationQSO{
				Date: slot.Date,
				Time: slot.Time,
				Band: slot.Band,
				Mode: slot.Mode,
			})
		}
		return nil
	}); err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to save OQRS request", "logbook_id", logbook.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to submit OQRS request")
		return
	}

	if logbook.OQRSNotifyEmail && created > 0 && s.deps.Mailer != nil {
		s.notifyLogbookOfficersOQRS(ctx, logbook, mailer.OQRSNotification{
			LogbookName:       logbook.Name,
			StationCallsign:   station,
			RequesterCallsign: requester,
			RequesterEmail:    email,
			Route:             route,
			IsRerequest:       hasRerequest,
			RerequestReason:   rerequestReason,
			MailingAddress:    mailingAddr,
			Note:              note,
			QSOs:              notifiedQSOs,
		})
	}

	s.deps.Logger.InfoContext(
		ctx,
		"public OQRS request submitted",
		"logbook_id", logbook.ID,
		"station", station,
		"requester", requester,
		"route", route,
		"created", created,
		"matched", matchedCount,
	)

	writeJSON(w, http.StatusCreated, map[string]any{
		"created":            created,
		"matched":            matchedCount,
		"skipped_duplicates": skippedDuplicates,
	})
}

func (s *server) handlePublicOQRSNIL(w http.ResponseWriter, r *http.Request) {
	if !s.requireOQRSEnabled(w, r) {
		return
	}

	var req publicOQRSNILRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if strings.TrimSpace(req.Website) != "" {
		s.deps.Logger.WarnContext(
			r.Context(),
			"OQRS NIL honeypot triggered",
			"client_ip", ClientIP(r.Context()),
			"station", strings.ToUpper(strings.TrimSpace(req.StationCallsign)),
			"call", strings.ToUpper(strings.TrimSpace(req.RequesterCallsign)),
		)
		writeJSON(w, http.StatusCreated, map[string]any{
			"created": 0,
		})
		return
	}

	logbookID := strings.TrimSpace(req.LogbookID)
	station := strings.ToUpper(strings.TrimSpace(req.StationCallsign))
	requester := strings.ToUpper(strings.TrimSpace(req.RequesterCallsign))
	note := strings.TrimSpace(req.Note)

	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook_id is required")
		return
	}
	if station == "" || len(station) > oqrsMaxCallsignLen {
		writeError(w, http.StatusBadRequest, "station_callsign must be between 1 and 32 characters")
		return
	}
	if requester == "" || len(requester) > oqrsMaxCallsignLen {
		writeError(w, http.StatusBadRequest, "requester_callsign must be between 1 and 32 characters")
		return
	}
	email, err := parseOQRSEmail(req.RequesterEmail)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	parsedQSOs, err := parseOQRSQSOInputs(req.QSOs)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusCreated, map[string]any{
			"created": len(parsedQSOs),
		})
		return
	}

	ctx := r.Context()
	var logbook model.Logbook
	if err := s.deps.DB.WithContext(ctx).
		Where("id = ? AND oqrs_enabled = ?", logbookID, true).
		First(&logbook).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "logbook not found or OQRS is disabled")
			return
		}
		s.deps.Logger.ErrorContext(ctx, "failed to load logbook for OQRS NIL report", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load logbook")
		return
	}

	var (
		created      int
		notifiedQSOs = make([]mailer.OQRSNotificationQSO, 0, len(parsedQSOs))
	)

	if err := s.deps.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, slot := range parsedQSOs {
			row := model.OQRSRequest{
				LogbookID:         logbook.ID,
				StationCallsign:   station,
				RequesterCallsign: requester,
				QSODate:           slot.Date,
				QSOTime:           slot.Time,
				Band:              slot.Band,
				Mode:              slot.Mode,
				QSLRoute:          "",
				Status:            model.OQRSStatusNIL,
				RequesterEmail:    email,
				MailingAddress:    "",
				Note:              note,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			created++
			notifiedQSOs = append(notifiedQSOs, mailer.OQRSNotificationQSO{
				Date: slot.Date,
				Time: slot.Time,
				Band: slot.Band,
				Mode: slot.Mode,
			})
		}
		return nil
	}); err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to save OQRS NIL report", "logbook_id", logbook.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to submit Not-in-Log report")
		return
	}

	if logbook.OQRSNotifyEmail && created > 0 && s.deps.Mailer != nil {
		s.notifyLogbookOfficersOQRS(ctx, logbook, mailer.OQRSNotification{
			LogbookName:       logbook.Name,
			StationCallsign:   station,
			RequesterCallsign: requester,
			RequesterEmail:    email,
			IsNIL:             true,
			Note:              note,
			QSOs:              notifiedQSOs,
		})
	}

	s.deps.Logger.InfoContext(
		ctx,
		"public OQRS NIL report submitted",
		"logbook_id", logbook.ID,
		"station", station,
		"requester", requester,
		"route", "NIL",
		"created", created,
		"matched", 0,
	)

	writeJSON(w, http.StatusCreated, map[string]any{
		"created": created,
	})
}

func (s *server) notifyLogbookOfficersOQRS(ctx context.Context, logbook model.Logbook, notif mailer.OQRSNotification) {
	if s.deps.DB == nil || s.deps.Mailer == nil {
		return
	}
	var officers []model.User
	if err := s.deps.DB.WithContext(ctx).
		Joins("JOIN logbook_members ON logbook_members.user_id = users.id").
		Where("logbook_members.logbook_id = ? AND logbook_members.role = ? AND users.disabled = ?", logbook.ID, authz.RoleOfficer, false).
		Find(&officers).Error; err != nil {
		s.deps.Logger.WarnContext(ctx, "failed to load logbook officers for OQRS notification", "logbook_id", logbook.ID, "error", err)
		return
	}
	for _, officer := range officers {
		if to := strings.TrimSpace(officer.Email); to != "" {
			s.deps.Mailer.SendOQRSNotification(ctx, to, notif)
		}
	}
}

func findClosestOQRSQSO(ctx context.Context, db *gorm.DB, logbookID, requester string, slot parsedOQRSQSO) (*model.QSO, error) {
	q := db.WithContext(ctx).
		Where(
			"logbook_id = ? AND UPPER(call) = ? AND (UPPER(mode) = ? OR UPPER(submode) = ?) AND qso_start >= ? AND qso_start <= ?",
			logbookID,
			requester,
			slot.Mode,
			slot.Mode,
			slot.ReqTime.Add(-oqrsMatchWindow),
			slot.ReqTime.Add(oqrsMatchWindow),
		)

	if strings.EqualFold(slot.Band, "SAT") {
		q = q.Where("UPPER(prop_mode) = ?", "SAT")
	} else {
		q = q.Where("UPPER(band) = ?", strings.ToUpper(slot.Band))
	}

	var candidates []model.QSO
	if err := q.Find(&candidates).Error; err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	bestIdx := 0
	bestDelta := absDuration(candidates[0].QSOStart.UTC().Sub(slot.ReqTime))
	for i := 1; i < len(candidates); i++ {
		delta := absDuration(candidates[i].QSOStart.UTC().Sub(slot.ReqTime))
		if delta < bestDelta {
			bestDelta = delta
			bestIdx = i
		}
	}
	best := candidates[bestIdx]
	return &best, nil
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func parseOQRSEmail(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("requester_email is required")
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || strings.TrimSpace(addr.Address) == "" {
		return "", errors.New("requester_email must be a valid email address")
	}
	return strings.TrimSpace(addr.Address), nil
}

func parseOQRSQSOInputs(inputs []publicOQRSQSOInput) ([]parsedOQRSQSO, error) {
	if len(inputs) == 0 || len(inputs) > oqrsMaxQSOsPerReq {
		return nil, fmt.Errorf("qsos must contain between 1 and %d entries", oqrsMaxQSOsPerReq)
	}

	maxDate := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	out := make([]parsedOQRSQSO, 0, len(inputs))

	for i, in := range inputs {
		dateStr := strings.TrimSpace(in.Date)
		parsedDate, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			return nil, fmt.Errorf("qso %d: date must use YYYY-MM-DD format", i+1)
		}
		if parsedDate.Year() < 1900 || parsedDate.After(maxDate) {
			return nil, fmt.Errorf("qso %d: date is out of valid range", i+1)
		}

		normTime, hour, minute, err := parseOQRSTime(in.Time)
		if err != nil {
			return nil, fmt.Errorf("qso %d: %w", i+1, err)
		}

		band := normalizeOQRSBand(in.Band)
		if band == "" || len(band) > oqrsMaxBandLen {
			return nil, fmt.Errorf("qso %d: band is required", i+1)
		}
		mode := strings.ToUpper(strings.TrimSpace(in.Mode))
		if mode == "" || len(mode) > oqrsMaxModeLen {
			return nil, fmt.Errorf("qso %d: mode is required", i+1)
		}

		reqTime := time.Date(parsedDate.Year(), parsedDate.Month(), parsedDate.Day(), hour, minute, 0, 0, time.UTC)
		out = append(out, parsedOQRSQSO{
			Date:    dateStr,
			Time:    normTime,
			Band:    band,
			Mode:    mode,
			ReqTime: reqTime,
		})
	}

	return out, nil
}

func parseOQRSTime(raw string) (string, int, int, error) {
	s := strings.TrimSpace(raw)
	var hourStr, minStr string
	switch len(s) {
	case 4:
		hourStr = s[:2]
		minStr = s[2:]
	case 5:
		if s[2] != ':' {
			return "", 0, 0, errors.New("time must use HH:MM or HHMM format")
		}
		hourStr = s[:2]
		minStr = s[3:]
	default:
		return "", 0, 0, errors.New("time must use HH:MM or HHMM format")
	}

	hour, err := strconv.Atoi(hourStr)
	if err != nil || hour < 0 || hour > 23 {
		return "", 0, 0, errors.New("time must be a valid 24-hour UTC time")
	}
	minute, err := strconv.Atoi(minStr)
	if err != nil || minute < 0 || minute > 59 {
		return "", 0, 0, errors.New("time must be a valid 24-hour UTC time")
	}
	return fmt.Sprintf("%02d:%02d", hour, minute), hour, minute, nil
}

func normalizeOQRSBand(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if strings.EqualFold(trimmed, "SAT") {
		return "SAT"
	}
	return radio.NormalizeBand(trimmed)
}

func oqrsDisplayBand(band, propMode string) string {
	if strings.EqualFold(strings.TrimSpace(propMode), "SAT") {
		return "SAT"
	}
	return normalizeOQRSBand(band)
}

func oqrsDisplayMode(mode, submode string) string {
	if s := strings.TrimSpace(submode); s != "" {
		return strings.ToUpper(s)
	}
	return strings.ToUpper(strings.TrimSpace(mode))
}

func isOQRSRouteAllowed(lb model.Logbook, route string) bool {
	switch route {
	case model.OQRSRouteBureau:
		return lb.OQRSAllowBureau
	case model.OQRSRouteDirect:
		return lb.OQRSAllowDirect
	case model.OQRSRouteElectronic:
		return lb.OQRSAllowElectronic
	default:
		return false
	}
}

func oqrsBandOrderMap() map[string]int {
	bands := radio.Bands()
	order := make(map[string]int, len(bands)+1)
	for i, b := range bands {
		order[b.Name] = i
	}
	order["SAT"] = len(bands) + 1000
	return order
}

func compareOQRSBands(a, b string, order map[string]int) bool {
	oa, oka := order[a]
	ob, okb := order[b]
	if oka && okb {
		return oa < ob
	}
	if oka {
		return true
	}
	if okb {
		return false
	}
	return a < b
}

func demoOQRSLookup(station, call string) publicOQRSLookupResponse {
	if station != "W0NE" {
		return publicOQRSLookupResponse{
			Station:      station,
			Call:         call,
			StationFound: false,
			Logbooks:     []publicOQRSLogbookResult{},
		}
	}

	lb := publicOQRSLogbookResult{
		LogbookID:       "demo-lb-w0ne",
		Name:            "W0NE Club Station",
		StationCallsign: "W0NE",
		OQRSNote:        "Bureau via ARRL or Direct with SASE. Electronic requests are uploaded weekly to LoTW and eQSL.",
		AllowBureau:     true,
		AllowDirect:     true,
		AllowElectronic: true,
		Bands:           []string{},
		Modes:           []string{},
		Slots:           []publicOQRSSlot{},
		TotalQSOs:       0,
	}

	if call == "KF0ACN" {
		lb.Bands = []string{"40m", "20m", "SAT"}
		lb.Modes = []string{"CW", "FM", "FT8"}
		lb.Slots = []publicOQRSSlot{
			{Band: "40m", Mode: "CW", Count: 1},
			{Band: "20m", Mode: "FT8", Count: 2},
			{Band: "SAT", Mode: "FM", Count: 1},
		}
		lb.TotalQSOs = 4
	}

	return publicOQRSLookupResponse{
		Station:      station,
		Call:         call,
		StationFound: true,
		Logbooks:     []publicOQRSLogbookResult{lb},
	}
}
