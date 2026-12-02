package web

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/analysis"
	"github.com/user00265/signalbook/internal/authz"
	"github.com/user00265/signalbook/internal/formats"
	"github.com/user00265/signalbook/internal/qso"
	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
)

const maxSimpleFLEBytes = 16 << 20 // 16 MiB

type simpleFLEImportRequest struct {
	Text              string `json:"text"`
	StationLocationID string `json:"station_location_id"`
	DefaultDate       string `json:"default_date"`
}

func (s *server) resolveAnalysisScope(w http.ResponseWriter, r *http.Request) (string, []string, bool) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return "", nil, false
	}

	q := r.URL.Query()
	logbookID := strings.TrimSpace(q.Get("logbook_id"))
	rawScope := strings.TrimSpace(q.Get("personal_scope"))

	personalScope := false
	if rawScope != "" {
		b, err := strconv.ParseBool(rawScope)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid personal_scope value")
			return "", nil, false
		}
		personalScope = b
	} else if logbookID == "" {
		personalScope = true
	}

	logbookIDs, err := s.deps.Analysis.ResolveLogbookIDs(r.Context(), userID, logbookID, personalScope)
	if err != nil {
		if errors.Is(err, analysis.ErrForbidden) {
			writeError(w, http.StatusForbidden, "access denied")
			return "", nil, false
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to resolve analysis logbook scope", "user_id", userID, "logbook_id", logbookID, "personal_scope", personalScope, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to resolve logbook scope")
		return "", nil, false
	}

	return userID, logbookIDs, true
}

func parseOptionalTimeRange(w http.ResponseWriter, r *http.Request) (*time.Time, *time.Time, bool) {
	q := r.URL.Query()
	var startPtr, endPtr *time.Time

	if rawStart := strings.TrimSpace(q.Get("start")); rawStart != "" {
		t, err := parseQueryTimeUTC(rawStart)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid start time format")
			return nil, nil, false
		}
		startPtr = &t
	}
	if rawEnd := strings.TrimSpace(q.Get("end")); rawEnd != "" {
		t, err := parseQueryTimeUTC(rawEnd)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid end time format")
			return nil, nil, false
		}
		endPtr = &t
	}

	return startPtr, endPtr, true
}

func (s *server) handleMap(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil || s.deps.Analysis == nil {
		s.handleDemoMap(w, r)
		return
	}

	_, logbookIDs, ok := s.resolveAnalysisScope(w, r)
	if !ok {
		return
	}

	startPtr, endPtr, ok := parseOptionalTimeRange(w, r)
	if !ok {
		return
	}

	band := strings.TrimSpace(r.URL.Query().Get("band"))
	stationLocationID := strings.TrimSpace(r.URL.Query().Get("station_location_id"))
	resp, err := s.deps.Analysis.MapData(r.Context(), logbookIDs, stationLocationID, band, startPtr, endPtr)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to compute map data", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load map data")
		return
	}

	tileCfg := s.mapTileConfig(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"station":         resp.Station,
		"paths":           resp.Paths,
		"grids":           resp.Grids,
		"map_tile_url":    tileCfg.URL,
		"map_attribution": tileCfg.Attribution,
		"map_subdomains":  tileCfg.Subdomains,
		"tile_config":     tileCfg,
	})
}

func (s *server) handlePublicMap(w http.ResponseWriter, r *http.Request) {
	appCfg, err := s.settingsService().Load(r.Context())
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to load instance settings for public map", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load map settings")
		return
	}
	if !appCfg.EnablePublicMaps {
		writeError(w, http.StatusNotFound, "public maps are disabled on this instance")
		return
	}

	station := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("station")))
	if station == "" || len(station) > 32 {
		writeError(w, http.StatusBadRequest, "station callsign is required")
		return
	}

	startPtr, endPtr, ok := parseOptionalTimeRange(w, r)
	if !ok {
		return
	}
	band := strings.TrimSpace(r.URL.Query().Get("band"))

	if s.deps.DB == nil || s.deps.Analysis == nil {
		if station != "KF0ACN" {
			writeError(w, http.StatusNotFound, "public map not found for station")
			return
		}
		s.handleDemoMap(w, r)
		return
	}

	var logbookIDs []string
	if err := s.deps.DB.WithContext(r.Context()).
		Model(&model.Logbook{}).
		Where("oqrs_enabled = ? AND UPPER(callsign) = ?", true, station).
		Pluck("id", &logbookIDs).Error; err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to query public map logbooks", "station", station, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load public map")
		return
	}
	if len(logbookIDs) == 0 {
		writeError(w, http.StatusNotFound, "public map not found for station")
		return
	}

	resp, err := s.deps.Analysis.MapData(r.Context(), logbookIDs, "", band, startPtr, endPtr)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to compute public map data", "station", station, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load public map")
		return
	}

	tileCfg := s.mapTileConfig(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"station":         resp.Station,
		"paths":           resp.Paths,
		"grids":           resp.Grids,
		"map_tile_url":    tileCfg.URL,
		"map_attribution": tileCfg.Attribution,
		"map_subdomains":  tileCfg.Subdomains,
		"tile_config":     tileCfg,
	})
}

func (s *server) handleStats(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil || s.deps.Analysis == nil {
		s.handleDemoStats(w, r)
		return
	}

	_, logbookIDs, ok := s.resolveAnalysisScope(w, r)
	if !ok {
		return
	}

	startPtr, endPtr, ok := parseOptionalTimeRange(w, r)
	if !ok {
		return
	}

	q := r.URL.Query()
	band := strings.TrimSpace(q.Get("band"))
	mode := strings.TrimSpace(q.Get("mode"))
	resp, err := s.deps.Analysis.StatsData(r.Context(), logbookIDs, band, mode, startPtr, endPtr)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to compute statistics", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load statistics")
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *server) handleAwards(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil || s.deps.Analysis == nil {
		s.handleDemoAwards(w, r)
		return
	}

	_, logbookIDs, ok := s.resolveAnalysisScope(w, r)
	if !ok {
		return
	}

	program := strings.TrimSpace(r.URL.Query().Get("program"))
	resp, err := s.deps.Analysis.AwardsData(r.Context(), logbookIDs, program)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to compute award progress", "program", program, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load award progress")
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *server) handleSatellites(w http.ResponseWriter, r *http.Request) {
	if s.deps.DB == nil || s.deps.Analysis == nil {
		s.handleDemoSatellites(w, r)
		return
	}

	userID, logbookIDs, ok := s.resolveAnalysisScope(w, r)
	if !ok {
		return
	}

	var hamsatBearer string
	var acct model.ProviderAccount
	err := s.deps.DB.WithContext(r.Context()).
		Where("owner_type = ? AND owner_id = ? AND provider = ?", "user", userID, "hamsat").
		Order("updated_at DESC").
		First(&acct).Error
	if err == nil {
		hamsatBearer = strings.TrimSpace(acct.Secret)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		s.deps.Logger.WarnContext(r.Context(), "failed to load hamsat provider account", "user_id", userID, "error", err)
	}

	grid := strings.TrimSpace(r.URL.Query().Get("grid"))
	resp, err := s.deps.Analysis.SatellitesData(r.Context(), logbookIDs, grid, hamsatBearer, s.deps.RefData)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to compute satellite data", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load satellite data")
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (s *server) handleImportSimpleFLE(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxSimpleFLEBytes)
	var req simpleFLEImportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid SimpleFLE import payload")
		return
	}
	if strings.TrimSpace(req.Text) == "" {
		writeError(w, http.StatusBadRequest, "SimpleFLE text is required")
		return
	}

	if s.deps.DB == nil {
		records, err := formats.ParseSimpleFLE(strings.NewReader(req.Text), req.DefaultDate)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, qso.ImportReport{
			Added: len(records),
		})
		return
	}

	userID, _, ok := s.requireLogbookRole(w, r, logbookID, authz.ActionImportADIF)
	if !ok {
		return
	}
	if !s.requireQSOService(w) {
		return
	}

	locID := strings.TrimSpace(req.StationLocationID)
	if locID == "" {
		var err error
		locID, err = s.defaultLocationID(r.Context(), logbookID)
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to resolve default station location for SimpleFLE import", "logbook_id", logbookID, "error", err)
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
		s.deps.Logger.ErrorContext(r.Context(), "failed to verify station location for SimpleFLE import", "logbook_id", logbookID, "location_id", locID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to verify station location")
		return
	}
	if locCount == 0 {
		writeError(w, http.StatusBadRequest, "station location not found in this logbook")
		return
	}

	operatorCall, err := s.loadUserActiveCallsign(r.Context(), userID)
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to load operator callsign for SimpleFLE import", "user_id", userID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to resolve operator callsign")
		return
	}

	report, err := formats.ImportSimpleFLE(r.Context(), s.deps.QSOs, logbookID, locID, operatorCall, strings.NewReader(req.Text), req.DefaultDate)
	if err != nil {
		if errors.Is(err, formats.ErrInvalidSimpleFLE) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		s.deps.Logger.ErrorContext(r.Context(), "failed to import SimpleFLE log", "logbook_id", logbookID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to import SimpleFLE log")
		return
	}

	writeJSON(w, http.StatusOK, report)
}

func (s *server) handleExportCSV(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	variant := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("variant")))
	if variant == "" {
		variant = "standard"
	}
	if variant != "standard" && variant != "sota" {
		writeError(w, http.StatusBadRequest, "variant must be standard or sota")
		return
	}

	startPtr, endPtr, ok := parseOptionalTimeRange(w, r)
	if !ok {
		return
	}

	if s.deps.DB == nil {
		if isAllPersonalExportScope(r) {
			logbookID = ""
		}
		s.handleDemoExportCSV(w, r, logbookID, variant, startPtr, endPtr)
		return
	}

	logbookIDs, ok := s.resolveExportLogbookIDs(w, r, logbookID)
	if !ok {
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook.csv"`)
	w.WriteHeader(http.StatusOK)

	if _, err := formats.ExportCSV(r.Context(), s.deps.DB, logbookIDs, startPtr, endPtr, variant, w); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to stream CSV export", "logbook_id", logbookID, "variant", variant, "error", err)
	}
}

func (s *server) handleExportKML(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	startPtr, endPtr, ok := parseOptionalTimeRange(w, r)
	if !ok {
		return
	}

	if s.deps.DB == nil {
		if isAllPersonalExportScope(r) {
			logbookID = ""
		}
		s.handleDemoExportKML(w, r, logbookID, startPtr, endPtr)
		return
	}

	logbookIDs, ok := s.resolveExportLogbookIDs(w, r, logbookID)
	if !ok {
		return
	}

	w.Header().Set("Content-Type", "application/vnd.google-earth.kml+xml")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook.kml"`)
	w.WriteHeader(http.StatusOK)

	if _, err := formats.ExportKML(r.Context(), s.deps.DB, logbookIDs, startPtr, endPtr, w); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to stream KML export", "logbook_id", logbookID, "error", err)
	}
}

func (s *server) handleExportQSLLabels(w http.ResponseWriter, r *http.Request) {
	logbookID := strings.TrimSpace(chi.URLParam(r, "id"))
	if logbookID == "" {
		writeError(w, http.StatusBadRequest, "logbook ID is required")
		return
	}

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "pdf"
	}
	if format != "pdf" && format != "csv" {
		writeError(w, http.StatusBadRequest, "format must be pdf or csv")
		return
	}

	startPtr, endPtr, ok := parseOptionalTimeRange(w, r)
	if !ok {
		return
	}

	if s.deps.DB == nil {
		if isAllPersonalExportScope(r) {
			logbookID = ""
		}
		s.handleDemoExportQSLLabels(w, r, logbookID, format, startPtr, endPtr)
		return
	}

	logbookIDs, ok := s.resolveExportLogbookIDs(w, r, logbookID)
	if !ok {
		return
	}

	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="signalbook-qsl-labels.csv"`)
		w.WriteHeader(http.StatusOK)
		if _, err := formats.ExportQSLLabelsCSV(r.Context(), s.deps.DB, logbookIDs, startPtr, endPtr, w); err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to stream QSL labels CSV export", "logbook_id", logbookID, "error", err)
		}
		return
	}

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook-qsl-labels.pdf"`)
	w.WriteHeader(http.StatusOK)
	if _, err := formats.ExportQSLLabelsPDF(r.Context(), s.deps.DB, logbookIDs, startPtr, endPtr, w); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to stream QSL labels PDF export", "logbook_id", logbookID, "error", err)
	}
}

func filterDemoQSOsForExport(logbookID string, startPtr, endPtr *time.Time) []demoQSO {
	all := demoQSOFixtures()
	matched := make([]demoQSO, 0, len(all))
	for _, item := range all {
		if logbookID != "" && item.LogbookID != logbookID {
			continue
		}
		matched = append(matched, item)
	}
	if len(matched) == 0 {
		matched = all
	}

	out := make([]demoQSO, 0, len(matched))
	for _, item := range matched {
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
		out = append(out, item)
	}
	return out
}

func (s *server) handleDemoExportCSV(w http.ResponseWriter, r *http.Request, logbookID, variant string, startPtr, endPtr *time.Time) {
	records := filterDemoQSOsForExport(logbookID, startPtr, endPtr)

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook.csv"`)
	w.WriteHeader(http.StatusOK)

	cw := csv.NewWriter(w)
	if variant == "standard" {
		_ = cw.Write([]string{
			"date_utc", "time_utc", "call", "band", "freq_mhz", "mode", "submode",
			"rst_sent", "rst_rcvd", "grid", "dxcc", "country", "state",
			"pota_ref", "sota_ref", "iota", "qsl_sent", "qsl_rcvd",
			"lotw_qsl_sent", "lotw_qsl_rcvd", "eqsl_qsl_sent", "eqsl_qsl_rcvd",
			"station_callsign", "operator", "comment",
		})
	}

	for _, item := range records {
		t, err := time.Parse(time.RFC3339, item.QSOStart)
		if err != nil {
			t = time.Now().UTC()
		}
		t = t.UTC()

		freq := ""
		if item.FreqHz > 0 {
			freq = radio.FormatHzToMHz(item.FreqHz)
		}

		if variant == "sota" {
			sotaFreq := item.Band
			if freq != "" {
				sotaFreq = freq + "MHz"
			}
			_ = cw.Write([]string{
				"V2", item.StationCallsign, "", t.Format("02/01/06"), t.Format("1504"),
				sotaFreq, radio.MainMode(item.Mode, item.Submode), item.Call, item.SOTARef, item.Comment,
			})
			continue
		}

		dxcc := ""
		if item.DXCC > 0 {
			dxcc = strconv.Itoa(item.DXCC)
		}
		_ = cw.Write([]string{
			t.Format("2006-01-02"), t.Format("15:04:05"), item.Call, item.Band, freq,
			item.Mode, item.Submode, item.RSTSent, item.RSTRcvd, item.Grid, dxcc,
			item.Country, item.State, item.POTARef, item.SOTARef, item.IOTA,
			item.QSL.Paper.Sent, item.QSL.Paper.Rcvd,
			item.QSL.LoTW.Sent, item.QSL.LoTW.Rcvd,
			item.QSL.EQSL.Sent, item.QSL.EQSL.Rcvd,
			item.StationCallsign, item.Operator, item.Comment,
		})
	}

	cw.Flush()
	if err := cw.Error(); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to flush demo CSV export", "logbook_id", logbookID, "error", err)
	}
}

func (s *server) handleDemoExportKML(w http.ResponseWriter, r *http.Request, logbookID string, startPtr, endPtr *time.Time) {
	records := filterDemoQSOsForExport(logbookID, startPtr, endPtr)

	var buf bytes.Buffer
	buf.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<kml xmlns=\"http://www.opengis.net/kml/2.2\">\n<Document>\n  <name>Signal Book QSOs (Demo)</name>\n")
	for _, item := range records {
		lat, lon, ok := radio.GridToLatLon(item.Grid)
		if !ok {
			continue
		}
		buf.WriteString("  <Placemark>\n    <name>")
		_ = xml.EscapeText(&buf, []byte(item.Call))
		fmt.Fprintf(&buf, "</name>\n    <Point>\n      <coordinates>%.5f,%.5f,0</coordinates>\n    </Point>\n  </Placemark>\n", lon, lat)
	}
	buf.WriteString("</Document>\n</kml>\n")

	w.Header().Set("Content-Type", "application/vnd.google-earth.kml+xml")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook.kml"`)
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(buf.Bytes()); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to write demo KML export", "logbook_id", logbookID, "error", err)
	}
}

func (s *server) handleDemoExportQSLLabels(w http.ResponseWriter, r *http.Request, logbookID, format string, startPtr, endPtr *time.Time) {
	records := filterDemoQSOsForExport(logbookID, startPtr, endPtr)

	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="signalbook-qsl-labels.csv"`)
		w.WriteHeader(http.StatusOK)

		cw := csv.NewWriter(w)
		_ = cw.Write([]string{
			"call", "station_callsign", "date_utc", "time_utc", "band", "freq_mhz",
			"mode", "submode", "rst_sent", "rst_rcvd", "grid", "qsl_sent", "qsl_rcvd",
			"qsl_msg", "my_grid", "my_sota", "my_pota", "operator",
		})
		for _, item := range records {
			t, err := time.Parse(time.RFC3339, item.QSOStart)
			if err != nil {
				t = time.Now().UTC()
			}
			t = t.UTC()
			freq := ""
			if item.FreqHz > 0 {
				freq = radio.FormatHzToMHz(item.FreqHz)
			}
			_ = cw.Write([]string{
				item.Call, item.StationCallsign, t.Format("2006-01-02"), t.Format("15:04"),
				item.Band, freq, item.Mode, item.Submode, item.RSTSent, item.RSTRcvd,
				item.Grid, item.QSL.Paper.Sent, item.QSL.Paper.Rcvd, item.QSL.Paper.MsgSent,
				item.MyGridsquare, "", item.MyPOTARef, item.Operator,
			})
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to flush demo QSL labels CSV export", "logbook_id", logbookID, "error", err)
		}
		return
	}

	pdfBytes := buildDemoQSLLabelsPDF(records)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="signalbook-qsl-labels.pdf"`)
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(pdfBytes); err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to write demo QSL labels PDF export", "logbook_id", logbookID, "error", err)
	}
}

func buildDemoQSLLabelsPDF(records []demoQSO) []byte {
	var stream bytes.Buffer
	stream.WriteString("BT /F1 11 Tf 54 740 Td (Signal Book QSL Labels - Demo) Tj ET\n")
	y := 716.0
	for i, item := range records {
		if i >= 24 {
			break
		}
		line := fmt.Sprintf("%s  %s  %s %s  RST %s/%s", item.Call, item.QSOStart, item.Band, item.Mode, item.RSTSent, item.RSTRcvd)
		fmt.Fprintf(&stream, "BT /F2 9 Tf 54 %.1f Td (%s) Tj ET\n", y, escapeDemoPDF(line))
		y -= 24.0
	}

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, 7)
	writeObj := func(id int, body string) {
		offsets[id] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [ 5 0 R ] /Count 1 >>")
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>")
	writeObj(5, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents 6 0 R >>")
	offsets[6] = out.Len()
	fmt.Fprintf(&out, "6 0 obj\n<< /Length %d >>\nstream\n", stream.Len())
	out.Write(stream.Bytes())
	out.WriteString("endstream\nendobj\n")

	xrefOffset := out.Len()
	out.WriteString("xref\n0 7\n0000000000 65535 f \n")
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size 7 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xrefOffset)
	return out.Bytes()
}

func escapeDemoPDF(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c > 0x7e {
			b.WriteByte(' ')
			continue
		}
		if c == '(' || c == ')' || c == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}
