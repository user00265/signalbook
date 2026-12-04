package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/geo"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/refdata"
	"github.com/user00265/signalbook/internal/store/model"
	"github.com/user00265/signalbook/internal/worker"
)

const (
	qsoConfirmedSQL        = "(qsl_rcvd IN ('Y', 'V') OR lotw_qsl_rcvd IN ('Y', 'V') OR eqsl_qsl_rcvd IN ('Y', 'V') OR qrz_qsl_rcvd IN ('Y', 'V') OR clublog_qsl_rcvd IN ('Y', 'V') OR dcl_qsl_rcvd IN ('Y', 'V'))"
	dashboardRecentQSOLim  = 10
	feedKeyDXpeditions     = "dxpeditions"
	feedKeyContestCalendar = "contest_calendar"
	syncScheduleTaskPrefix = "sync_schedule:"
	minJobsListLimit       = 10
	maxJobsListLimit       = 500
)

type dashboardSummary struct {
	QSOsToday      int64 `json:"qsos_today"`
	QSOsMonth      int64 `json:"qsos_month"`
	QSOsYear       int64 `json:"qsos_year"`
	QSOsTotal      int64 `json:"qsos_total"`
	DXCCWorked     int64 `json:"dxcc_worked"`
	DXCCConfirmed  int64 `json:"dxcc_confirmed"`
	GridsWorked    int64 `json:"grids_worked"`
	GridsConfirmed int64 `json:"grids_confirmed"`
}

type dashboardBandRow struct {
	Band      string `json:"band"`
	QSOs      int64  `json:"qsos"`
	Confirmed int64  `json:"confirmed"`
}

type dashboardModeRow struct {
	Mode string `json:"mode"`
	QSOs int64  `json:"qsos"`
}

type dashboardSolarBand struct {
	Bands string `json:"bands"`
	Day   string `json:"day"`
	Night string `json:"night"`
}

type dashboardSolarResponse struct {
	SFI            int                  `json:"sfi"`
	SN             int                  `json:"sn"`
	AIndex         int                  `json:"a_index"`
	KIndex         int                  `json:"k_index"`
	XRay           string               `json:"xray"`
	SolarWind      string               `json:"solar_wind"`
	Geomag         string               `json:"geomag"`
	SignalNoise    string               `json:"signal_noise"`
	Updated        string               `json:"updated"`
	FetchedAt      *time.Time           `json:"fetched_at,omitempty"`
	Stale          bool                 `json:"stale"`
	Credit         string               `json:"credit"`
	CreditURL      string               `json:"credit_url"`
	BandConditions []dashboardSolarBand `json:"band_conditions"`
}

type systemTaskResponse struct {
	Name          string     `json:"name"`
	Label         string     `json:"label"`
	Cadence       string     `json:"cadence"`
	Enabled       bool       `json:"enabled"`
	LastRun       *time.Time `json:"last_run"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastResult    string     `json:"last_result"`
	LastError     string     `json:"last_error,omitempty"`
}

func (s *server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		s.handleDemoDashboard(w, r)
		return
	}

	ctx := r.Context()
	userID, ok := userIDFromContext(ctx)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var logbookIDs []string
	if requestedID := strings.TrimSpace(r.URL.Query().Get("logbook_id")); requestedID != "" {
		if _, _, allowed := s.requireLogbookRole(w, r, requestedID, authz.ActionViewLogbook); !allowed {
			return
		}
		logbookIDs = []string{requestedID}
	} else {
		if err := s.deps.DB.WithContext(ctx).
			Table("logbooks").
			Select("logbooks.id").
			Joins("JOIN logbook_members ON logbook_members.logbook_id = logbooks.id").
			Where("logbook_members.user_id = ? AND logbooks.is_club = ?", userID, false).
			Pluck("logbooks.id", &logbookIDs).Error; err != nil {
			s.deps.Logger.ErrorContext(ctx, "failed to load personal logbooks for dashboard", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load dashboard")
			return
		}
	}

	stationLocationID := strings.TrimSpace(r.URL.Query().Get("station_location_id"))

	summary := dashboardSummary{}
	byBand := make([]dashboardBandRow, 0)
	byMode := make([]dashboardModeRow, 0)
	recentQSOs := make([]model.QSO, 0)

	if len(logbookIDs) > 0 {
		var err error
		summary, byBand, byMode, recentQSOs, err = s.computeDashboardMetrics(ctx, logbookIDs, stationLocationID)
		if err != nil {
			s.deps.Logger.ErrorContext(ctx, "failed to compute dashboard metrics", "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load dashboard")
			return
		}
	}

	solar := s.loadDashboardSolar(ctx)
	allDXP := s.loadCachedDXpeditions(ctx)
	dxpeditions := make([]refdata.DXpeditionItem, 0, len(allDXP))
	for _, d := range allDXP {
		if d.InProgress {
			dxpeditions = append(dxpeditions, d)
		}
	}
	if len(dxpeditions) == 0 {
		for _, d := range allDXP {
			if !d.Ended {
				dxpeditions = append(dxpeditions, d)
			}
		}
	}
	allContests := s.loadCachedContests(ctx)
	now := time.Now().UTC()
	upcomingContests := make([]refdata.ContestItem, 0, len(allContests))
	for _, c := range allContests {
		if c.InProgress {
			continue
		}
		if c.EndUTC != nil && !c.EndUTC.After(now) {
			continue
		}
		upcomingContests = append(upcomingContests, c)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"summary":     summary,
		"by_band":     byBand,
		"by_mode":     byMode,
		"solar":       solar,
		"dxpeditions": dxpeditions,
		"contests":    upcomingContests,
		"recent_qsos": recentQSOs,
	})
}

func (s *server) computeDashboardMetrics(
	ctx context.Context,
	logbookIDs []string,
	stationLocationID string,
) (dashboardSummary, []dashboardBandRow, []dashboardModeRow, []model.QSO, error) {
	var summary dashboardSummary

	now := time.Now().UTC()
	// Half-open UTC time ranges: Start inclusive, End exclusive.
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	todayEnd := todayStart.AddDate(0, 0, 1)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	monthEnd := monthStart.AddDate(0, 1, 0)
	yearStart := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.UTC)
	yearEnd := yearStart.AddDate(1, 0, 0)

	base := s.deps.DB.WithContext(ctx).Model(&model.QSO{}).Where("logbook_id IN ?", logbookIDs)
	if stationLocationID != "" {
		base = base.Where("station_location_id = ?", stationLocationID)
	}

	if err := base.Session(&gorm.Session{}).Count(&summary.QSOsTotal).Error; err != nil {
		return summary, nil, nil, nil, err
	}
	if err := base.Session(&gorm.Session{}).
		Where("qso_start >= ? AND qso_start < ?", todayStart, todayEnd).
		Count(&summary.QSOsToday).Error; err != nil {
		return summary, nil, nil, nil, err
	}
	if err := base.Session(&gorm.Session{}).
		Where("qso_start >= ? AND qso_start < ?", monthStart, monthEnd).
		Count(&summary.QSOsMonth).Error; err != nil {
		return summary, nil, nil, nil, err
	}
	if err := base.Session(&gorm.Session{}).
		Where("qso_start >= ? AND qso_start < ?", yearStart, yearEnd).
		Count(&summary.QSOsYear).Error; err != nil {
		return summary, nil, nil, nil, err
	}

	if err := base.Session(&gorm.Session{}).
		Where("dxcc > 0").
		Distinct("dxcc").
		Count(&summary.DXCCWorked).Error; err != nil {
		return summary, nil, nil, nil, err
	}
	if err := base.Session(&gorm.Session{}).
		Where("dxcc > 0 AND " + qsoConfirmedSQL).
		Distinct("dxcc").
		Count(&summary.DXCCConfirmed).Error; err != nil {
		return summary, nil, nil, nil, err
	}

	if err := base.Session(&gorm.Session{}).
		Select("COUNT(DISTINCT UPPER(SUBSTR(grid, 1, 4)))").
		Where("grid <> ''").
		Scan(&summary.GridsWorked).Error; err != nil {
		return summary, nil, nil, nil, err
	}
	if err := base.Session(&gorm.Session{}).
		Select("COUNT(DISTINCT UPPER(SUBSTR(grid, 1, 4)))").
		Where("grid <> '' AND " + qsoConfirmedSQL).
		Scan(&summary.GridsConfirmed).Error; err != nil {
		return summary, nil, nil, nil, err
	}

	byBand := make([]dashboardBandRow, 0)
	if err := base.Session(&gorm.Session{}).
		Select("band, COUNT(*) AS qsos, SUM(CASE WHEN "+qsoConfirmedSQL+" THEN 1 ELSE 0 END) AS confirmed").
		Where("band <> ''").
		Group("band").
		Order("qsos DESC, band ASC").
		Scan(&byBand).Error; err != nil {
		return summary, nil, nil, nil, err
	}

	byMode := make([]dashboardModeRow, 0)
	if err := base.Session(&gorm.Session{}).
		Select("CASE WHEN submode <> '' THEN submode ELSE mode END AS mode, COUNT(*) AS qsos").
		Where("mode <> ''").
		Group("CASE WHEN submode <> '' THEN submode ELSE mode END").
		Order("qsos DESC, mode ASC").
		Scan(&byMode).Error; err != nil {
		return summary, nil, nil, nil, err
	}

	recentQSOs := make([]model.QSO, 0)
	if err := base.Session(&gorm.Session{}).
		Order("qso_start DESC, id DESC").
		Limit(dashboardRecentQSOLim).
		Find(&recentQSOs).Error; err != nil {
		return summary, nil, nil, nil, err
	}
	for i := range recentQSOs {
		if recentQSOs[i].CountryCode == "" && recentQSOs[i].DXCC > 0 {
			recentQSOs[i].CountryCode = refdata.DXCCCountryCode(recentQSOs[i].DXCC)
		}
	}
	s.attachQSOActivity(ctx, recentQSOs)

	return summary, byBand, byMode, recentQSOs, nil
}

func (s *server) loadDashboardSolar(ctx context.Context) dashboardSolarResponse {
	resp := dashboardSolarResponse{
		Stale:          true,
		Credit:         demoHamQSLCredit,
		CreditURL:      demoHamQSLCreditURL,
		BandConditions: make([]dashboardSolarBand, 0),
	}
	if s.deps.RefData == nil {
		return resp
	}

	snap, err := s.deps.RefData.GetSolar(ctx)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			s.deps.Logger.WarnContext(ctx, "failed to load cached solar snapshot", "error", err)
		}
		return resp
	}

	updated := ""
	if parsed := refdata.ParseFlexibleTime(snap.SourceUpdated); parsed != nil {
		updated = parsed.UTC().Format(time.RFC3339)
	}
	if updated == "" && !snap.FetchedAt.IsZero() {
		updated = snap.FetchedAt.UTC().Format(time.RFC3339)
	}
	fetchedAt := snap.FetchedAt.UTC()

	resp.SFI = snap.SFI
	resp.SN = snap.Sunspots
	resp.AIndex = snap.AIndex
	resp.KIndex = snap.KIndex
	resp.XRay = snap.XRay
	resp.SolarWind = snap.SolarWind
	resp.Geomag = snap.GeomagneticField
	resp.SignalNoise = snap.SignalNoise
	resp.Updated = updated
	resp.FetchedAt = &fetchedAt
	resp.Stale = snap.Stale
	resp.BandConditions = buildSolarBandConditions(snap.ConditionsJSON)
	return resp
}

func buildSolarBandConditions(rawJSON string) []dashboardSolarBand {
	if strings.TrimSpace(rawJSON) == "" {
		return make([]dashboardSolarBand, 0)
	}

	var raw []refdata.SolarBandCondition
	if err := json.Unmarshal([]byte(rawJSON), &raw); err != nil {
		return make([]dashboardSolarBand, 0)
	}

	order := make([]string, 0, len(raw))
	byBand := make(map[string]*dashboardSolarBand, len(raw))
	for _, item := range raw {
		band := strings.TrimSpace(item.Band)
		if band == "" {
			continue
		}
		row, exists := byBand[band]
		if !exists {
			row = &dashboardSolarBand{Bands: band}
			byBand[band] = row
			order = append(order, band)
		}
		switch strings.ToLower(strings.TrimSpace(item.Time)) {
		case "day":
			row.Day = strings.TrimSpace(item.Condition)
		case "night":
			row.Night = strings.TrimSpace(item.Condition)
		}
	}

	out := make([]dashboardSolarBand, 0, len(order))
	for _, band := range order {
		out = append(out, *byBand[band])
	}
	return out
}

func (s *server) loadCachedDXpeditions(ctx context.Context) []refdata.DXpeditionItem {
	items := make([]refdata.DXpeditionItem, 0)
	if s.deps.RefData == nil {
		return items
	}
	cache, err := s.deps.RefData.GetFeedCache(ctx, feedKeyDXpeditions)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			s.deps.Logger.WarnContext(ctx, "failed to load cached DXpeditions feed", "error", err)
		}
		return items
	}
	if err := json.Unmarshal([]byte(cache.Payload), &items); err != nil {
		s.deps.Logger.WarnContext(ctx, "failed to decode cached DXpeditions feed", "error", err)
		return make([]refdata.DXpeditionItem, 0)
	}
	now := time.Now().UTC()
	for i := range items {
		refdata.EnrichDXpeditionWindow(&items[i], now)
	}
	return items
}

func (s *server) loadCachedContests(ctx context.Context) []refdata.ContestItem {
	items := make([]refdata.ContestItem, 0)
	if s.deps.RefData == nil {
		return items
	}
	cache, err := s.deps.RefData.GetFeedCache(ctx, feedKeyContestCalendar)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			s.deps.Logger.WarnContext(ctx, "failed to load cached contest calendar feed", "error", err)
		}
		return items
	}
	if err := json.Unmarshal([]byte(cache.Payload), &items); err != nil {
		s.deps.Logger.WarnContext(ctx, "failed to decode cached contest calendar feed", "error", err)
		return make([]refdata.ContestItem, 0)
	}
	now := time.Now().UTC()
	for i := range items {
		refdata.EnrichContestWindow(&items[i], now)
	}
	return items
}

func (s *server) handleRefdataDXpeditions(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		ongoing := []map[string]any{
			{"call": "3Y0K", "entity": "Bouvet Island", "country_code": "bv", "start_date": "2026-12-01", "end_date": "2026-12-14", "modes": "CW, SSB, FT8", "qsl_via": "M0OXO", "in_progress": true},
			{"call": "VP6G", "entity": "Pitcairn Island", "country_code": "pn", "start_date": "2026-11-26", "end_date": "2026-12-05", "modes": "CW, FT8", "qsl_via": "LoTW", "in_progress": true},
		}
		upcoming := []map[string]any{
			{"call": "XR0Z", "entity": "Juan Fernandez Islands", "country_code": "cl", "start_date": "2026-12-05", "end_date": "2026-12-15", "modes": "CW, SSB, FT8", "qsl_via": "LoTW", "in_progress": false},
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ongoing":  ongoing,
			"upcoming": upcoming,
			"items":    append(append([]map[string]any{}, ongoing...), upcoming...),
		})
		return
	}

	all := s.loadCachedDXpeditions(r.Context())
	ongoing := make([]refdata.DXpeditionItem, 0)
	upcoming := make([]refdata.DXpeditionItem, 0)
	for _, item := range all {
		if item.Ended {
			continue
		}
		if item.InProgress {
			ongoing = append(ongoing, item)
		} else {
			upcoming = append(upcoming, item)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ongoing":  ongoing,
		"upcoming": upcoming,
		"items":    append(append([]refdata.DXpeditionItem{}, ongoing...), upcoming...),
	})
}

func (s *server) handleRefdataContests(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		now := time.Now().UTC()
		startOngoing := now.Add(-2 * time.Hour)
		endOngoing := now.Add(4 * time.Hour)
		startNext := now.Add(24 * time.Hour)
		endNext := now.Add(72 * time.Hour)
		ongoing := []refdata.ContestItem{
			{Title: "CWops Test (CWT)", Link: "https://www.contestcalendar.com/", Description: "Ongoing session", StartUTC: &startOngoing, EndUTC: &endOngoing, InProgress: true},
		}
		upcoming := []refdata.ContestItem{
			{Title: "ARRL 160-Meter Contest", Link: "https://www.contestcalendar.com/", Description: "2200Z, Dec 4 to 1600Z, Dec 6", StartUTC: &startNext, EndUTC: &endNext},
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ongoing":  ongoing,
			"upcoming": upcoming,
			"items":    append(append([]refdata.ContestItem{}, ongoing...), upcoming...),
		})
		return
	}

	now := time.Now().UTC()
	all := s.loadCachedContests(r.Context())
	ongoing := make([]refdata.ContestItem, 0)
	upcoming := make([]refdata.ContestItem, 0)
	for _, item := range all {
		if item.InProgress {
			ongoing = append(ongoing, item)
			continue
		}
		// Skip contests that have already ended.
		if item.EndUTC != nil && !item.EndUTC.After(now) {
			continue
		}
		upcoming = append(upcoming, item)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ongoing":  ongoing,
		"upcoming": upcoming,
		"items":    append(append([]refdata.ContestItem{}, ongoing...), upcoming...),
	})
}

func (s *server) handleLookupActivity(w http.ResponseWriter, r *http.Request) {
	call := strings.ToUpper(strings.TrimSpace(chi.URLParam(r, "call")))
	if call == "" {
		writeError(w, http.StatusBadRequest, "callsign is required")
		return
	}

	if s.deps.RefData == nil {
		lotwLast := "2026-11-26"
		eqslLast := "2026-11-20"
		eqslAG := true
		for _, fixture := range demoQSOFixtures() {
			if strings.EqualFold(fixture.Call, call) {
				lotwLast = fixture.Activity.LoTWLastUpload
				eqslLast = fixture.Activity.EQSLLastUpload
				eqslAG = fixture.Activity.EQSLAG
				break
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"callsign":         call,
			"lotw_last_upload": lotwLast,
			"eqsl_last_upload": eqslLast,
			"eqsl_ag":          eqslAG,
		})
		return
	}

	records, err := s.deps.RefData.LookupActivity(r.Context(), call)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to look up service activity", "callsign", call, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to look up service activity")
		return
	}

	var lotwLast string
	if rec, ok := records["lotw"]; ok && rec.LastActivityAt != nil {
		lotwLast = rec.LastActivityAt.UTC().Format(time.RFC3339)
	}

	var eqslLast string
	var eqslAG bool
	if rec, ok := records["eqsl"]; ok {
		if rec.LastActivityAt != nil {
			eqslLast = rec.LastActivityAt.UTC().Format(time.RFC3339)
		}
		eqslAG = rec.EQSLAG
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"callsign":         call,
		"lotw_last_upload": lotwLast,
		"eqsl_last_upload": eqslLast,
		"eqsl_ag":          eqslAG,
	})
}

func (s *server) handleSystemTasks(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		s.handleDemoSystem(w, r)
		return
	}

	ctx := r.Context()

	instances := make([]model.InstanceHeartbeat, 0)
	if s.deps.Leases != nil {
		list, err := s.deps.Leases.ListInstances(ctx)
		if err != nil {
			s.deps.Logger.ErrorContext(ctx, "failed to list live instances", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load instance status")
			return
		}
		if list != nil {
			instances = list
		}
	}

	stateByName := make(map[string]model.RefTaskState)
	if s.deps.RefData != nil {
		states, err := s.deps.RefData.ListTaskStates(ctx)
		if err != nil {
			s.deps.Logger.ErrorContext(ctx, "failed to list reference data task states", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load scheduled tasks")
			return
		}
		for _, st := range states {
			stateByName[st.TaskName] = st
		}
	}

	defs := worker.RefTaskDefs()
	tasks := make([]systemTaskResponse, 0, len(defs))
	for _, def := range defs {
		item := systemTaskResponse{
			Name:    def.Name,
			Label:   def.Label,
			Cadence: def.Cadence,
			Enabled: true,
		}
		if st, ok := stateByName[def.Name]; ok {
			item.Enabled = st.Enabled
			if strings.TrimSpace(st.Cadence) != "" {
				item.Cadence = st.Cadence
			}
			item.LastRun = st.LastRunAt
			item.LastSuccessAt = st.LastSuccessAt
			item.LastResult = st.LastResult
			item.LastError = st.LastError
		}
		tasks = append(tasks, item)
	}

	var schedules []model.SyncSchedule
	if err := s.deps.DB.WithContext(ctx).
		Order("provider ASC, logbook_id ASC").
		Find(&schedules).Error; err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to list sync schedules", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load scheduled tasks")
		return
	}
	if len(schedules) > 0 {
		lbIDSet := make(map[string]struct{}, len(schedules))
		lbIDs := make([]string, 0, len(schedules))
		for _, sched := range schedules {
			if sched.LogbookID == "" {
				continue
			}
			if _, seen := lbIDSet[sched.LogbookID]; !seen {
				lbIDSet[sched.LogbookID] = struct{}{}
				lbIDs = append(lbIDs, sched.LogbookID)
			}
		}
		logbooksByID := make(map[string]model.Logbook, len(lbIDs))
		if len(lbIDs) > 0 {
			var logbooks []model.Logbook
			if err := s.deps.DB.WithContext(ctx).
				Select("id", "name", "callsign").
				Where("id IN ?", lbIDs).
				Find(&logbooks).Error; err != nil {
				s.deps.Logger.ErrorContext(ctx, "failed to load logbooks for sync schedules", "error", err)
				writeError(w, http.StatusInternalServerError, "failed to load scheduled tasks")
				return
			}
			for _, lb := range logbooks {
				logbooksByID[lb.ID] = lb
			}
		}
		for _, sched := range schedules {
			tasks = append(tasks, buildSyncScheduleTaskResponse(sched, logbooksByID))
		}
	}

	jobsLimit := defaultJobsListLimit
	if raw := strings.TrimSpace(r.URL.Query().Get("jobs_limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			if parsed < minJobsListLimit {
				parsed = minJobsListLimit
			} else if parsed > maxJobsListLimit {
				parsed = maxJobsListLimit
			}
			jobsLimit = parsed
		}
	}

	jobs := make([]queue.Job, 0)
	if s.deps.Queue != nil {
		list, err := s.deps.Queue.List(ctx, jobsLimit)
		if err != nil {
			s.deps.Logger.ErrorContext(ctx, "failed to list background jobs", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load background jobs")
			return
		}
		if list != nil {
			jobs = list
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"instances": instances,
		"tasks":     tasks,
		"jobs":      jobs,
	})
}

func (s *server) handleRunSystemTask(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(chi.URLParam(r, "name"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "task name is required")
		return
	}

	if s.deps.DB == nil {
		jobID, err := id.New()
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to generate demo task job ID", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to enqueue task")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"task":    name,
			"job_id":  jobID,
			"status":  "queued",
			"message": "Task run queued in demo mode",
		})
		return
	}

	isSyncSchedule := strings.HasPrefix(name, syncScheduleTaskPrefix)
	if !isSyncSchedule && !isKnownRefTask(name) {
		writeError(w, http.StatusBadRequest, "unknown reference data task")
		return
	}

	ctx := r.Context()
	userID, ok := userIDFromContext(ctx)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	var user model.User
	if err := s.deps.DB.WithContext(ctx).Where("id = ?", userID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		s.deps.Logger.ErrorContext(ctx, "failed to load user for task run authorization", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to authorize request")
		return
	}
	if !user.IsAdmin {
		writeError(w, http.StatusForbidden, "admin privileges required")
		return
	}

	if s.deps.Queue == nil {
		writeError(w, http.StatusServiceUnavailable, "background job queue is not configured")
		return
	}

	if isSyncSchedule {
		schedID := strings.TrimSpace(strings.TrimPrefix(name, syncScheduleTaskPrefix))
		if schedID == "" {
			writeError(w, http.StatusBadRequest, "sync schedule ID is required")
			return
		}
		var sched model.SyncSchedule
		if err := s.deps.DB.WithContext(ctx).Where("id = ?", schedID).First(&sched).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeError(w, http.StatusNotFound, "sync schedule not found")
				return
			}
			s.deps.Logger.ErrorContext(ctx, "failed to load sync schedule", "schedule_id", schedID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to load sync schedule")
			return
		}

		result, err := worker.EnqueueSyncSchedule(ctx, s.deps.Queue, sched)
		if err != nil {
			s.deps.Logger.ErrorContext(ctx, "failed to enqueue sync schedule", "schedule_id", sched.ID, "user_id", userID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to enqueue task")
			return
		}

		now := time.Now().UTC()
		if err := s.deps.DB.WithContext(ctx).
			Model(&model.SyncSchedule{}).
			Where("id = ?", sched.ID).
			Updates(map[string]any{
				"last_run_at": now,
				"last_result": result,
				"updated_at":  now,
			}).Error; err != nil {
			s.deps.Logger.WarnContext(ctx, "failed to update sync schedule status", "schedule_id", sched.ID, "error", err)
		}

		writeJSON(w, http.StatusAccepted, map[string]any{
			"task":   name,
			"status": "queued",
			"result": result,
		})
		return
	}

	jobID, err := s.deps.Queue.Enqueue(ctx, name, nil, queue.EnqueueOptions{})
	if err != nil {
		s.deps.Logger.ErrorContext(ctx, "failed to enqueue reference data task", "task", name, "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue task")
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"task":   name,
		"job_id": jobID,
		"status": "queued",
	})
}

func (s *server) handleAdminUpdateSystemTask(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(chi.URLParam(r, "name"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "task name is required")
		return
	}

	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled boolean is required")
		return
	}

	if strings.HasPrefix(name, syncScheduleTaskPrefix) {
		schedID := strings.TrimSpace(strings.TrimPrefix(name, syncScheduleTaskPrefix))
		if schedID == "" {
			writeError(w, http.StatusBadRequest, "sync schedule ID is required")
			return
		}
		if s.deps.DB == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"task": systemTaskResponse{
					Name:    name,
					Enabled: *req.Enabled,
				},
			})
			return
		}
		if _, ok := s.requireAdmin(w, r); !ok {
			return
		}

		ctx := r.Context()
		var sched model.SyncSchedule
		if err := s.deps.DB.WithContext(ctx).Where("id = ?", schedID).First(&sched).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeError(w, http.StatusNotFound, "sync schedule not found")
				return
			}
			s.deps.Logger.ErrorContext(ctx, "failed to load sync schedule", "schedule_id", schedID, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to update task state")
			return
		}

		now := time.Now().UTC()
		if err := s.deps.DB.WithContext(ctx).
			Model(&model.SyncSchedule{}).
			Where("id = ?", sched.ID).
			Updates(map[string]any{
				"enabled":    *req.Enabled,
				"updated_at": now,
			}).Error; err != nil {
			s.deps.Logger.ErrorContext(ctx, "failed to update sync schedule enabled state", "schedule_id", sched.ID, "enabled", *req.Enabled, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to update task state")
			return
		}
		sched.Enabled = *req.Enabled
		sched.UpdatedAt = now

		logbooksByID := make(map[string]model.Logbook, 1)
		if sched.LogbookID != "" {
			var lb model.Logbook
			if err := s.deps.DB.WithContext(ctx).
				Select("id", "name", "callsign").
				Where("id = ?", sched.LogbookID).
				First(&lb).Error; err == nil {
				logbooksByID[lb.ID] = lb
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"task": buildSyncScheduleTaskResponse(sched, logbooksByID),
		})
		return
	}

	def, ok := findRefTaskDef(name)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown reference data task")
		return
	}

	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"task": systemTaskResponse{
				Name:    def.Name,
				Label:   def.Label,
				Cadence: def.Cadence,
				Enabled: *req.Enabled,
			},
		})
		return
	}

	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	if s.deps.RefData == nil {
		writeError(w, http.StatusServiceUnavailable, "reference data service is not configured")
		return
	}

	st, err := s.deps.RefData.SetTaskEnabled(r.Context(), def.Name, def.Cadence, *req.Enabled)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to update reference data task enabled state", "task", def.Name, "enabled", *req.Enabled, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to update task state")
		return
	}

	cadence := def.Cadence
	if strings.TrimSpace(st.Cadence) != "" {
		cadence = st.Cadence
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"task": systemTaskResponse{
			Name:          def.Name,
			Label:         def.Label,
			Cadence:       cadence,
			Enabled:       st.Enabled,
			LastRun:       st.LastRunAt,
			LastSuccessAt: st.LastSuccessAt,
			LastResult:    st.LastResult,
			LastError:     st.LastError,
		},
	})
}

func syncProviderLabel(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "lotw":
		return "LoTW"
	case "qrz":
		return "QRZ.com Logbook"
	case "clublog":
		return "ClubLog"
	case "eqsl":
		return "eQSL.cc"
	case "hrdlog":
		return "HRDlog"
	case "hamqth":
		return "HamQTH"
	case "dxqso":
		return "DxQSO"
	case "potacat":
		return "POTACAT"
	case "dcl":
		return "DARC DCL"
	case "webadif":
		return "WebADIF"
	default:
		p := strings.TrimSpace(provider)
		if p == "" {
			return "Sync"
		}
		return p
	}
}

func formatSyncScheduleCadence(intervalMinutes int) string {
	switch {
	case intervalMinutes <= 0 || intervalMinutes == 60:
		return "hourly"
	case intervalMinutes == 1440:
		return "daily"
	case intervalMinutes == 10080:
		return "weekly"
	case intervalMinutes%60 == 0:
		return fmt.Sprintf("every %dh", intervalMinutes/60)
	default:
		return fmt.Sprintf("every %dm", intervalMinutes)
	}
}

func buildSyncScheduleTaskResponse(sched model.SyncSchedule, logbooks map[string]model.Logbook) systemTaskResponse {
	lbLabel := sched.LogbookID
	if lb, ok := logbooks[sched.LogbookID]; ok {
		switch {
		case strings.TrimSpace(lb.Name) != "":
			lbLabel = strings.TrimSpace(lb.Name)
		case strings.TrimSpace(lb.Callsign) != "":
			lbLabel = strings.TrimSpace(lb.Callsign)
		}
	}
	dir := strings.ToLower(strings.TrimSpace(sched.Direction))
	if dir == "" {
		dir = "upload"
	}

	item := systemTaskResponse{
		Name:       syncScheduleTaskPrefix + sched.ID,
		Label:      fmt.Sprintf("%s Sync — %s (%s)", syncProviderLabel(sched.Provider), lbLabel, dir),
		Cadence:    formatSyncScheduleCadence(sched.IntervalMinutes),
		Enabled:    sched.Enabled,
		LastRun:    sched.LastRunAt,
		LastResult: sched.LastResult,
	}
	lowerResult := strings.ToLower(strings.TrimSpace(sched.LastResult))
	if strings.HasPrefix(lowerResult, "error:") || strings.HasPrefix(lowerResult, "auto-disabled:") {
		item.LastError = sched.LastResult
	}
	return item
}

func findRefTaskDef(name string) (worker.RefTaskDef, bool) {
	for _, def := range worker.RefTaskDefs() {
		if def.Name == name {
			return def, true
		}
	}
	return worker.RefTaskDef{}, false
}

func isKnownRefTask(name string) bool {
	_, ok := findRefTaskDef(name)
	return ok
}

type hamOfNoteItem struct {
	Call        string `json:"call"`
	Description string `json:"description"`
	LinkName    string `json:"link_name,omitempty"`
	LinkURL     string `json:"link_url,omitempty"`
}

type awardRefItem struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Country string `json:"country"`
	Grid    string `json:"grid"`
}

var likeWildcardStripper = strings.NewReplacer("%", "", "_", "")

func (s *server) handleRefdataLookup(w http.ResponseWriter, r *http.Request) {
	q := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("q")))
	scp := make([]string, 0)
	hams := make([]hamOfNoteItem, 0)
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"scp":          scp,
			"hams_of_note": hams,
		})
		return
	}

	baseCall := callsign.ParseCallsign(q).Base

	if s.deps.DB == nil {
		demoSCP := []string{
			"DL1ABC", "G3PQA", "JA1YVT", "K1JT", "K5UR", "K6WX",
			"KF0ACN", "KP4JRS", "N0HAM", "PY2EX", "VE3VIG", "VK2BKM",
			"W0NE", "W1AW", "W1AW/P",
		}
		for _, c := range demoSCP {
			if strings.HasPrefix(c, q) {
				scp = append(scp, c)
				if len(scp) >= 15 {
					break
				}
			}
		}
		demoHams := []hamOfNoteItem{
			{Call: "W1AW", Description: "ARRL Headquarters Station"},
			{Call: "K1JT", Description: "Joe Taylor, creator of WSJT-X and FT8"},
			{Call: "KF0ACN", Description: "Demo Station Operator"},
		}
		for _, h := range demoHams {
			if h.Call == q || (baseCall != "" && h.Call == baseCall) {
				hams = append(hams, h)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"scp":          scp,
			"hams_of_note": hams,
		})
		return
	}

	prefix := likeWildcardStripper.Replace(q)
	if prefix != "" {
		if err := s.deps.DB.WithContext(r.Context()).
			Model(&model.SCPCallsign{}).
			Where("callsign LIKE ?", prefix+"%").
			Order("callsign ASC").
			Limit(15).
			Pluck("callsign", &scp).Error; err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to query SCP callsigns", "prefix", prefix, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to look up SCP callsigns")
			return
		}
		if scp == nil {
			scp = make([]string, 0)
		}
	}

	candidates := []string{q}
	if baseCall != "" && baseCall != q {
		candidates = append(candidates, baseCall)
	}
	var notes []model.HamOfNote
	if err := s.deps.DB.WithContext(r.Context()).
		Where("callsign IN ?", candidates).
		Order("callsign ASC").
		Find(&notes).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to query hams of note", "callsign", q, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to look up hams of note")
		return
	}
	for _, n := range notes {
		hams = append(hams, hamOfNoteItem{
			Call:        n.Callsign,
			Description: n.Description,
			LinkName:    n.LinkName,
			LinkURL:     n.LinkURL,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"scp":          scp,
		"hams_of_note": hams,
	})
}

func (s *server) handleRefdataAwards(w http.ResponseWriter, r *http.Request) {
	program := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("program")))
	switch program {
	case "sota", "pota", "wwff", "iota", "dok", "rda":
	default:
		writeError(w, http.StatusBadRequest, "program must be one of sota, pota, wwff, iota, dok, rda")
		return
	}

	q := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("q")))
	items := make([]awardRefItem, 0)

	if s.deps.DB == nil {
		demoRefs := map[string][]awardRefItem{
			"pota": {
				{Code: "US-0001", Name: "Acadia National Park", Country: "US-ME", Grid: "FN54"},
				{Code: "US-1234", Name: "Fort Snelling State Park", Country: "US-MN", Grid: "EN34"},
				{Code: "US-2485", Name: "Minnehaha Regional Park", Country: "US-MN", Grid: "EN34"},
			},
			"sota": {
				{Code: "W0M/SD-001", Name: "Black Elk Peak", Country: "South Dakota", Grid: "DN83"},
				{Code: "W7W/KG-001", Name: "Mount Rainier", Country: "Washington", Grid: "CN96"},
			},
			"wwff": {
				{Code: "KFF-0001", Name: "Acadia National Park", Country: "United States", Grid: "FN54"},
				{Code: "DLFF-0001", Name: "Bayerischer Wald", Country: "Germany", Grid: "JN68"},
			},
			"iota": {
				{Code: "EU-005", Name: "Great Britain", Country: "United Kingdom", Grid: "IO91"},
				{Code: "NA-001", Name: "Bahamas", Country: "Bahamas", Grid: "FL15"},
			},
			"dok": {
				{Code: "A01", Name: "Freiburg", Country: "Baden", Grid: "JN37"},
				{Code: "B12", Name: "Nuremberg", Country: "Franken", Grid: "JN59"},
			},
			"rda": {
				{Code: "MO-01", Name: "Balashikha", Country: "Moscow Oblast", Grid: "KO85"},
				{Code: "SP-01", Name: "Admiralteysky", Country: "Saint Petersburg", Grid: "KO59"},
			},
		}
		for _, item := range demoRefs[program] {
			if q == "" || strings.HasPrefix(strings.ToUpper(item.Code), q) {
				items = append(items, item)
				if len(items) >= 20 {
					break
				}
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}

	prefix := likeWildcardStripper.Replace(q)
	query := s.deps.DB.WithContext(r.Context()).
		Model(&model.AwardReference{}).
		Where("program = ? AND active = ?", program, true)
	if prefix != "" {
		query = query.Where("UPPER(reference) LIKE ?", prefix+"%")
	}

	var rows []model.AwardReference
	if err := query.Order("reference ASC").Limit(20).Find(&rows).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to query award references", "program", program, "prefix", prefix, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to look up award references")
		return
	}

	for _, row := range rows {
		items = append(items, awardRefItem{
			Code:    row.Reference,
			Name:    row.Name,
			Country: row.LocationDesc,
			Grid:    row.Grid,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) handleRefdataVUCC(w http.ResponseWriter, r *http.Request) {
	grid := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("grid")))
	if len(grid) > 4 {
		grid = grid[:4]
	}
	if len(grid) != 4 {
		writeError(w, http.StatusBadRequest, "grid must be a 4-character Maidenhead locator")
		return
	}

	if s.deps.DB == nil {
		valid := grid[0] >= 'A' && grid[0] <= 'R' &&
			grid[1] >= 'A' && grid[1] <= 'R' &&
			grid[2] >= '0' && grid[2] <= '9' &&
			grid[3] >= '0' && grid[3] <= '9'
		writeJSON(w, http.StatusOK, map[string]any{
			"grid":       grid,
			"valid_vucc": valid,
		})
		return
	}

	var count int64
	if err := s.deps.DB.WithContext(r.Context()).
		Model(&model.VUCCGrid{}).
		Where("UPPER(gridsquare) = ?", grid).
		Count(&count).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to query VUCC grids", "grid", grid, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to check VUCC grid")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"grid":       grid,
		"valid_vucc": count > 0,
	})
}

type dxccEntityOption struct {
	ADIF   int    `json:"adif"`
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
}

func defaultDXCCEntityOptions() []dxccEntityOption {
	return []dxccEntityOption{
		{ADIF: 6, Name: "Alaska", Prefix: "KL"},
		{ADIF: 150, Name: "Australia", Prefix: "VK"},
		{ADIF: 108, Name: "Brazil", Prefix: "PY"},
		{ADIF: 1, Name: "Canada", Prefix: "VE"},
		{ADIF: 223, Name: "England", Prefix: "G"},
		{ADIF: 230, Name: "Federal Republic of Germany", Prefix: "DL"},
		{ADIF: 227, Name: "France", Prefix: "F"},
		{ADIF: 110, Name: "Hawaii", Prefix: "KH6"},
		{ADIF: 248, Name: "Italy", Prefix: "I"},
		{ADIF: 339, Name: "Japan", Prefix: "JA"},
		{ADIF: 50, Name: "Mexico", Prefix: "XE"},
		{ADIF: 263, Name: "Netherlands", Prefix: "PA"},
		{ADIF: 170, Name: "New Zealand", Prefix: "ZL"},
		{ADIF: 269, Name: "Poland", Prefix: "SP"},
		{ADIF: 202, Name: "Puerto Rico", Prefix: "KP4"},
		{ADIF: 281, Name: "Spain", Prefix: "EA"},
		{ADIF: 284, Name: "Sweden", Prefix: "SM"},
		{ADIF: 287, Name: "Switzerland", Prefix: "HB"},
		{ADIF: 291, Name: "United States of America", Prefix: "K"},
	}
}

func (s *server) handleRefdataDXCC(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"items": defaultDXCCEntityOptions(),
		})
		return
	}

	includeDeleted := r.URL.Query().Get("include_deleted") == "1" ||
		strings.EqualFold(r.URL.Query().Get("include_deleted"), "true")

	q := s.deps.DB.WithContext(r.Context()).Model(&model.DXCCEntity{})
	if !includeDeleted {
		q = q.Where("end_date IS NULL")
	}

	var rows []model.DXCCEntity
	if err := q.Order("name ASC, adif ASC").Find(&rows).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to list DXCC entities", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load DXCC entities")
		return
	}

	items := make([]dxccEntityOption, 0, len(rows))
	for _, row := range rows {
		if row.ADIF <= 0 || strings.TrimSpace(row.Name) == "" {
			continue
		}
		items = append(items, dxccEntityOption{
			ADIF:   row.ADIF,
			Name:   row.Name,
			Prefix: row.Prefix,
		})
	}
	if len(items) == 0 {
		items = defaultDXCCEntityOptions()
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

func (s *server) handleRefdataGridLookup(w http.ResponseWriter, r *http.Request) {
	rawGrid := strings.TrimSpace(r.URL.Query().Get("grid"))
	grid := strings.ToUpper(rawGrid)
	lat, lon, ok := geo.GridToLatLon(grid)
	if !ok {
		writeError(w, http.StatusBadRequest, "grid must be a valid 4- or 6-character Maidenhead locator")
		return
	}

	if s.deps.DB == nil || s.deps.RefData == nil {
		res := demoGridLookup(grid, lat, lon)
		writeJSON(w, http.StatusOK, res)
		return
	}

	res, err := s.deps.RefData.LookupGrid(r.Context(), grid)
	if err != nil {
		if errors.Is(err, refdata.ErrInvalidGrid) {
			writeError(w, http.StatusBadRequest, "grid must be a valid 4- or 6-character Maidenhead locator")
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to look up grid metadata", "grid", grid, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to look up grid metadata")
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func demoGridLookup(grid string, lat, lon float64) refdata.GridLookupResult {
	res := refdata.GridLookupResult{
		Grid:        grid,
		Lat:         lat,
		Lon:         lon,
		CQZone:      4,
		ITUZone:     7,
		DXCC:        291,
		State:       "MN",
		County:      "Hennepin",
		CountryCode: "US",
		Source:      "demo",
	}
	if len(grid) >= 4 {
		switch grid[:4] {
		case "FN31":
			res.CQZone, res.ITUZone, res.DXCC, res.State, res.County, res.CountryCode = 5, 8, 291, "CT", "Hartford", "US"
		case "IO91":
			res.CQZone, res.ITUZone, res.DXCC, res.State, res.County, res.CountryCode = 14, 27, 223, "ENG", "", "GB"
		case "JO62":
			res.CQZone, res.ITUZone, res.DXCC, res.State, res.County, res.CountryCode = 14, 28, 230, "BE", "", "DE"
		case "PM95":
			res.CQZone, res.ITUZone, res.DXCC, res.State, res.County, res.CountryCode = 25, 45, 339, "13", "", "JP"
		}
	}
	return res
}
