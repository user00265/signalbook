package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/geo"
	"github.com/user00265/signalbook/internal/refdata"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	amsatFeedKey = "amsat_status"

	earthMuKm3S2     = 398600.4418
	earthRadiusEqKm  = 6378.137
	earthJ2          = 1.08262668e-3
	secondsPerDay    = 86400.0
	minPassElevDeg   = 5.0
	passHorizonHours = 24
	maxReturnedPass  = 100
)

// SatellitePass describes a predicted upcoming satellite pass window for an observer.
type SatellitePass struct {
	Satellite    string `json:"satellite"`
	SatName      string `json:"sat_name"`
	NoradID      int    `json:"norad_id"`
	Mode         string `json:"mode"`
	AOSUTC       string `json:"aos_utc"`
	TCAUTC       string `json:"tca_utc"`
	LOSUTC       string `json:"los_utc"`
	MaxElevation int    `json:"max_elevation"`
	MaxElDeg     int    `json:"max_el_deg"`
	AzimuthDeg   int    `json:"azimuth_deg"`
	AOSAzimuth   int    `json:"aos_azimuth"`
	LOSAzimuth   int    `json:"los_azimuth"`
	UplinkHz     int64  `json:"uplink_hz,omitempty"`
	DownlinkHz   int64  `json:"downlink_hz,omitempty"`
}

// AMSATStatusRow summarizes 24 hours of AMSAT transponder reports for one satellite.
// Slots contains 6 four-hour buckets (-24h..-20h through -4h..now) for the UI grid,
// while Hours contains the 24 individual hourly buckets (oldest to newest).
type AMSATStatusRow struct {
	SatName     string   `json:"sat_name"`
	NoradID     int      `json:"norad_id,omitempty"`
	Mode        string   `json:"mode"`
	ReportCount int      `json:"report_count"`
	NextAOS     string   `json:"next_aos,omitempty"`
	NextMaxEl   int      `json:"next_max_el,omitempty"`
	Slots       []string `json:"slots"`
	Hours       []string `json:"hours,omitempty"`
}

// HamsatAlert represents an upcoming satellite activation annotated with worked/confirmed grid status.
type HamsatAlert struct {
	Call           string            `json:"call"`
	SatName        string            `json:"sat_name"`
	Grids          []string          `json:"grids"`
	GridStatus     map[string]string `json:"grid_status"`
	AOSUTC         string            `json:"aos_utc"`
	LOSUTC         string            `json:"los_utc"`
	Mode           string            `json:"mode"`
	Comment        string            `json:"comment"`
	LoTWLastUpload string            `json:"lotw_last_upload,omitempty"`
}

// SatellitesResponse is the JSON payload returned by the satellites endpoint.
type SatellitesResponse struct {
	Passes       []SatellitePass  `json:"passes"`
	AMSATStatus  []AMSATStatusRow `json:"amsat_status"`
	HamsatAlerts []HamsatAlert    `json:"hamsat_alerts"`
}

// SatellitesData computes upcoming 24-hour satellite passes from stored TLEs,
// parses the cached AMSAT 24-hour status matrix, and annotates Hamsat activations
// against the user's satellite QSOs.
func (s *Service) SatellitesData(
	ctx context.Context,
	logbookIDs []string,
	observerGrid string,
	hamsatBearer string,
	refData *refdata.Service,
) (SatellitesResponse, error) {
	resp := SatellitesResponse{
		Passes:       make([]SatellitePass, 0),
		AMSATStatus:  make([]AMSATStatusRow, 0),
		HamsatAlerts: make([]HamsatAlert, 0),
	}

	now := time.Now().UTC()

	// 1. Predict upcoming passes from stored TLEs if observer coordinates are available.
	obsLat, obsLon, hasObs := s.resolveObserverCoords(ctx, logbookIDs, observerGrid)
	if hasObs {
		var sats []model.Satellite
		if err := s.db.WithContext(ctx).
			Where("tle_line1 <> '' AND tle_line2 <> ''").
			Order("name ASC").
			Find(&sats).Error; err != nil {
			return resp, fmt.Errorf("analysis: load satellites: %w", err)
		}

		for _, sat := range sats {
			tle, ok := parseTLE(sat.TLELine1, sat.TLELine2)
			if !ok {
				continue
			}
			name := strings.TrimSpace(sat.DisplayName)
			if name == "" {
				name = strings.TrimSpace(sat.Name)
			}
			satPasses := predictPasses(name, sat.NoradID, sat.Mode, sat.UplinkHz, sat.DownlinkHz, tle, obsLat, obsLon, now, passHorizonHours*time.Hour)
			resp.Passes = append(resp.Passes, satPasses...)
		}

		sort.Slice(resp.Passes, func(i, j int) bool {
			return resp.Passes[i].AOSUTC < resp.Passes[j].AOSUTC
		})
		if len(resp.Passes) > maxReturnedPass {
			resp.Passes = resp.Passes[:maxReturnedPass]
		}
	}

	// 2. Build AMSAT 24-hour status matrix from cached feed_caches row.
	var amsatCache model.FeedCache
	if err := s.db.WithContext(ctx).
		Where("feed_key = ?", amsatFeedKey).
		First(&amsatCache).Error; err == nil && strings.TrimSpace(amsatCache.Payload) != "" {
		resp.AMSATStatus = buildAMSATMatrix([]byte(amsatCache.Payload), now, resp.Passes)
	}

	// 3. Load worked/confirmed satellite grids and annotate Hamsat activations.
	satGrids := s.loadSatelliteGridStatus(ctx, logbookIDs)
	if refData != nil {
		if rawHamsat, err := refData.FetchHamsatUpcoming(ctx, hamsatBearer); err == nil && len(rawHamsat) > 0 {
			alerts := parseHamsatAlerts(rawHamsat, satGrids)
			s.enrichHamsatLoTW(ctx, alerts)
			resp.HamsatAlerts = alerts
		}
	}

	return resp, nil
}

func (s *Service) resolveObserverCoords(ctx context.Context, logbookIDs []string, observerGrid string) (float64, float64, bool) {
	if lat, lon, ok := geo.GridToLatLon(observerGrid); ok {
		return lat, lon, true
	}
	if len(logbookIDs) == 0 {
		return 0, 0, false
	}
	var loc model.StationLocation
	if err := s.db.WithContext(ctx).
		Model(&model.StationLocation{}).
		Joins("JOIN logbook_station_locations lsl ON lsl.station_location_id = station_locations.id").
		Where("lsl.logbook_id IN ? AND station_locations.gridsquare <> ''", logbookIDs).
		Order("lsl.is_default DESC, station_locations.created_at ASC").
		First(&loc).Error; err == nil {
		if lat, lon, ok := geo.GridToLatLon(loc.Gridsquare); ok {
			return lat, lon, true
		}
	}
	return 0, 0, false
}

func (s *Service) loadSatelliteGridStatus(ctx context.Context, logbookIDs []string) map[string]string {
	out := make(map[string]string)
	if len(logbookIDs) == 0 {
		return out
	}
	var qsos []model.QSO
	if err := s.db.WithContext(ctx).
		Where("logbook_id IN ? AND UPPER(prop_mode) = ?", logbookIDs, "SAT").
		Find(&qsos).Error; err != nil {
		return out
	}
	for _, q := range qsos {
		g4 := normalizeGrid4(q.Grid)
		if g4 == "" {
			continue
		}
		if isConfirmed(q) {
			out[g4] = "confirmed"
		} else if out[g4] != "confirmed" {
			out[g4] = "worked"
		}
	}
	return out
}

func (s *Service) enrichHamsatLoTW(ctx context.Context, alerts []HamsatAlert) {
	if len(alerts) == 0 {
		return
	}
	calls := make([]string, 0, len(alerts)*2)
	seen := make(map[string]struct{}, len(alerts)*2)
	addCall := func(c string) {
		if c == "" {
			return
		}
		if _, ok := seen[c]; !ok {
			seen[c] = struct{}{}
			calls = append(calls, c)
		}
	}
	for _, a := range alerts {
		c := strings.ToUpper(strings.TrimSpace(a.Call))
		addCall(c)
		if base := callsign.ParseCallsign(c).Base; base != "" && base != c {
			addCall(base)
		}
	}
	if len(calls) == 0 {
		return
	}

	var rows []model.UserActivity
	if err := s.db.WithContext(ctx).
		Where("service = ? AND callsign IN ?", "lotw", calls).
		Find(&rows).Error; err != nil {
		return
	}
	byCall := make(map[string]string, len(rows))
	for _, r := range rows {
		if r.LastActivityAt != nil {
			byCall[strings.ToUpper(r.Callsign)] = r.LastActivityAt.UTC().Format("2006-01-02")
		}
	}
	for i := range alerts {
		c := strings.ToUpper(strings.TrimSpace(alerts[i].Call))
		if dt, ok := byCall[c]; ok {
			alerts[i].LoTWLastUpload = dt
			continue
		}
		if base := callsign.ParseCallsign(c).Base; base != "" {
			if dt, ok := byCall[base]; ok {
				alerts[i].LoTWLastUpload = dt
			}
		}
	}
}

// --- Simplified Keplerian + J2 TLE pass predictor ---

type tleElements struct {
	epoch      time.Time
	inclRad    float64
	raanRad    float64
	ecc        float64
	argPerRad  float64
	meanAnom   float64
	meanMotion float64 // revolutions per day
}

func parseTLE(line1, line2 string) (tleElements, bool) {
	l1 := strings.TrimSpace(line1)
	l2 := strings.TrimSpace(line2)
	if len(l1) < 32 || len(l2) < 63 {
		return tleElements{}, false
	}
	if l1[0] != '1' || l2[0] != '2' {
		return tleElements{}, false
	}

	yr, err := strconv.Atoi(strings.TrimSpace(l1[18:20]))
	if err != nil {
		return tleElements{}, false
	}
	if yr < 57 {
		yr += 2000
	} else {
		yr += 1900
	}
	dayFrac, err := strconv.ParseFloat(strings.TrimSpace(l1[20:32]), 64)
	if err != nil || dayFrac < 1 {
		return tleElements{}, false
	}
	epoch := time.Date(yr, time.January, 1, 0, 0, 0, 0, time.UTC).
		Add(time.Duration((dayFrac - 1.0) * secondsPerDay * float64(time.Second)))

	inclDeg, err := strconv.ParseFloat(strings.TrimSpace(l2[8:16]), 64)
	if err != nil {
		return tleElements{}, false
	}
	raanDeg, err := strconv.ParseFloat(strings.TrimSpace(l2[17:25]), 64)
	if err != nil {
		return tleElements{}, false
	}
	ecc, err := strconv.ParseFloat("0."+strings.TrimSpace(l2[26:33]), 64)
	if err != nil || ecc >= 1.0 {
		return tleElements{}, false
	}
	argPerDeg, err := strconv.ParseFloat(strings.TrimSpace(l2[34:42]), 64)
	if err != nil {
		return tleElements{}, false
	}
	meanAnomDeg, err := strconv.ParseFloat(strings.TrimSpace(l2[43:51]), 64)
	if err != nil {
		return tleElements{}, false
	}
	meanMotion, err := strconv.ParseFloat(strings.TrimSpace(l2[52:63]), 64)
	if err != nil || meanMotion <= 0 {
		return tleElements{}, false
	}

	deg2rad := math.Pi / 180.0
	return tleElements{
		epoch:      epoch,
		inclRad:    inclDeg * deg2rad,
		raanRad:    raanDeg * deg2rad,
		ecc:        ecc,
		argPerRad:  argPerDeg * deg2rad,
		meanAnom:   meanAnomDeg * deg2rad,
		meanMotion: meanMotion,
	}, true
}

func predictPasses(
	satName string,
	noradID int,
	mode string,
	uplinkHz int64,
	downlinkHz int64,
	tle tleElements,
	obsLatDeg, obsLonDeg float64,
	start time.Time,
	horizon time.Duration,
) []SatellitePass {
	// Skip geostationary / deep-space objects (mean motion < 2 rev/day do not have LEO passes).
	if tle.meanMotion < 2.0 {
		return nil
	}

	passMode := strings.TrimSpace(mode)
	if passMode == "" {
		passMode = "LEO"
	}

	nRadS := tle.meanMotion * 2.0 * math.Pi / secondsPerDay
	a := math.Cbrt(earthMuKm3S2 / (nRadS * nRadS))
	p := a * (1.0 - tle.ecc*tle.ecc)
	if p <= earthRadiusEqKm*0.9 {
		return nil
	}
	cosI := math.Cos(tle.inclRad)
	j2Factor := earthJ2 * (earthRadiusEqKm / p) * (earthRadiusEqKm / p)
	raanDot := -1.5 * nRadS * j2Factor * cosI
	argPerDot := 0.75 * nRadS * j2Factor * (5.0*cosI*cosI - 1.0)

	const step = time.Minute
	steps := int(horizon / step)

	var passes []SatellitePass
	inPass := false
	var aosTime, tcaTime time.Time
	var maxEl, aosAz, lastAz float64

	for i := 0; i <= steps; i++ {
		t := start.Add(time.Duration(i) * step)
		el, az := satLookAngles(tle, nRadS, a, raanDot, argPerDot, obsLatDeg, obsLonDeg, t)

		if el >= 0 {
			if !inPass {
				inPass = true
				aosTime = t
				tcaTime = t
				maxEl = el
				aosAz = az
			}
			if el > maxEl {
				maxEl = el
				tcaTime = t
			}
			lastAz = az
		} else if inPass {
			if maxEl >= minPassElevDeg {
				maxElInt := int(math.Round(maxEl))
				aosAzInt := int(math.Round(aosAz)) % 360
				losAzInt := int(math.Round(lastAz)) % 360
				passes = append(passes, SatellitePass{
					Satellite:    satName,
					SatName:      satName,
					NoradID:      noradID,
					Mode:         passMode,
					AOSUTC:       aosTime.UTC().Format(time.RFC3339),
					TCAUTC:       tcaTime.UTC().Format(time.RFC3339),
					LOSUTC:       t.UTC().Format(time.RFC3339),
					MaxElevation: maxElInt,
					MaxElDeg:     maxElInt,
					AzimuthDeg:   aosAzInt,
					AOSAzimuth:   aosAzInt,
					LOSAzimuth:   losAzInt,
					UplinkHz:     uplinkHz,
					DownlinkHz:   downlinkHz,
				})
			}
			inPass = false
		}
	}

	return passes
}

func satLookAngles(
	tle tleElements,
	nRadS, a, raanDot, argPerDot float64,
	obsLatDeg, obsLonDeg float64,
	t time.Time,
) (elDeg, azDeg float64) {
	dt := t.Sub(tle.epoch).Seconds()
	M := math.Mod(tle.meanAnom+nRadS*dt, 2.0*math.Pi)
	if M < 0 {
		M += 2.0 * math.Pi
	}

	// Solve Kepler's equation E - e*sin(E) = M via Newton-Raphson.
	E := M
	for range 5 {
		f := E - tle.ecc*math.Sin(E) - M
		fp := 1.0 - tle.ecc*math.Cos(E)
		E -= f / fp
	}

	sinE, cosE := math.Sin(E), math.Cos(E)
	sqrtOneMinusE2 := math.Sqrt(1.0 - tle.ecc*tle.ecc)
	nu := math.Atan2(sqrtOneMinusE2*sinE, cosE-tle.ecc)
	r := a * (1.0 - tle.ecc*cosE)

	omega := tle.argPerRad + argPerDot*dt
	raan := tle.raanRad + raanDot*dt
	u := omega + nu

	cosU, sinU := math.Cos(u), math.Sin(u)
	cosO, sinO := math.Cos(raan), math.Sin(raan)
	cosI, sinI := math.Cos(tle.inclRad), math.Sin(tle.inclRad)

	// Satellite position in ECI (km).
	xECI := r * (cosO*cosU - sinO*sinU*cosI)
	yECI := r * (sinO*cosU + cosO*sinU*cosI)
	zECI := r * (sinU * sinI)

	// Rotate ECI -> ECEF by Greenwich Mean Sidereal Time.
	gmst := gmstRad(t)
	cosG, sinG := math.Cos(gmst), math.Sin(gmst)
	xECEF := xECI*cosG + yECI*sinG
	yECEF := -xECI*sinG + yECI*cosG
	zECEF := zECI

	// Observer ECEF (spherical Earth approximation).
	deg2rad := math.Pi / 180.0
	lat := obsLatDeg * deg2rad
	lon := obsLonDeg * deg2rad
	sinLat, cosLat := math.Sin(lat), math.Cos(lat)
	sinLon, cosLon := math.Sin(lon), math.Cos(lon)

	obsX := earthRadiusEqKm * cosLat * cosLon
	obsY := earthRadiusEqKm * cosLat * sinLon
	obsZ := earthRadiusEqKm * sinLat

	dx := xECEF - obsX
	dy := yECEF - obsY
	dz := zECEF - obsZ

	// Topocentric East-North-Up coordinates.
	east := -sinLon*dx + cosLon*dy
	north := -sinLat*cosLon*dx - sinLat*sinLon*dy + cosLat*dz
	up := cosLat*cosLon*dx + cosLat*sinLon*dy + sinLat*dz

	rng := math.Sqrt(east*east + north*north + up*up)
	if rng == 0 {
		return -90, 0
	}

	el := math.Asin(math.Max(-1, math.Min(1, up/rng))) * (180.0 / math.Pi)
	az := math.Atan2(east, north) * (180.0 / math.Pi)
	if az < 0 {
		az += 360.0
	}
	return el, az
}

func gmstRad(t time.Time) float64 {
	// Julian date from Unix seconds (J2000 = 2451545.0 at 2000-01-01T12:00:00Z).
	jd := float64(t.UTC().Unix())/secondsPerDay + 2440587.5
	d := jd - 2451545.0
	gmstDeg := math.Mod(280.46061837+360.98564736629*d, 360.0)
	if gmstDeg < 0 {
		gmstDeg += 360.0
	}
	return gmstDeg * (math.Pi / 180.0)
}

// --- AMSAT 24-hour status matrix ---

type amsatReport struct {
	Name                 string `json:"name"`
	SatelliteDisplayName string `json:"satellite_display_name"`
	NoradCatID           int    `json:"norad_cat_id"`
	ReportedTime         string `json:"reported_time"`
	ObservationTime      string `json:"observation_time"`
	Report               string `json:"report"`
	Status               string `json:"status"`
	Mode                 string `json:"mode"`
	SupersededBy         *int   `json:"superseded_by"`
}

func buildAMSATMatrix(raw []byte, now time.Time, passes []SatellitePass) []AMSATStatusRow {
	var reports []amsatReport
	var wrapper struct {
		Data []amsatReport `json:"data"`
	}
	if err := json.Unmarshal(raw, &wrapper); err == nil && len(wrapper.Data) > 0 {
		reports = wrapper.Data
	} else if err := json.Unmarshal(raw, &reports); err != nil {
		return make([]AMSATStatusRow, 0)
	}

	// Index soonest upcoming pass by NORAD ID and normalized satellite name.
	nextByNorad := make(map[int]SatellitePass, len(passes))
	nextByKey := make(map[string]SatellitePass, len(passes))
	for _, p := range passes {
		if p.NoradID > 0 {
			if _, ok := nextByNorad[p.NoradID]; !ok {
				nextByNorad[p.NoradID] = p
			}
		}
		if k := normalizeAMSATSatKey(p.SatName); k != "" {
			if _, ok := nextByKey[k]; !ok {
				nextByKey[k] = p
			}
		}
	}

	windowStart := now.UTC().Add(-24 * time.Hour)

	type satStatusAcc struct {
		displayName string
		noradID     int
		mode        string
		reportCount int
		hours       [24]int // 0 = no report, 1..4 = Not Heard / Telemetry / Crew Active / Heard
	}
	bySat := make(map[string]*satStatusAcc)

	for _, rep := range reports {
		if rep.SupersededBy != nil {
			continue
		}
		keyName := strings.TrimSpace(rep.Name)
		if keyName == "" {
			keyName = strings.TrimSpace(rep.SatelliteDisplayName)
		}
		if keyName == "" {
			continue
		}
		rawTime := rep.ReportedTime
		if rawTime == "" {
			rawTime = rep.ObservationTime
		}
		ts, ok := parseFlexibleUTC(rawTime)
		if !ok {
			continue
		}
		offset := ts.Sub(windowStart)
		if offset < 0 || offset >= 24*time.Hour {
			continue
		}
		hourIdx := int(offset / time.Hour)
		if hourIdx < 0 || hourIdx >= 24 {
			continue
		}

		rawState := rep.Report
		if rawState == "" {
			rawState = rep.Status
		}
		prio := amsatStatusPriority(rawState)

		displayName, parsedMode := splitAMSATDisplayAndMode(rep.SatelliteDisplayName, keyName, rep.Mode)

		acc, exists := bySat[keyName]
		if !exists {
			acc = &satStatusAcc{
				displayName: displayName,
				noradID:     rep.NoradCatID,
				mode:        parsedMode,
			}
			bySat[keyName] = acc
		}
		if acc.noradID == 0 && rep.NoradCatID > 0 {
			acc.noradID = rep.NoradCatID
		}
		if acc.mode == "" && parsedMode != "" {
			acc.mode = parsedMode
		}
		acc.reportCount++
		if prio > acc.hours[hourIdx] {
			acc.hours[hourIdx] = prio
		}
	}

	rows := make([]AMSATStatusRow, 0, len(bySat))
	for keyName, acc := range bySat {
		hours := make([]string, 24)
		for h := range 24 {
			hours[h] = amsatPriorityLabel(acc.hours[h])
		}
		slots := make([]string, 6)
		for slot := range 6 {
			best := 0
			for h := slot * 4; h < (slot+1)*4; h++ {
				if acc.hours[h] > best {
					best = acc.hours[h]
				}
			}
			slots[slot] = amsatPriorityLabel(best)
		}
		mode := acc.mode
		if mode == "" {
			mode = "Transponder"
		}
		row := AMSATStatusRow{
			SatName:     acc.displayName,
			NoradID:     acc.noradID,
			Mode:        mode,
			ReportCount: acc.reportCount,
			Slots:       slots,
			Hours:       hours,
		}
		if acc.noradID > 0 {
			if p, ok := nextByNorad[acc.noradID]; ok {
				row.NextAOS = p.AOSUTC
				row.NextMaxEl = p.MaxElevation
			}
		}
		if row.NextAOS == "" {
			if p, ok := nextByKey[normalizeAMSATSatKey(keyName)]; ok {
				row.NextAOS = p.AOSUTC
				row.NextMaxEl = p.MaxElevation
			}
		}
		rows = append(rows, row)
	}

	sort.Slice(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].SatName) < strings.ToLower(rows[j].SatName)
	})
	return rows
}

func splitAMSATDisplayAndMode(displayName, rawName, explicitMode string) (string, string) {
	label := strings.TrimSpace(displayName)
	if label == "" {
		label = strings.ReplaceAll(strings.TrimSpace(rawName), "_", " ")
	}
	mode := strings.TrimSpace(explicitMode)
	if start := strings.IndexByte(label, '['); start >= 0 {
		if end := strings.IndexByte(label[start+1:], ']'); end >= 0 {
			if mode == "" {
				mode = strings.TrimSpace(label[start+1 : start+1+end])
			}
			base := strings.TrimSpace(label[:start])
			if base != "" {
				label = base
			}
		}
	}
	return label, mode
}

func normalizeAMSATSatKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if idx := strings.IndexAny(s, "[_("); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	s = strings.ToUpper(s)
	switch s {
	case "ISS":
		return "ARISS"
	case "SONATE-2":
		return "SONATE"
	}
	if strings.HasPrefix(s, "TEVEL2-") {
		return "TEV2-" + strings.TrimPrefix(s, "TEVEL2-")
	}
	return s
}

// amsatStatusPriority follows Wavelog's Amsatstatus.php priority:
// Heard (4) > Crew Active (3) > Telemetry Only (2) > Not Heard (1).
func amsatStatusPriority(raw string) int {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(s, "not heard") || strings.Contains(s, "not_heard"):
		return 1
	case strings.Contains(s, "telemetry"):
		return 2
	case strings.Contains(s, "crew"):
		return 3
	case strings.Contains(s, "heard") || strings.Contains(s, "active"):
		return 4
	default:
		return 1
	}
}

func amsatPriorityLabel(prio int) string {
	switch prio {
	case 4:
		return "heard"
	case 3:
		return "crew_active"
	case 2:
		return "telemetry"
	case 1:
		return "not_heard"
	default:
		return "no_report"
	}
}

// --- Hamsat upcoming activations ---

type hamsatRawAlert struct {
	Callsign  string   `json:"callsign"`
	Call      string   `json:"call"`
	SatName   string   `json:"sat_name"`
	Satellite struct {
		Name string `json:"name"`
	} `json:"satellite"`
	Grids   []string `json:"grids"`
	AOSAt   string   `json:"aos_at"`
	AOSUTC  string   `json:"aos_utc"`
	LOSAt   string   `json:"los_at"`
	LOSUTC  string   `json:"los_utc"`
	Mode    string   `json:"mode"`
	Comment string   `json:"comment"`
}

func parseHamsatAlerts(raw []byte, satGrids map[string]string) []HamsatAlert {
	var items []hamsatRawAlert
	var wrapper struct {
		Data []hamsatRawAlert `json:"data"`
	}
	if err := json.Unmarshal(raw, &wrapper); err == nil && len(wrapper.Data) > 0 {
		items = wrapper.Data
	} else if err := json.Unmarshal(raw, &items); err != nil {
		return make([]HamsatAlert, 0)
	}

	alerts := make([]HamsatAlert, 0, len(items))
	for _, it := range items {
		call := strings.ToUpper(strings.TrimSpace(it.Callsign))
		if call == "" {
			call = strings.ToUpper(strings.TrimSpace(it.Call))
		}
		if call == "" {
			continue
		}
		satName := strings.TrimSpace(it.Satellite.Name)
		if satName == "" {
			satName = strings.TrimSpace(it.SatName)
		}
		aos := strings.TrimSpace(it.AOSAt)
		if aos == "" {
			aos = strings.TrimSpace(it.AOSUTC)
		}
		los := strings.TrimSpace(it.LOSAt)
		if los == "" {
			los = strings.TrimSpace(it.LOSUTC)
		}

		grids := make([]string, 0, len(it.Grids))
		gridStatus := make(map[string]string, len(it.Grids))
		for _, g := range it.Grids {
			g4 := normalizeGrid4(g)
			if g4 == "" {
				continue
			}
			grids = append(grids, g4)
			if st, ok := satGrids[g4]; ok {
				gridStatus[g4] = st
			} else {
				gridStatus[g4] = "unworked"
			}
		}

		alerts = append(alerts, HamsatAlert{
			Call:       call,
			SatName:    satName,
			Grids:      grids,
			GridStatus: gridStatus,
			AOSUTC:     aos,
			LOSUTC:     los,
			Mode:       strings.TrimSpace(it.Mode),
			Comment:    strings.TrimSpace(it.Comment),
		})
	}
	return alerts
}

func parseFlexibleUTC(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}
