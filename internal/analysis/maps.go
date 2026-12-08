package analysis

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/geo"
	"github.com/user00265/signalbook/internal/store/model"
)

// MapStation describes the home station origin plotted on the QSO map.
type MapStation struct {
	Call string  `json:"call"`
	Grid string  `json:"grid"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

// MapPath represents a single QSO great-circle path endpoint.
type MapPath struct {
	Call              string  `json:"call"`
	Band              string  `json:"band"`
	Mode              string  `json:"mode"`
	Grid              string  `json:"grid"`
	Lat               float64 `json:"lat"`
	Lon               float64 `json:"lon"`
	MyLat             float64 `json:"my_lat"`
	MyLon             float64 `json:"my_lon"`
	MyGridsquare      string  `json:"my_gridsquare,omitempty"`
	StationCallsign   string  `json:"station_callsign,omitempty"`
	LogbookID         string  `json:"logbook_id,omitempty"`
	StationLocationID string  `json:"station_location_id,omitempty"`
	Confirmed         bool    `json:"confirmed"`
	ConfirmedPaper    bool    `json:"confirmed_paper"`
	ConfirmedLoTW     bool    `json:"confirmed_lotw"`
	ConfirmedEQSL     bool    `json:"confirmed_eqsl"`
	ConfirmedQRZ      bool    `json:"confirmed_qrz"`
	ConfirmedClubLog  bool    `json:"confirmed_clublog"`
	DistanceKm        int     `json:"distance_km"`
	QSOStart          string  `json:"qso_start"`
}

// MapGrid represents a deduplicated 4-character Maidenhead grid square summary.
type MapGrid struct {
	Grid             string     `json:"grid"`
	Status           string     `json:"status"`
	Worked           bool       `json:"worked"`
	Confirmed        bool       `json:"confirmed"`
	ConfirmedPaper   bool       `json:"confirmed_paper"`
	ConfirmedLoTW    bool       `json:"confirmed_lotw"`
	ConfirmedEQSL    bool       `json:"confirmed_eqsl"`
	ConfirmedQRZ     bool       `json:"confirmed_qrz"`
	ConfirmedClubLog bool       `json:"confirmed_clublog"`
	QSOs             int        `json:"qsos"`
	Count            int        `json:"count"`
	Lat              float64    `json:"lat"`
	Lon              float64    `json:"lon"`
	LastQSO          *time.Time `json:"last_qso,omitempty"`
}

// MapResponse is the JSON payload returned for the QSO and Maidenhead grid map views.
type MapResponse struct {
	Station *MapStation `json:"station"`
	Paths   []MapPath   `json:"paths"`
	Grids   []MapGrid   `json:"grids"`
}

// MapData loads QSO great-circle endpoints and deduplicated 4-character grid squares
// for the given scope and optional band filter. Time bounds [Start, End) are half-open.
func (s *Service) MapData(ctx context.Context, scope model.QSOScope, band string) (MapResponse, error) {
	resp := MapResponse{
		Paths: make([]MapPath, 0),
		Grids: make([]MapGrid, 0),
	}
	if len(scope.LogbookIDs) == 0 {
		return resp, nil
	}

	query := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("logbook_id IN ?", scope.LogbookIDs)

	if locID := strings.TrimSpace(scope.StationLocationID); locID != "" {
		query = query.Where("station_location_id = ?", locID)
	}
	if stationCall := strings.ToUpper(strings.TrimSpace(scope.StationCallsign)); stationCall != "" {
		query = query.Where("UPPER(station_callsign) = ?", stationCall)
	}
	if normBand := adif.NormalizeBand(band); normBand != "" && normBand != "all" {
		query = query.Where("band = ?", normBand)
	}
	// Half-open time range [Start, End): Start inclusive, End exclusive.
	if scope.Start != nil {
		query = query.Where("qso_start >= ?", scope.Start.UTC())
	}
	if scope.End != nil {
		query = query.Where("qso_start < ?", scope.End.UTC())
	}

	var qsos []model.QSO
	if err := query.Order("qso_start DESC, id DESC").Find(&qsos).Error; err != nil {
		return resp, fmt.Errorf("analysis: query map QSOs: %w", err)
	}

	station := s.resolveHomeStation(ctx, scope, qsos)
	resp.Station = station

	dxccMap := s.loadDXCCMap(ctx)

	type gridAgg struct {
		confirmed        bool
		confirmedPaper   bool
		confirmedLoTW    bool
		confirmedEQSL    bool
		confirmedQRZ     bool
		confirmedClubLog bool
		count            int
		lastQSO          time.Time
	}
	grids := make(map[string]*gridAgg)

	for _, q := range qsos {
		confPaper := adif.IsQSLConfirmed(q.QSLRcvd)
		confLoTW := adif.IsQSLConfirmed(q.LoTWQSLRcvd)
		confEQSL := adif.IsQSLConfirmed(q.EQSLQSLRcvd)
		confQRZ := adif.IsQSLConfirmed(q.QRZQSLRcvd)
		confClubLog := adif.IsQSLConfirmed(q.ClubLogQSLRcvd)
		confirmed := isConfirmed(q)

		if g4 := normalizeGrid4(q.Grid); g4 != "" {
			agg, ok := grids[g4]
			if !ok {
				agg = &gridAgg{}
				grids[g4] = agg
			}
			agg.count++
			if confirmed {
				agg.confirmed = true
			}
			if confPaper {
				agg.confirmedPaper = true
			}
			if confLoTW {
				agg.confirmedLoTW = true
			}
			if confEQSL {
				agg.confirmedEQSL = true
			}
			if confQRZ {
				agg.confirmedQRZ = true
			}
			if confClubLog {
				agg.confirmedClubLog = true
			}
			qsoUTC := q.QSOStart.UTC()
			if !qsoUTC.IsZero() && (agg.lastQSO.IsZero() || qsoUTC.After(agg.lastQSO)) {
				agg.lastQSO = qsoUTC
			}
		}

		lat, lon, hasCoords := s.resolveRemoteCoords(ctx, q, dxccMap)
		if !hasCoords {
			continue
		}

		var myLat, myLon float64
		if ml, mo, ok := geo.GridToLatLon(q.MyGridsquare); ok {
			myLat, myLon = ml, mo
		} else if station != nil {
			myLat, myLon = station.Lat, station.Lon
		}

		distKm := q.DistanceKm
		if distKm == 0 && q.MyGridsquare != "" && q.Grid != "" {
			if d, ok := geo.DistanceKm(q.MyGridsquare, q.Grid); ok {
				distKm = d
			}
		}

		mode := strings.TrimSpace(q.Submode)
		if mode == "" {
			mode = strings.TrimSpace(q.Mode)
		}

		resp.Paths = append(resp.Paths, MapPath{
			Call:              q.Call,
			Band:              q.Band,
			Mode:              mode,
			Grid:              strings.ToUpper(strings.TrimSpace(q.Grid)),
			Lat:               lat,
			Lon:               lon,
			MyLat:             myLat,
			MyLon:             myLon,
			MyGridsquare:      strings.ToUpper(strings.TrimSpace(q.MyGridsquare)),
			StationCallsign:   strings.ToUpper(strings.TrimSpace(q.StationCallsign)),
			LogbookID:         q.LogbookID,
			StationLocationID: q.StationLocationID,
			Confirmed:         confirmed,
			ConfirmedPaper:    confPaper,
			ConfirmedLoTW:     confLoTW,
			ConfirmedEQSL:     confEQSL,
			ConfirmedQRZ:      confQRZ,
			ConfirmedClubLog:  confClubLog,
			DistanceKm:        distKm,
			QSOStart:          q.QSOStart.UTC().Format(time.RFC3339),
		})
	}

	resp.Grids = make([]MapGrid, 0, len(grids))
	for g4, agg := range grids {
		lat, lon, _ := geo.GridToLatLon(g4)
		status := "worked"
		if agg.confirmed {
			status = "confirmed"
		}
		var lastQSO *time.Time
		if !agg.lastQSO.IsZero() {
			t := agg.lastQSO
			lastQSO = &t
		}
		resp.Grids = append(resp.Grids, MapGrid{
			Grid:             g4,
			Status:           status,
			Worked:           true,
			Confirmed:        agg.confirmed,
			ConfirmedPaper:   agg.confirmedPaper,
			ConfirmedLoTW:    agg.confirmedLoTW,
			ConfirmedEQSL:    agg.confirmedEQSL,
			ConfirmedQRZ:     agg.confirmedQRZ,
			ConfirmedClubLog: agg.confirmedClubLog,
			QSOs:             agg.count,
			Count:            agg.count,
			Lat:              lat,
			Lon:              lon,
			LastQSO:          lastQSO,
		})
	}

	sort.Slice(resp.Grids, func(i, j int) bool {
		if resp.Grids[i].Count != resp.Grids[j].Count {
			return resp.Grids[i].Count > resp.Grids[j].Count
		}
		return resp.Grids[i].Grid < resp.Grids[j].Grid
	})

	return resp, nil
}

func (s *Service) resolveHomeStation(ctx context.Context, scope model.QSOScope, qsos []model.QSO) *MapStation {
	locQuery := s.db.WithContext(ctx).
		Model(&model.StationLocation{}).
		Joins("JOIN logbook_station_locations lsl ON lsl.station_location_id = station_locations.id").
		Where("lsl.logbook_id IN ?", scope.LogbookIDs)
	if locID := strings.TrimSpace(scope.StationLocationID); locID != "" {
		locQuery = locQuery.Where("station_locations.id = ?", locID)
	}
	if stationCall := strings.ToUpper(strings.TrimSpace(scope.StationCallsign)); stationCall != "" {
		locQuery = locQuery.Where("UPPER(station_locations.station_callsign) = ?", stationCall)
	}
	var locs []model.StationLocation
	if err := locQuery.
		Order("lsl.is_default DESC, station_locations.created_at ASC").
		Find(&locs).Error; err == nil {
		for _, loc := range locs {
			if lat, lon, ok := geo.GridToLatLon(loc.Gridsquare); ok {
				return &MapStation{
					Call: loc.StationCallsign,
					Grid: strings.ToUpper(strings.TrimSpace(loc.Gridsquare)),
					Lat:  lat,
					Lon:  lon,
				}
			}
		}
	}

	for _, q := range qsos {
		if lat, lon, ok := geo.GridToLatLon(q.MyGridsquare); ok {
			return &MapStation{
				Call: q.StationCallsign,
				Grid: strings.ToUpper(strings.TrimSpace(q.MyGridsquare)),
				Lat:  lat,
				Lon:  lon,
			}
		}
	}

	return nil
}

func (s *Service) resolveRemoteCoords(ctx context.Context, q model.QSO, dxccMap map[int]model.DXCCEntity) (float64, float64, bool) {
	if lat, lon, ok := geo.GridToLatLon(q.Grid); ok {
		return lat, lon, true
	}
	if q.DXCC > 0 {
		if ent, ok := dxccMap[q.DXCC]; ok && (ent.Lat != 0 || ent.Lon != 0) {
			return ent.Lat, ent.Lon, true
		}
	}
	if s.refdata != nil {
		if ent, ok := s.refdata.LookupDXCC(ctx, q.Call, q.QSOStart); ok && (ent.Lat != 0 || ent.Lon != 0) {
			return ent.Lat, ent.Lon, true
		}
	}
	return 0, 0, false
}
