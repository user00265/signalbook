package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	demoUserID            = "01950000-0000-7000-8000-000000000001"
	demoHamQSLCredit      = "Data courtesy of HAMQSL.com"
	demoHamQSLCreditURL   = "https://www.hamqsl.com/solar.html"
	demoActiveLogbookID   = "lb-general-kf0acn"
	demoStationLocationID = "loc-home-en34"
)

type demoUser struct {
	ID             string   `json:"id"`
	Username       string   `json:"username"`
	DisplayName    string   `json:"display_name"`
	OperatorName   string   `json:"operator_name"`
	Nickname       string   `json:"nickname"`
	Callsign       string   `json:"callsign"`
	ActiveCallsign string   `json:"active_callsign"`
	PriorCallsigns []string `json:"prior_callsigns"`
	Email          string   `json:"email"`
	Timezone       string   `json:"timezone"`
	Role           string   `json:"role"`
	IsAdmin        bool     `json:"is_admin"`
	Grid           string   `json:"grid"`
}

type demoLogbook struct {
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	StationCallsign string                `json:"station_callsign"`
	Kind            string                `json:"kind"`
	Role            string                `json:"role"`
	MemberCount     int                   `json:"member_count"`
	Roles           []string              `json:"roles,omitempty"`
	QSOCount        int                   `json:"qso_count"`
	DefaultLocation string                `json:"default_location_id"`
	Locations       []demoStationLocation `json:"locations,omitempty"`
}

type demoStationLocation struct {
	ID              string  `json:"id"`
	LogbookID       string  `json:"logbook_id"`
	Name            string  `json:"name"`
	StationCallsign string  `json:"station_callsign"`
	Grid            string  `json:"my_gridsquare"`
	DXCC            int     `json:"my_dxcc"`
	Country         string  `json:"country"`
	State           string  `json:"my_state"`
	County          string  `json:"my_county"`
	CQZone          int     `json:"my_cq_zone"`
	ITUZone         int     `json:"my_itu_zone"`
	IOTA            string  `json:"my_iota"`
	SOTARef         string  `json:"my_sota_ref"`
	POTARef         string  `json:"my_pota_ref"`
	WWFFRef         string  `json:"my_wwff_ref"`
	IsDefault       bool    `json:"is_default"`
	Lat             float64 `json:"lat"`
	Lon             float64 `json:"lon"`
}

type demoQSLStatus struct {
	Sent     string `json:"sent"`
	Rcvd     string `json:"rcvd"`
	SentDate string `json:"sent_date"`
	RcvdDate string `json:"rcvd_date"`
	MsgSent  string `json:"msg_sent"`
	MsgRcvd  string `json:"msg_rcvd"`
}

type demoQSLSet struct {
	Paper   demoQSLStatus `json:"paper"`
	LoTW    demoQSLStatus `json:"lotw"`
	EQSL    demoQSLStatus `json:"eqsl"`
	QRZ     demoQSLStatus `json:"qrz"`
	ClubLog demoQSLStatus `json:"clublog"`
	HRDlog  demoQSLStatus `json:"hrdlog"`
	DCL     demoQSLStatus `json:"dcl"`
}

type demoActivity struct {
	LoTWLastUpload string `json:"lotw_last_upload"`
	EQSLLastUpload string `json:"eqsl_last_upload"`
	EQSLAG         bool   `json:"eqsl_ag"`
}

type demoQSO struct {
	ID              string       `json:"id"`
	LogbookID       string       `json:"logbook_id"`
	Call            string       `json:"call"`
	QSOStart        string       `json:"qso_start"`
	Band            string       `json:"band"`
	FreqHz          int64        `json:"freq_hz"`
	Mode            string       `json:"mode"`
	Submode         string       `json:"submode"`
	RSTSent         string       `json:"rst_sent"`
	RSTRcvd         string       `json:"rst_rcvd"`
	Grid            string       `json:"grid"`
	Country         string       `json:"country"`
	CountryCode     string       `json:"country_code"`
	DXCC            int          `json:"dxcc"`
	CQZone          int          `json:"cq_zone"`
	ITUZone         int          `json:"itu_zone"`
	State           string       `json:"state"`
	IOTA            string       `json:"iota"`
	SOTARef         string       `json:"sota_ref"`
	POTARef         string       `json:"pota_ref"`
	PropMode        string       `json:"prop_mode"`
	SatName         string       `json:"sat_name"`
	StationCallsign string       `json:"station_callsign"`
	Operator        string       `json:"operator"`
	MyGridsquare    string       `json:"my_gridsquare"`
	MyPOTARef       string       `json:"my_pota_ref"`
	DistanceKm      int          `json:"distance_km"`
	Comment         string       `json:"comment,omitempty"`
	QSL             demoQSLSet   `json:"qsl"`
	Activity        demoActivity `json:"activity"`
}

func (s *server) mountDemoRoutes(r chi.Router) {
	r.Get("/bootstrap", s.handleDemoBootstrap)
	r.Get("/dashboard", s.handleDemoDashboard)
	r.Get("/qsos", s.handleDemoListQSOs)
	r.Post("/qsos", s.handleDemoCreateQSO)
	r.Put("/qsos/{id}", s.handleDemoUpdateQSO)
	r.Delete("/qsos/{id}", s.handleDemoDeleteQSO)
	r.Get("/awards", s.handleDemoAwards)
	r.Get("/stats", s.handleDemoStats)
	r.Get("/map", s.handleDemoMap)
	r.Get("/satellites", s.handleDemoSatellites)
	r.Get("/system", s.handleDemoSystem)
	r.Post("/import", s.handleDemoImport)
	r.Post("/export", s.handleDemoExport)
	r.Post("/settings/{section}", s.handleDemoSettings)
	r.Post("/tasks/{name}/run", s.handleDemoTaskRun)
}

func (s *server) handleDemoBootstrap(w http.ResponseWriter, r *http.Request) {
	warning := s.proxyGuard.UntrustedProxySeen() || UntrustedProxyWarning(r.Context())
	tileCfg := s.mapTileConfig(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"demo_mode":               true,
		"version":                 s.deps.Version,
		"operator":                demoOperatorProfile("demo", "KF0ACN", "kf0acn@example.org", "UTC"),
		"active_logbook_id":       demoActiveLogbookID,
		"active_location_id":      demoStationLocationID,
		"logbooks":                demoLogbooks(),
		"station_locations":       demoStationLocations(),
		"untrusted_proxy_warning": warning,
		"docs_url":                reverseProxyDocsPath,
		"map_tile_url":            tileCfg.URL,
		"map_attribution":         tileCfg.Attribution,
		"map_subdomains":          tileCfg.Subdomains,
		"tile_config":             tileCfg,
	})
}

func (s *server) handleDemoDashboard(w http.ResponseWriter, _ *http.Request) {
	qsos := demoQSOFixtures()
	recent := qsos
	if len(recent) > 6 {
		recent = recent[:6]
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]any{
			"qsos_today":      4,
			"qsos_month":      186,
			"qsos_year":       1428,
			"qsos_total":      6842,
			"dxcc_worked":     147,
			"dxcc_confirmed":  121,
			"grids_worked":    612,
			"grids_confirmed": 489,
		},
		"by_band": []map[string]any{
			{"band": "80m", "qsos": 412, "confirmed": 318},
			{"band": "40m", "qsos": 1490, "confirmed": 1204},
			{"band": "20m", "qsos": 2580, "confirmed": 2195},
			{"band": "15m", "qsos": 1120, "confirmed": 934},
			{"band": "10m", "qsos": 784, "confirmed": 640},
			{"band": "6m", "qsos": 168, "confirmed": 112},
			{"band": "2m", "qsos": 196, "confirmed": 134},
			{"band": "70cm", "qsos": 92, "confirmed": 78},
		},
		"by_mode": []map[string]any{
			{"mode": "FT8", "qsos": 3120},
			{"mode": "CW", "qsos": 1645},
			{"mode": "SSB", "qsos": 1310},
			{"mode": "FT4", "qsos": 418},
			{"mode": "FM", "qsos": 236},
			{"mode": "MSK144", "qsos": 113},
		},
		"solar": map[string]any{
			"sfi":        162,
			"sn":         138,
			"a_index":    9,
			"k_index":    2,
			"xray":       "C1.4",
			"solar_wind": "412 km/s",
			"geomag":     "Quiet",
			"signal_noise": "S1-S2",
			"updated":    "2026-11-28T14:00:00Z",
			"stale":      false,
			"credit":     demoHamQSLCredit,
			"credit_url": demoHamQSLCreditURL,
			"band_conditions": []map[string]any{
				{"bands": "80m-40m", "day": "Fair", "night": "Good"},
				{"bands": "30m-20m", "day": "Good", "night": "Good"},
				{"bands": "17m-15m", "day": "Good", "night": "Fair"},
				{"bands": "12m-10m", "day": "Good", "night": "Poor"},
			},
		},
		"dxpeditions": []map[string]any{
			{
				"call":         "3Y0K",
				"entity":       "Bouvet Island",
				"country_code": "bv",
				"dxcc":         24,
				"start_date":   "2026-11-22",
				"end_date":     "2026-12-06",
				"modes":        "CW, SSB, FT8",
				"worked":       true,
				"confirmed":    false,
				"qsl_via":      "M0OXO",
			},
			{
				"call":         "VP6A",
				"entity":       "Ducie Island",
				"country_code": "pn",
				"dxcc":         513,
				"start_date":   "2026-11-26",
				"end_date":     "2026-12-09",
				"modes":        "CW, FT8",
				"worked":       true,
				"confirmed":    true,
				"qsl_via":      "HA7RY",
			},
			{
				"call":         "FT4GL",
				"entity":       "Glorioso Islands",
				"country_code": "tf",
				"dxcc":         99,
				"start_date":   "2026-11-28",
				"end_date":     "2026-12-14",
				"modes":        "CW, SSB, FT8, FT4",
				"worked":       false,
				"confirmed":    false,
				"qsl_via":      "F4FTV",
			},
		},
		"contests": []map[string]any{
			{
				"name":       "CQ World Wide DX Contest, CW",
				"start_utc":  "2026-11-28T00:00:00Z",
				"end_utc":    "2026-11-29T23:59:00Z",
				"mode":       "CW",
				"url":        "https://cqww.com/",
				"in_progress": true,
			},
			{
				"name":       "ARRL 160-Meter Contest",
				"start_utc":  "2026-12-04T22:00:00Z",
				"end_utc":    "2026-12-06T16:00:00Z",
				"mode":       "CW",
				"url":        "https://www.arrl.org/160-meter",
				"in_progress": false,
			},
			{
				"name":       "ARRL 10-Meter Contest",
				"start_utc":  "2026-12-12T00:00:00Z",
				"end_utc":    "2026-12-13T23:59:00Z",
				"mode":       "CW/SSB",
				"url":        "https://www.arrl.org/10-meter",
				"in_progress": false,
			},
		},
		"recent_qsos": recent,
	})
}

func (s *server) handleDemoListQSOs(w http.ResponseWriter, r *http.Request) {
	qsos := demoQSOFixtures()
	q := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("q")))
	band := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("band")))
	mode := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("mode")))
	logbookID := strings.TrimSpace(r.URL.Query().Get("logbook_id"))

	filtered := make([]demoQSO, 0, len(qsos))
	for _, item := range qsos {
		if q != "" && !strings.Contains(strings.ToUpper(item.Call), q) &&
			!strings.Contains(strings.ToUpper(item.Country), q) &&
			!strings.Contains(strings.ToUpper(item.Grid), q) {
			continue
		}
		if band != "" && strings.ToLower(item.Band) != band {
			continue
		}
		if mode != "" && strings.ToUpper(item.Mode) != mode && strings.ToUpper(item.Submode) != mode {
			continue
		}
		if logbookID != "" && item.LogbookID != logbookID {
			continue
		}
		filtered = append(filtered, item)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"qsos":  filtered,
		"total": len(filtered),
	})
}

func (s *server) handleDemoCreateQSO(w http.ResponseWriter, r *http.Request) {
	var qso demoQSO
	if err := json.NewDecoder(r.Body).Decode(&qso); err != nil {
		writeError(w, http.StatusBadRequest, "invalid QSO payload")
		return
	}

	if msg := validateDemoQSO(&qso); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	if strings.TrimSpace(qso.ID) == "" {
		newID, err := id.New()
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to generate demo QSO ID", "error", err)
			writeError(w, http.StatusInternalServerError, "failed to allocate QSO ID")
			return
		}
		qso.ID = newID
	}
	if strings.TrimSpace(qso.QSOStart) == "" {
		qso.QSOStart = time.Now().UTC().Format(time.RFC3339)
	}
	if strings.TrimSpace(qso.StationCallsign) == "" {
		qso.StationCallsign = "KF0ACN"
	}
	if strings.TrimSpace(qso.Operator) == "" {
		qso.Operator = "KF0ACN"
	}
	if strings.TrimSpace(qso.LogbookID) == "" {
		qso.LogbookID = demoActiveLogbookID
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"qso":     qso,
		"created": true,
	})
}

func (s *server) handleDemoUpdateQSO(w http.ResponseWriter, r *http.Request) {
	qsoID := strings.TrimSpace(chi.URLParam(r, "id"))
	if qsoID == "" {
		writeError(w, http.StatusBadRequest, "QSO ID is required")
		return
	}

	var qso demoQSO
	if err := json.NewDecoder(r.Body).Decode(&qso); err != nil {
		writeError(w, http.StatusBadRequest, "invalid QSO payload")
		return
	}

	if msg := validateDemoQSO(&qso); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	qso.ID = qsoID

	writeJSON(w, http.StatusOK, map[string]any{
		"qso":     qso,
		"updated": true,
	})
}

func (s *server) handleDemoDeleteQSO(w http.ResponseWriter, r *http.Request) {
	qsoID := strings.TrimSpace(chi.URLParam(r, "id"))
	if qsoID == "" {
		writeError(w, http.StatusBadRequest, "QSO ID is required")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":      qsoID,
		"deleted": true,
	})
}

func (s *server) handleDemoAwards(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"cards": []map[string]any{
			{"code": "DXCC", "name": "DXCC", "worked": 147, "confirmed": 121, "target": 100, "unit": "entities"},
			{"code": "WAS", "name": "Worked All States", "worked": 50, "confirmed": 48, "target": 50, "unit": "states"},
			{"code": "VUCC", "name": "VUCC 6m", "worked": 114, "confirmed": 89, "target": 100, "unit": "grids"},
			{"code": "IOTA", "name": "Islands on the Air", "worked": 64, "confirmed": 42, "target": 100, "unit": "islands"},
			{"code": "SOTA", "name": "Summits on the Air", "worked": 88, "confirmed": 88, "target": 100, "unit": "summits"},
			{"code": "POTA", "name": "Parks on the Air", "worked": 312, "confirmed": 312, "target": 250, "unit": "parks"},
			{"code": "WAZ", "name": "Worked All Zones", "worked": 38, "confirmed": 34, "target": 40, "unit": "zones"},
			{"code": "WPX", "name": "CQ WPX", "worked": 642, "confirmed": 518, "target": 400, "unit": "prefixes"},
			{"code": "DOK", "name": "DARC DOK", "worked": 91, "confirmed": 63, "target": 100, "unit": "DOKs"},
			{"code": "WWFF", "name": "World Wide Flora & Fauna", "worked": 47, "confirmed": 39, "target": 44, "unit": "references"},
			{"code": "CQ", "name": "CQ DX Marathon", "worked": 134, "confirmed": 112, "target": 100, "unit": "points"},
			{"code": "RDA", "name": "Russian Districts Award", "worked": 58, "confirmed": 41, "target": 100, "unit": "districts"},
		},
		"bands": []string{"80m", "40m", "20m", "15m", "10m", "6m"},
		"matrix": []map[string]any{
			{
				"entity":       "United States",
				"dxcc":         291,
				"country_code": "us",
				"bands": map[string]string{
					"80m": "confirmed", "40m": "confirmed", "20m": "confirmed",
					"15m": "confirmed", "10m": "confirmed", "6m": "confirmed",
				},
			},
			{
				"entity":       "Fed. Rep. of Germany",
				"dxcc":         230,
				"country_code": "de",
				"bands": map[string]string{
					"80m": "worked", "40m": "confirmed", "20m": "confirmed",
					"15m": "confirmed", "10m": "confirmed", "6m": "none",
				},
			},
			{
				"entity":       "Japan",
				"dxcc":         339,
				"country_code": "jp",
				"bands": map[string]string{
					"80m": "none", "40m": "worked", "20m": "confirmed",
					"15m": "confirmed", "10m": "worked", "6m": "none",
				},
			},
			{
				"entity":       "Puerto Rico",
				"dxcc":         202,
				"country_code": "pr",
				"bands": map[string]string{
					"80m": "worked", "40m": "confirmed", "20m": "confirmed",
					"15m": "confirmed", "10m": "confirmed", "6m": "worked",
				},
			},
			{
				"entity":       "England",
				"dxcc":         223,
				"country_code": "gb",
				"bands": map[string]string{
					"80m": "confirmed", "40m": "confirmed", "20m": "confirmed",
					"15m": "confirmed", "10m": "worked", "6m": "none",
				},
			},
			{
				"entity":       "Brazil",
				"dxcc":         108,
				"country_code": "br",
				"bands": map[string]string{
					"80m": "none", "40m": "worked", "20m": "confirmed",
					"15m": "confirmed", "10m": "confirmed", "6m": "none",
				},
			},
			{
				"entity":       "Australia",
				"dxcc":         150,
				"country_code": "au",
				"bands": map[string]string{
					"80m": "none", "40m": "worked", "20m": "confirmed",
					"15m": "worked", "10m": "worked", "6m": "none",
				},
			},
			{
				"entity":       "Canada",
				"dxcc":         1,
				"country_code": "ca",
				"bands": map[string]string{
					"80m": "confirmed", "40m": "confirmed", "20m": "confirmed",
					"15m": "confirmed", "10m": "confirmed", "6m": "confirmed",
				},
			},
		},
	})
}

func (s *server) handleDemoStats(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"band_mode": []map[string]any{
			{"band": "80m", "ft8": 192, "cw": 140, "ssb": 80, "ft4": 0, "fm": 0, "msk144": 0, "total": 412},
			{"band": "40m", "ft8": 618, "cw": 482, "ssb": 310, "ft4": 80, "fm": 0, "msk144": 0, "total": 1490},
			{"band": "20m", "ft8": 1240, "cw": 612, "ssb": 548, "ft4": 180, "fm": 0, "msk144": 0, "total": 2580},
			{"band": "15m", "ft8": 584, "cw": 248, "ssb": 196, "ft4": 92, "fm": 0, "msk144": 0, "total": 1120},
			{"band": "10m", "ft8": 430, "cw": 142, "ssb": 146, "ft4": 66, "fm": 0, "msk144": 0, "total": 784},
			{"band": "6m", "ft8": 42, "cw": 12, "ssb": 14, "ft4": 0, "fm": 18, "msk144": 82, "total": 168},
			{"band": "2m", "ft8": 14, "cw": 9, "ssb": 16, "ft4": 0, "fm": 126, "msk144": 31, "total": 196},
			{"band": "70cm", "ft8": 0, "cw": 0, "ssb": 0, "ft4": 0, "fm": 92, "msk144": 0, "total": 92},
		},
		"yearly": []map[string]any{
			{"year": 2022, "qsos": 914},
			{"year": 2023, "qsos": 1482},
			{"year": 2024, "qsos": 1590},
			{"year": 2025, "qsos": 1428},
			{"year": 2026, "qsos": 1428},
		},
		"continents": []map[string]any{
			{"continent": "NA", "name": "North America", "qsos": 4218},
			{"continent": "EU", "name": "Europe", "qsos": 1492},
			{"continent": "SA", "name": "South America", "qsos": 412},
			{"continent": "AS", "name": "Asia", "qsos": 384},
			{"continent": "OC", "name": "Oceania", "qsos": 218},
			{"continent": "AF", "name": "Africa", "qsos": 118},
		},
		"top_dxcc": []map[string]any{
			{"dxcc": 291, "entity": "United States", "country_code": "us", "qsos": 3482},
			{"dxcc": 1, "entity": "Canada", "country_code": "ca", "qsos": 512},
			{"dxcc": 230, "entity": "Fed. Rep. of Germany", "country_code": "de", "qsos": 318},
			{"dxcc": 223, "entity": "England", "country_code": "gb", "qsos": 244},
			{"dxcc": 339, "entity": "Japan", "country_code": "jp", "qsos": 229},
			{"dxcc": 108, "entity": "Brazil", "country_code": "br", "qsos": 164},
		},
		"distance_records": []map[string]any{
			{"band": "20m", "call": "VK2BKM", "country": "Australia", "country_code": "au", "mode": "FT8", "distance_km": 15240, "qso_start": "2026-11-27T11:42:00Z"},
			{"band": "15m", "call": "JA1YVT", "country": "Japan", "country_code": "jp", "mode": "FT4", "distance_km": 9580, "qso_start": "2026-11-27T22:18:00Z"},
			{"band": "20m", "call": "PY2EX", "country": "Brazil", "country_code": "br", "mode": "SSB", "distance_km": 8410, "qso_start": "2026-11-26T20:15:00Z"},
			{"band": "40m", "call": "DL1ABC", "country": "Fed. Rep. of Germany", "country_code": "de", "mode": "CW", "distance_km": 7120, "qso_start": "2026-11-28T03:12:00Z"},
			{"band": "6m", "call": "K1JT", "country": "United States", "country_code": "us", "mode": "MSK144", "distance_km": 1625, "qso_start": "2026-11-25T13:05:00Z"},
		},
		"qsl_by_band": []map[string]any{
			{"band": "80m", "total": 412, "lotw": 284, "qrz": 198, "eqsl": 141, "paper": 44, "clublog": 112, "confirmed": 310},
			{"band": "40m", "total": 1490, "lotw": 1032, "qrz": 745, "eqsl": 512, "paper": 152, "clublog": 420, "confirmed": 1118},
			{"band": "20m", "total": 2580, "lotw": 1844, "qrz": 1318, "eqsl": 904, "paper": 248, "clublog": 790, "confirmed": 1982},
			{"band": "15m", "total": 1120, "lotw": 818, "qrz": 564, "eqsl": 402, "paper": 98, "clublog": 356, "confirmed": 868},
			{"band": "10m", "total": 784, "lotw": 572, "qrz": 408, "eqsl": 286, "paper": 62, "clublog": 244, "confirmed": 604},
			{"band": "6m", "total": 168, "lotw": 128, "qrz": 88, "eqsl": 61, "paper": 14, "clublog": 42, "confirmed": 136},
			{"band": "2m", "total": 196, "lotw": 96, "qrz": 72, "eqsl": 48, "paper": 18, "clublog": 24, "confirmed": 112},
			{"band": "70cm", "total": 92, "lotw": 41, "qrz": 33, "eqsl": 19, "paper": 8, "clublog": 9, "confirmed": 48},
		},
		"qsl_by_mode": []map[string]any{
			{"mode": "FT8", "total": 3120, "lotw": 2527, "qrz": 1810, "eqsl": 1373, "paper": 156, "clublog": 1092, "confirmed": 2610},
			{"mode": "CW", "total": 1645, "lotw": 1168, "qrz": 757, "eqsl": 395, "paper": 296, "clublog": 540, "confirmed": 1286},
			{"mode": "SSB", "total": 1310, "lotw": 734, "qrz": 642, "eqsl": 406, "paper": 210, "clublog": 298, "confirmed": 842},
			{"mode": "FT4", "total": 418, "lotw": 330, "qrz": 226, "eqsl": 171, "paper": 17, "clublog": 138, "confirmed": 344},
			{"mode": "FM", "total": 236, "lotw": 99, "qrz": 83, "eqsl": 42, "paper": 21, "clublog": 22, "confirmed": 114},
			{"mode": "MSK144", "total": 113, "lotw": 86, "qrz": 54, "eqsl": 33, "paper": 9, "clublog": 28, "confirmed": 91},
		},
		"timeline": []map[string]any{
			{"year": 2022, "qsos": 914, "confirmed": 668},
			{"year": 2023, "qsos": 1482, "confirmed": 1094},
			{"year": 2024, "qsos": 1590, "confirmed": 1192},
			{"year": 2025, "qsos": 1428, "confirmed": 1076},
			{"year": 2026, "qsos": 1428, "confirmed": 1054},
		},
	})
}

func (s *server) handleDemoMap(w http.ResponseWriter, r *http.Request) {
	tileCfg := s.mapTileConfig(r.Context())
	stationCall := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("station_callsign")))
	allPaths := []map[string]any{
		{"call": "DL1ABC", "band": "40m", "mode": "CW", "grid": "JO62", "lat": 52.52, "lon": 13.405, "station_callsign": "KF0ACN", "my_gridsquare": "EN34", "confirmed": true, "confirmed_paper": true, "confirmed_lotw": true, "confirmed_eqsl": false, "confirmed_qrz": true, "confirmed_clublog": true, "qso_start": "2026-11-28T03:12:00Z"},
		{"call": "JA1YVT", "band": "15m", "mode": "FT4", "grid": "PM95", "lat": 35.6762, "lon": 139.6503, "station_callsign": "KF0ACN", "my_gridsquare": "EN34", "confirmed": true, "confirmed_paper": false, "confirmed_lotw": true, "confirmed_eqsl": true, "confirmed_qrz": true, "confirmed_clublog": false, "qso_start": "2026-11-27T22:18:00Z"},
		{"call": "G3PQA", "band": "20m", "mode": "SSB", "grid": "IO91", "lat": 51.5072, "lon": -0.1276, "station_callsign": "KF0ACN", "my_gridsquare": "EN34", "confirmed": true, "confirmed_paper": true, "confirmed_lotw": false, "confirmed_eqsl": true, "confirmed_qrz": true, "confirmed_clublog": false, "qso_start": "2026-11-27T18:45:00Z"},
		{"call": "PY2EX", "band": "20m", "mode": "SSB", "grid": "GG66", "lat": -23.5505, "lon": -46.6333, "station_callsign": "KF0ACN", "my_gridsquare": "EN34", "confirmed": false, "confirmed_paper": false, "confirmed_lotw": false, "confirmed_eqsl": false, "confirmed_qrz": false, "confirmed_clublog": false, "qso_start": "2026-11-26T20:15:00Z"},
		{"call": "VK2BKM", "band": "20m", "mode": "FT8", "grid": "QF56", "lat": -33.8688, "lon": 151.2093, "station_callsign": "KF0ACN", "my_gridsquare": "EN34", "confirmed": true, "confirmed_paper": false, "confirmed_lotw": true, "confirmed_eqsl": true, "confirmed_qrz": false, "confirmed_clublog": true, "qso_start": "2026-11-27T11:42:00Z"},
		{"call": "KP4JRS", "band": "15m", "mode": "FT8", "grid": "FK68", "lat": 18.4655, "lon": -66.1057, "station_callsign": "KF0ACN", "my_gridsquare": "EN34", "confirmed": true, "confirmed_paper": false, "confirmed_lotw": true, "confirmed_eqsl": false, "confirmed_qrz": true, "confirmed_clublog": false, "qso_start": "2026-11-26T15:20:00Z"},
		{"call": "VE3VIG", "band": "40m", "mode": "CW", "grid": "FN03", "lat": 43.6532, "lon": -79.3832, "station_callsign": "W0NE", "my_gridsquare": "EN34", "confirmed": true, "confirmed_paper": true, "confirmed_lotw": true, "confirmed_eqsl": false, "confirmed_qrz": false, "confirmed_clublog": false, "qso_start": "2026-11-25T23:40:00Z"},
		{"call": "K1JT", "band": "6m", "mode": "MSK144", "grid": "FN20", "lat": 40.3573, "lon": -74.6672, "station_callsign": "W0NE", "my_gridsquare": "EN34", "confirmed": true, "confirmed_paper": false, "confirmed_lotw": true, "confirmed_eqsl": false, "confirmed_qrz": false, "confirmed_clublog": false, "qso_start": "2026-11-25T13:05:00Z"},
	}
	paths := allPaths
	if stationCall != "" {
		paths = make([]map[string]any, 0, len(allPaths))
		for _, p := range allPaths {
			if sc, _ := p["station_callsign"].(string); strings.EqualFold(sc, stationCall) {
				paths = append(paths, p)
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"station": map[string]any{
			"call": "KF0ACN",
			"grid": "EN34",
			"lat":  44.9778,
			"lon":  -93.2650,
		},
		"map_tile_url":    tileCfg.URL,
		"map_attribution": tileCfg.Attribution,
		"map_subdomains":  tileCfg.Subdomains,
		"tile_config":     tileCfg,
		"paths":           paths,
		"grids": []map[string]any{
			{"grid": "EN34", "status": "confirmed", "qsos": 148, "confirmed_paper": true, "confirmed_lotw": true, "confirmed_eqsl": true, "confirmed_qrz": true, "confirmed_clublog": true, "last_qso": "2026-11-28T12:00:00Z"},
			{"grid": "FN31", "status": "confirmed", "qsos": 96, "confirmed_paper": false, "confirmed_lotw": true, "confirmed_eqsl": true, "confirmed_qrz": true, "confirmed_clublog": false, "last_qso": "2026-11-27T14:20:00Z"},
			{"grid": "FN20", "status": "confirmed", "qsos": 74, "confirmed_paper": false, "confirmed_lotw": true, "confirmed_eqsl": false, "confirmed_qrz": false, "confirmed_clublog": false, "last_qso": "2026-11-25T13:05:00Z"},
			{"grid": "FN03", "status": "confirmed", "qsos": 61, "confirmed_paper": true, "confirmed_lotw": true, "confirmed_eqsl": false, "confirmed_qrz": false, "confirmed_clublog": false, "last_qso": "2026-11-25T23:40:00Z"},
			{"grid": "FK68", "status": "confirmed", "qsos": 44, "confirmed_paper": false, "confirmed_lotw": true, "confirmed_eqsl": false, "confirmed_qrz": true, "confirmed_clublog": false, "last_qso": "2026-11-26T15:20:00Z"},
			{"grid": "JO62", "status": "confirmed", "qsos": 38, "confirmed_paper": true, "confirmed_lotw": true, "confirmed_eqsl": false, "confirmed_qrz": true, "confirmed_clublog": true, "last_qso": "2026-11-28T03:12:00Z"},
			{"grid": "IO91", "status": "confirmed", "qsos": 32, "confirmed_paper": true, "confirmed_lotw": false, "confirmed_eqsl": true, "confirmed_qrz": true, "confirmed_clublog": false, "last_qso": "2026-11-27T18:45:00Z"},
			{"grid": "PM95", "status": "confirmed", "qsos": 29, "confirmed_paper": false, "confirmed_lotw": true, "confirmed_eqsl": true, "confirmed_qrz": true, "confirmed_clublog": false, "last_qso": "2026-11-27T22:18:00Z"},
			{"grid": "QF56", "status": "confirmed", "qsos": 12, "confirmed_paper": false, "confirmed_lotw": true, "confirmed_eqsl": true, "confirmed_qrz": false, "confirmed_clublog": true, "last_qso": "2026-11-27T11:42:00Z"},
			{"grid": "GG66", "status": "worked", "qsos": 9, "confirmed_paper": false, "confirmed_lotw": false, "confirmed_eqsl": false, "confirmed_qrz": false, "confirmed_clublog": false, "last_qso": "2026-11-26T20:15:00Z"},
			{"grid": "DM79", "status": "worked", "qsos": 18, "confirmed_paper": false, "confirmed_lotw": false, "confirmed_eqsl": false, "confirmed_qrz": false, "confirmed_clublog": false, "last_qso": "2026-11-20T09:15:00Z"},
			{"grid": "CN87", "status": "confirmed", "qsos": 27, "confirmed_paper": true, "confirmed_lotw": true, "confirmed_eqsl": false, "confirmed_qrz": true, "confirmed_clublog": false, "last_qso": "2026-11-24T17:30:00Z"},
		},
	})
}

func (s *server) handleDemoSatellites(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"passes": []map[string]any{
			{
				"sat_name":        "AO-91",
				"norad_id":        43017,
				"mode":            "FM",
				"aos_utc":         "2026-11-28T16:14:00Z",
				"tca_utc":         "2026-11-28T16:20:00Z",
				"los_utc":         "2026-11-28T16:26:00Z",
				"max_elevation":   62,
				"aos_azimuth":     194,
				"los_azimuth":     12,
				"uplink_hz":       435250000,
				"downlink_hz":     145960000,
			},
			{
				"sat_name":        "SO-50",
				"norad_id":        27607,
				"mode":            "FM",
				"aos_utc":         "2026-11-28T17:42:00Z",
				"tca_utc":         "2026-11-28T17:48:00Z",
				"los_utc":         "2026-11-28T17:54:00Z",
				"max_elevation":   38,
				"aos_azimuth":     318,
				"los_azimuth":     152,
				"uplink_hz":       145850000,
				"downlink_hz":     436795000,
			},
			{
				"sat_name":        "RS-44",
				"norad_id":        44909,
				"mode":            "Linear",
				"aos_utc":         "2026-11-28T19:05:00Z",
				"tca_utc":         "2026-11-28T19:14:00Z",
				"los_utc":         "2026-11-28T19:23:00Z",
				"max_elevation":   74,
				"aos_azimuth":     215,
				"los_azimuth":     28,
				"uplink_hz":       145965000,
				"downlink_hz":     435640000,
			},
			{
				"sat_name":        "ISS",
				"norad_id":        25544,
				"mode":            "FM Cross-band",
				"aos_utc":         "2026-11-28T20:31:00Z",
				"tca_utc":         "2026-11-28T20:36:00Z",
				"los_utc":         "2026-11-28T20:41:00Z",
				"max_elevation":   49,
				"aos_azimuth":     244,
				"los_azimuth":     61,
				"uplink_hz":       145990000,
				"downlink_hz":     437800000,
			},
		},
		"amsat_status": []map[string]any{
			{"sat_name": "AO-91", "mode": "FM", "slots": []string{"heard", "heard", "heard", "heard", "heard", "heard"}},
			{"sat_name": "SO-50", "mode": "FM", "slots": []string{"heard", "heard", "telemetry", "heard", "heard", "heard"}},
			{"sat_name": "RS-44", "mode": "Linear", "slots": []string{"heard", "heard", "heard", "heard", "heard", "heard"}},
			{"sat_name": "ISS", "mode": "FM", "slots": []string{"heard", "heard", "heard", "not_heard", "heard", "heard"}},
			{"sat_name": "QO-100", "mode": "NB/WB", "slots": []string{"heard", "heard", "heard", "heard", "heard", "heard"}},
		},
		"hamsat_alerts": []map[string]any{
			{
				"call":       "K0JM/R",
				"sat_name":   "RS-44",
				"grids":      []string{"EN25", "EN26"},
				"aos_utc":    "2026-11-28T19:05:00Z",
				"los_utc":    "2026-11-28T19:23:00Z",
				"mode":       "SSB/CW",
				"comment":    "Grid line activation near Bemidji",
			},
			{
				"call":       "N7BHC",
				"sat_name":   "AO-91",
				"grids":      []string{"DN40"},
				"aos_utc":    "2026-11-28T21:12:00Z",
				"los_utc":    "2026-11-28T21:24:00Z",
				"mode":       "FM",
				"comment":    "Portable Arrow yagi",
			},
			{
				"call":       "KP4/KF0ACN",
				"sat_name":   "SO-50",
				"grids":      []string{"FK68"},
				"aos_utc":    "2026-11-29T01:40:00Z",
				"los_utc":    "2026-11-29T01:51:00Z",
				"mode":       "FM",
				"comment":    "San Juan coastal pass",
			},
		},
	})
}

func (s *server) handleDemoSystem(w http.ResponseWriter, r *http.Request) {
	instances := make([]model.InstanceHeartbeat, 0)
	if s.deps.Leases != nil {
		list, err := s.deps.Leases.ListInstances(r.Context())
		if err != nil {
			s.deps.Logger.ErrorContext(r.Context(), "failed to list live instances for demo system", "error", err)
		} else if len(list) > 0 {
			instances = list
		}
	}

	if len(instances) == 0 {
		now := time.Now().UTC()
		version := s.deps.Version
		if version == "" {
			version = "dev"
		}
		instances = []model.InstanceHeartbeat{
			{
				InstanceID: "frontend-demo-01",
				Role:       "frontend",
				Version:    version,
				Hostname:   "signalbook-frontend-1",
				LastSeenAt: now.Add(-4 * time.Second),
				ExpiresAt:  now.Add(41 * time.Second),
			},
			{
				InstanceID: "worker-demo-01",
				Role:       "worker",
				Version:    version,
				Hostname:   "signalbook-worker-1",
				LastSeenAt: now.Add(-6 * time.Second),
				ExpiresAt:  now.Add(39 * time.Second),
			},
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"instances": instances,
		"tasks":     demoScheduledTasks(),
		"jobs": []map[string]any{
			{
				"id":           "01950000-0000-7000-8000-000000000201",
				"task_type":    "adif.import",
				"status":       "completed",
				"attempts":     1,
				"max_attempts": 5,
				"created_at":   "2026-11-28T13:10:00Z",
				"completed_at": "2026-11-28T13:10:14Z",
				"summary":      "Imported 142 QSOs (138 added, 4 merged, 0 skipped)",
			},
			{
				"id":           "01950000-0000-7000-8000-000000000202",
				"task_type":    "ref.hamqsl_solar",
				"status":       "completed",
				"attempts":     1,
				"max_attempts": 3,
				"created_at":   "2026-11-28T14:00:00Z",
				"completed_at": "2026-11-28T14:00:02Z",
				"summary":      "Updated solar flux SFI=162 K=2",
			},
			{
				"id":           "01950000-0000-7000-8000-000000000203",
				"task_type":    "lotw.download_confirmations",
				"status":       "running",
				"attempts":     1,
				"max_attempts": 5,
				"created_at":   "2026-11-28T14:12:00Z",
				"completed_at": nil,
				"summary":      "Fetching confirmations since 2026-11-27",
			},
		},
	})
}

func (s *server) handleDemoImport(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)

	jobID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate demo import job ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue import")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "queued",
		"job_id":  jobID,
		"added":   42,
		"merged":  3,
		"skipped": 1,
		"message": "Import queued in demo mode",
	})
}

func (s *server) handleDemoExport(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)

	format, _ := body["format"].(string)
	if strings.TrimSpace(format) == "" {
		format = "adif"
	}

	jobID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate demo export job ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue export")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":       "ready",
		"job_id":       jobID,
		"format":       format,
		"record_count": 12,
		"filename":     "signalbook-kf0acn-export." + strings.ToLower(format),
		"message":      "Export prepared in demo mode",
	})
}

func (s *server) handleDemoSettings(w http.ResponseWriter, r *http.Request) {
	section := strings.TrimSpace(chi.URLParam(r, "section"))
	if section == "" {
		writeError(w, http.StatusBadRequest, "settings section is required")
		return
	}

	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid settings payload")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"section": section,
		"saved":   true,
		"message": "Settings saved in demo mode",
	})
}

func (s *server) handleDemoTaskRun(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(chi.URLParam(r, "name"))
	if name == "" {
		writeError(w, http.StatusBadRequest, "task name is required")
		return
	}

	jobID, err := id.New()
	if err != nil {
		s.deps.Logger.ErrorContext(r.Context(), "failed to generate demo task job ID", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to enqueue task")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"task":    name,
		"job_id":  jobID,
		"status":  "queued",
		"message": "Task run queued in demo mode",
	})
}

func validateDemoQSO(qso *demoQSO) string {
	qso.Call = strings.ToUpper(strings.TrimSpace(qso.Call))
	qso.Band = strings.ToLower(strings.TrimSpace(qso.Band))
	qso.Mode = strings.ToUpper(strings.TrimSpace(qso.Mode))

	if qso.Call == "" {
		return "call is required"
	}
	if qso.Band == "" {
		return "band is required"
	}
	if qso.Mode == "" {
		return "mode is required"
	}
	return ""
}

func demoOperatorProfile(username, callsign, email, timezone string) demoUser {
	return demoUser{
		ID:             demoUserID,
		Username:       username,
		DisplayName:    "Alex Morgan",
		OperatorName:   "Alex Morgan",
		Nickname:       "Alex",
		Callsign:       callsign,
		ActiveCallsign: callsign,
		PriorCallsigns: []string{"N0QKG"},
		Email:          email,
		Timezone:       timezone,
		Role:           "admin",
		IsAdmin:        true,
		Grid:           "EN34",
	}
}

func demoCallsigns() []model.UserCallsign {
	created := time.Date(2024, 1, 15, 0, 0, 0, 0, time.UTC)
	return []model.UserCallsign{
		{
			ID:        "01950000-0000-7000-8000-000000000011",
			UserID:    demoUserID,
			Callsign:  "KF0ACN",
			IsActive:  true,
			CreatedAt: created,
		},
		{
			ID:        "01950000-0000-7000-8000-000000000012",
			UserID:    demoUserID,
			Callsign:  "N0QKG",
			IsActive:  false,
			CreatedAt: created.AddDate(-2, 0, 0),
		},
	}
}

func demoLogbooksWithLocations() []demoLogbook {
	lbs := demoLogbooks()
	locs := demoStationLocations()
	byLogbook := make(map[string][]demoStationLocation, len(lbs))
	for _, loc := range locs {
		byLogbook[loc.LogbookID] = append(byLogbook[loc.LogbookID], loc)
	}
	for i := range lbs {
		lbs[i].Locations = byLogbook[lbs[i].ID]
		if lbs[i].Locations == nil {
			lbs[i].Locations = make([]demoStationLocation, 0)
		}
	}
	return lbs
}

func demoLogbooks() []demoLogbook {
	return []demoLogbook{
		{
			ID:              demoActiveLogbookID,
			Name:            "General — KF0ACN",
			StationCallsign: "KF0ACN",
			Kind:            "personal",
			Role:            "officer",
			MemberCount:     1,
			QSOCount:        4210,
			DefaultLocation: demoStationLocationID,
		},
		{
			ID:              "lb-pota-kf0acn",
			Name:            "POTA — KF0ACN",
			StationCallsign: "KF0ACN",
			Kind:            "personal",
			Role:            "officer",
			MemberCount:     1,
			QSOCount:        1184,
			DefaultLocation: "loc-pota-us2485",
		},
		{
			ID:              "lb-ct-kf0acn",
			Name:            "Windsor Locks CT — KF0ACN",
			StationCallsign: "KF0ACN",
			Kind:            "personal",
			Role:            "officer",
			MemberCount:     1,
			QSOCount:        342,
			DefaultLocation: "loc-ct-fn31",
		},
		{
			ID:              "lb-pr-kp4-kf0acn",
			Name:            "Puerto Rico — KP4/KF0ACN",
			StationCallsign: "KP4/KF0ACN",
			Kind:            "personal",
			Role:            "officer",
			MemberCount:     1,
			QSOCount:        296,
			DefaultLocation: "loc-pr-fk68",
		},
		{
			ID:              "lb-club-w0ne",
			Name:            "W0NE Club Station",
			StationCallsign: "W0NE",
			Kind:            "club",
			Role:            "officer",
			MemberCount:     14,
			Roles:           []string{"officer", "editor", "operator", "viewer"},
			QSOCount:        810,
			DefaultLocation: "loc-club-w0ne",
		},
	}
}

func demoStationLocations() []demoStationLocation {
	return []demoStationLocation{
		{
			ID:              demoStationLocationID,
			LogbookID:       demoActiveLogbookID,
			Name:            "Home QTH — Minneapolis",
			StationCallsign: "KF0ACN",
			Grid:            "EN34",
			DXCC:            291,
			Country:         "United States",
			State:           "MN",
			County:          "Hennepin",
			CQZone:          4,
			ITUZone:         7,
			IsDefault:       true,
			Lat:             44.9778,
			Lon:             -93.2650,
		},
		{
			ID:              "loc-pota-us2485",
			LogbookID:       "lb-pota-kf0acn",
			Name:            "Fort Snelling State Park",
			StationCallsign: "KF0ACN",
			Grid:            "EN34",
			DXCC:            291,
			Country:         "United States",
			State:           "MN",
			County:          "Dakota",
			CQZone:          4,
			ITUZone:         7,
			POTARef:         "US-2485",
			WWFFRef:         "KFF-2485",
			IsDefault:       true,
			Lat:             44.8872,
			Lon:             -93.1806,
		},
		{
			ID:              "loc-ct-fn31",
			LogbookID:       "lb-ct-kf0acn",
			Name:            "Windsor Locks Portable",
			StationCallsign: "KF0ACN",
			Grid:            "FN31",
			DXCC:            291,
			Country:         "United States",
			State:           "CT",
			County:          "Hartford",
			CQZone:          5,
			ITUZone:         8,
			IsDefault:       true,
			Lat:             41.9293,
			Lon:             -72.6273,
		},
		{
			ID:              "loc-pr-fk68",
			LogbookID:       "lb-pr-kp4-kf0acn",
			Name:            "San Juan Portable",
			StationCallsign: "KP4/KF0ACN",
			Grid:            "FK68",
			DXCC:            202,
			Country:         "Puerto Rico",
			State:           "PR",
			CQZone:          8,
			ITUZone:         11,
			IOTA:            "NA-099",
			IsDefault:       true,
			Lat:             18.4655,
			Lon:             -66.1057,
		},
		{
			ID:              "loc-club-w0ne",
			LogbookID:       "lb-club-w0ne",
			Name:            "W0NE Club Shack",
			StationCallsign: "W0NE",
			Grid:            "EN44",
			DXCC:            291,
			Country:         "United States",
			State:           "MN",
			County:          "Winona",
			CQZone:          4,
			ITUZone:         7,
			IsDefault:       true,
			Lat:             44.0499,
			Lon:             -91.6393,
		},
	}
}

func demoQSOFixtures() []demoQSO {
	return []demoQSO{
		{
			ID:              "01950000-0000-7000-8000-000000000101",
			LogbookID:       demoActiveLogbookID,
			Call:            "VK2BKM",
			QSOStart:        "2026-11-28T13:42:00Z",
			Band:            "20m",
			FreqHz:          14074000,
			Mode:            "FT8",
			RSTSent:         "-07",
			RSTRcvd:         "-04",
			Grid:            "QF56",
			Country:         "Australia",
			CountryCode:     "au",
			DXCC:            150,
			CQZone:          30,
			ITUZone:         59,
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			DistanceKm:      15240,
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-28", RcvdDate: "2026-11-28"},
				EQSL:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-28", RcvdDate: "2026-11-28"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-28", RcvdDate: "2026-11-28"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-28", RcvdDate: "2026-11-28"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-28", EQSLLastUpload: "2026-11-26", EQSLAG: true},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000102",
			LogbookID:       demoActiveLogbookID,
			Call:            "DL1ABC",
			QSOStart:        "2026-11-28T03:12:00Z",
			Band:            "40m",
			FreqHz:          7024500,
			Mode:            "CW",
			RSTSent:         "599",
			RSTRcvd:         "599",
			Grid:            "JO62",
			Country:         "Fed. Rep. of Germany",
			CountryCode:     "de",
			DXCC:            230,
			CQZone:          14,
			ITUZone:         28,
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			DistanceKm:      7120,
			Comment:         "CQ WW CW",
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "R", Rcvd: "N", MsgSent: "PSE QSL via bureau"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-28", RcvdDate: "2026-11-28"},
				EQSL:    demoQSLStatus{Sent: "N", Rcvd: "N"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-28"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-28", RcvdDate: "2026-11-28"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-28", RcvdDate: "2026-11-28"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-27", EQSLLastUpload: "2026-10-12", EQSLAG: true},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000103",
			LogbookID:       demoActiveLogbookID,
			Call:            "G3PQA",
			QSOStart:        "2026-11-27T18:25:00Z",
			Band:            "20m",
			FreqHz:          14235000,
			Mode:            "SSB",
			Submode:         "USB",
			RSTSent:         "59",
			RSTRcvd:         "57",
			Grid:            "IO91",
			Country:         "England",
			CountryCode:     "gb",
			DXCC:            223,
			CQZone:          14,
			ITUZone:         27,
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			DistanceKm:      6420,
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-27", RcvdDate: "2026-11-28", MsgSent: "TNX QSO", MsgRcvd: "73 de London"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-27", RcvdDate: "2026-11-27"},
				EQSL:    demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-27"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-27", RcvdDate: "2026-11-27"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-27"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-25", EQSLLastUpload: "2026-11-20", EQSLAG: true},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000104",
			LogbookID:       demoActiveLogbookID,
			Call:            "JA1YVT",
			QSOStart:        "2026-11-27T22:18:00Z",
			Band:            "15m",
			FreqHz:          21140000,
			Mode:            "MFSK",
			Submode:         "FT4",
			RSTSent:         "+02",
			RSTRcvd:         "-03",
			Grid:            "PM95",
			Country:         "Japan",
			CountryCode:     "jp",
			DXCC:            339,
			CQZone:          25,
			ITUZone:         45,
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			DistanceKm:      9580,
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-27", RcvdDate: "2026-11-28"},
				EQSL:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-27", RcvdDate: "2026-11-27"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-27"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-27", RcvdDate: "2026-11-27"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-28", EQSLLastUpload: "2026-11-27", EQSLAG: true},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000105",
			LogbookID:       demoActiveLogbookID,
			Call:            "K1JT",
			QSOStart:        "2026-11-26T13:05:00Z",
			Band:            "6m",
			FreqHz:          50260000,
			Mode:            "MSK144",
			RSTSent:         "+04",
			RSTRcvd:         "+01",
			Grid:            "FN20",
			Country:         "United States",
			CountryCode:     "us",
			DXCC:            291,
			CQZone:          5,
			ITUZone:         8,
			State:           "NJ",
			PropMode:        "MS",
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			DistanceKm:      1625,
			Comment:         "Meteor scatter ping",
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-26", RcvdDate: "2026-11-26"},
				EQSL:    demoQSLStatus{Sent: "N", Rcvd: "N"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-26", RcvdDate: "2026-11-26"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-26"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-26", EQSLLastUpload: "", EQSLAG: false},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000106",
			LogbookID:       demoActiveLogbookID,
			Call:            "W0VTT",
			QSOStart:        "2026-11-26T02:30:00Z",
			Band:            "2m",
			FreqHz:          146520000,
			Mode:            "FM",
			RSTSent:         "59",
			RSTRcvd:         "59",
			Grid:            "EN34",
			Country:         "United States",
			CountryCode:     "us",
			DXCC:            291,
			CQZone:          4,
			ITUZone:         7,
			State:           "MN",
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			DistanceKm:      24,
			Comment:         "2m simplex calling frequency",
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Q", Rcvd: "N"},
				EQSL:    demoQSLStatus{Sent: "N", Rcvd: "N"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-26", RcvdDate: "2026-11-26"},
				ClubLog: demoQSLStatus{Sent: "N", Rcvd: "N"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-09-14", EQSLLastUpload: "2026-06-02", EQSLAG: false},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000107",
			LogbookID:       demoActiveLogbookID,
			Call:            "K0JM/R",
			QSOStart:        "2026-11-25T19:14:00Z",
			Band:            "70cm",
			FreqHz:          435250000,
			Mode:            "FM",
			RSTSent:         "59",
			RSTRcvd:         "59",
			Grid:            "EN25",
			Country:         "United States",
			CountryCode:     "us",
			DXCC:            291,
			CQZone:          4,
			ITUZone:         7,
			State:           "MN",
			PropMode:        "SAT",
			SatName:         "AO-91",
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			DistanceKm:      215,
			Comment:         "AO-91 overhead pass",
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-25", RcvdDate: "2026-11-25"},
				EQSL:    demoQSLStatus{Sent: "N", Rcvd: "N"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-25", RcvdDate: "2026-11-25"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-25"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-27", EQSLLastUpload: "2026-11-18", EQSLAG: true},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000108",
			LogbookID:       "lb-pota-kf0acn",
			Call:            "VE3VIG",
			QSOStart:        "2026-11-24T17:08:00Z",
			Band:            "40m",
			FreqHz:          7032000,
			Mode:            "CW",
			RSTSent:         "599",
			RSTRcvd:         "579",
			Grid:            "FN03",
			Country:         "Canada",
			CountryCode:     "ca",
			DXCC:            1,
			CQZone:          4,
			ITUZone:         4,
			State:           "ON",
			POTARef:         "CA-0312",
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			MyPOTARef:       "US-2485",
			DistanceKm:      1095,
			Comment:         "Park-to-Park QSO",
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-24", RcvdDate: "2026-11-25"},
				EQSL:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-24", RcvdDate: "2026-11-24"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-24", RcvdDate: "2026-11-24"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-24"},
				HRDlog:  demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-24"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-25", EQSLLastUpload: "2026-11-24", EQSLAG: true},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000109",
			LogbookID:       demoActiveLogbookID,
			Call:            "K0MOS/P",
			QSOStart:        "2026-11-23T16:40:00Z",
			Band:            "20m",
			FreqHz:          14062000,
			Mode:            "CW",
			RSTSent:         "599",
			RSTRcvd:         "559",
			Grid:            "DM79",
			Country:         "United States",
			CountryCode:     "us",
			DXCC:            291,
			CQZone:          4,
			ITUZone:         7,
			State:           "CO",
			SOTARef:         "W0C/FR-004",
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			DistanceKm:      1130,
			Comment:         "SOTA summit chaser",
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-23"},
				EQSL:    demoQSLStatus{Sent: "N", Rcvd: "N"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-23", RcvdDate: "2026-11-24"},
				ClubLog: demoQSLStatus{Sent: "N", Rcvd: "N"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-12", EQSLLastUpload: "2025-08-03", EQSLAG: false},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000110",
			LogbookID:       "lb-pr-kp4-kf0acn",
			Call:            "KP4JRS",
			QSOStart:        "2026-11-22T21:15:00Z",
			Band:            "15m",
			FreqHz:          21074000,
			Mode:            "FT8",
			RSTSent:         "-02",
			RSTRcvd:         "+01",
			Grid:            "FK68",
			Country:         "Puerto Rico",
			CountryCode:     "pr",
			DXCC:            202,
			CQZone:          8,
			ITUZone:         11,
			State:           "PR",
			IOTA:            "NA-099",
			StationCallsign: "KP4/KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "FK68",
			DistanceKm:      18,
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-22", RcvdDate: "2026-11-23"},
				EQSL:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-22", RcvdDate: "2026-11-22"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-22", RcvdDate: "2026-11-22"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-22", RcvdDate: "2026-11-22"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-27", EQSLLastUpload: "2026-11-22", EQSLAG: true},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000111",
			LogbookID:       demoActiveLogbookID,
			Call:            "PY2EX",
			QSOStart:        "2026-11-21T20:15:00Z",
			Band:            "20m",
			FreqHz:          14210000,
			Mode:            "SSB",
			Submode:         "USB",
			RSTSent:         "59",
			RSTRcvd:         "59",
			Grid:            "GG66",
			Country:         "Brazil",
			CountryCode:     "br",
			DXCC:            108,
			CQZone:          11,
			ITUZone:         15,
			StationCallsign: "KF0ACN",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN34",
			DistanceKm:      8410,
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-21"},
				EQSL:    demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-21"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-21"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "N", SentDate: "2026-11-21"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-19", EQSLLastUpload: "2026-11-10", EQSLAG: true},
		},
		{
			ID:              "01950000-0000-7000-8000-000000000112",
			LogbookID:       "lb-club-w0ne",
			Call:            "HB9FAP",
			QSOStart:        "2026-11-20T15:30:00Z",
			Band:            "13cm",
			FreqHz:          2400150000,
			Mode:            "SSB",
			Submode:         "USB",
			RSTSent:         "59",
			RSTRcvd:         "59",
			Grid:            "JN47",
			Country:         "Switzerland",
			CountryCode:     "ch",
			DXCC:            287,
			CQZone:          14,
			ITUZone:         28,
			PropMode:        "SAT",
			SatName:         "QO-100",
			StationCallsign: "W0NE",
			Operator:        "KF0ACN",
			MyGridsquare:    "EN44",
			DistanceKm:      7280,
			Comment:         "Club station QO-100 demo sked",
			QSL: demoQSLSet{
				Paper:   demoQSLStatus{Sent: "N", Rcvd: "N"},
				LoTW:    demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-20", RcvdDate: "2026-11-21"},
				EQSL:    demoQSLStatus{Sent: "N", Rcvd: "N"},
				QRZ:     demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-20", RcvdDate: "2026-11-20"},
				ClubLog: demoQSLStatus{Sent: "Y", Rcvd: "Y", SentDate: "2026-11-20", RcvdDate: "2026-11-20"},
				HRDlog:  demoQSLStatus{Sent: "N", Rcvd: "N"},
				DCL:     demoQSLStatus{Sent: "N", Rcvd: "N"},
			},
			Activity: demoActivity{LoTWLastUpload: "2026-11-24", EQSLLastUpload: "2026-11-15", EQSLAG: true},
		},
	}
}

func demoScheduledTasks() []map[string]any {
	return []map[string]any{
		{"name": "dxcc_cty", "label": "DXCC entities, prefixes, exceptions (ClubLog cty.xml)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:00:00Z", "last_result": "ok (402 entities, 14820 prefixes)"},
		{"name": "hamqsl_solar", "label": "Solar and band conditions (HamQSL)", "cadence": "hourly", "enabled": true, "last_run": "2026-11-28T14:00:00Z", "last_result": "ok (SFI 162, K 2)"},
		{"name": "satellite_tle", "label": "Satellite TLEs (AMSAT / Celestrak)", "cadence": "daily", "enabled": true, "last_run": "2026-11-28T03:00:00Z", "last_result": "ok (94 satellites)"},
		{"name": "lotw_config", "label": "LoTW satellite and config list (config.tq6)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:05:00Z", "last_result": "ok (v11.31)"},
		{"name": "norad_mapping", "label": "NORAD ID mapping (df2et lotw_norad.csv)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:06:00Z", "last_result": "ok (168 mappings)"},
		{"name": "lotw_activity", "label": "LoTW user activity (lotw-user-activity.csv)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:10:00Z", "last_result": "ok (194820 calls)"},
		{"name": "eqsl_activity", "label": "eQSL user activity (eQSLMemberList.csv)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:15:00Z", "last_result": "ok (312440 members)"},
		{"name": "sota_summits", "label": "SOTA summits (summitslist.csv)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:20:00Z", "last_result": "ok (176420 summits)"},
		{"name": "wwff_directory", "label": "WWFF directory (wwff_directory.csv)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:25:00Z", "last_result": "ok (41280 references)"},
		{"name": "pota_parks", "label": "POTA parks (all_parks_ext.csv)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:30:00Z", "last_result": "ok (58910 parks)"},
		{"name": "iota_islands", "label": "IOTA islands (fulllist.json)", "cadence": "monthly", "enabled": true, "last_run": "2026-11-01T05:00:00Z", "last_result": "ok (1214 groups)"},
		{"name": "dok_list", "label": "DARC DOK and SDOK (dok_and_sdok.txt)", "cadence": "monthly", "enabled": true, "last_run": "2026-11-01T05:05:00Z", "last_result": "ok (4820 DOKs)"},
		{"name": "rda_list", "label": "RDA districts (rda_eng.txt)", "cadence": "monthly", "enabled": true, "last_run": "2026-11-01T05:10:00Z", "last_result": "ok (2648 districts)"},
		{"name": "scp_master", "label": "Super Check Partial (clublog.scp.gz)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:35:00Z", "last_result": "ok (84120 calls)"},
		{"name": "vucc_grids", "label": "VUCC grids (vuccgrids.dat)", "cadence": "monthly", "enabled": true, "last_run": "2026-11-01T05:15:00Z", "last_result": "ok (32400 grids)"},
		{"name": "hams_of_note", "label": "Hams of note (hams-of-note.txt)", "cadence": "weekly", "enabled": true, "last_run": "2026-11-24T04:40:00Z", "last_result": "ok (1240 entries)"},
		{"name": "contest_calendar", "label": "Contest calendar (WA7BNM RSS)", "cadence": "every 12h", "enabled": true, "last_run": "2026-11-28T12:00:00Z", "last_result": "ok (28 contests)"},
		{"name": "dxpeditions", "label": "DXpeditions (NG3K ADXO XML)", "cadence": "every 12h", "enabled": true, "last_run": "2026-11-28T12:02:00Z", "last_result": "ok (42 active/upcoming)"},
		{"name": "amsat_status", "label": "AMSAT status reports", "cadence": "every 15m", "enabled": true, "last_run": "2026-11-28T14:15:00Z", "last_result": "ok (118 reports)"},
		{"name": "hamsat_alerts", "label": "Hamsat upcoming alerts", "cadence": "on demand / cached", "enabled": true, "last_run": "2026-11-28T14:10:00Z", "last_result": "ok (14 alerts)"},
	}
}
