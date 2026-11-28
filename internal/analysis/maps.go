package analysis

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/user00265/signalbook/internal/radio"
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
	Call       string  `json:"call"`
	Band       string  `json:"band"`
	Mode       string  `json:"mode"`
	Grid       string  `json:"grid"`
	Lat        float64 `json:"lat"`
	Lon        float64 `json:"lon"`
	MyLat      float64 `json:"my_lat"`
	MyLon      float64 `json:"my_lon"`
	Confirmed  bool    `json:"confirmed"`
	DistanceKm int     `json:"distance_km"`
	QSOStart   string  `json:"qso_start"`
}

// MapGrid represents a deduplicated 4-character Maidenhead grid square summary.
type MapGrid struct {
	Grid      string  `json:"grid"`
	Status    string  `json:"status"`
	Worked    bool    `json:"worked"`
	Confirmed bool    `json:"confirmed"`
	QSOs      int     `json:"qsos"`
	Count     int     `json:"count"`
	Lat       float64 `json:"lat"`
	Lon       float64 `json:"lon"`
}

// MapResponse is the JSON payload returned for the QSO and Maidenhead grid map views.
type MapResponse struct {
	Station *MapStation `json:"station"`
	Paths   []MapPath   `json:"paths"`
	Grids   []MapGrid   `json:"grids"`
}

// MapData loads QSO great-circle endpoints and deduplicated 4-character grid squares
// for the given logbook IDs, optional band filter, and half-open time range [start, end).
func (s *Service) MapData(ctx context.Context, logbookIDs []string, band string, start, end *time.Time) (MapResponse, error) {
	resp := MapResponse{
		Paths: make([]MapPath, 0),
		Grids: make([]MapGrid, 0),
	}
	if len(logbookIDs) == 0 {
		return resp, nil
	}

	query := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("logbook_id IN ?", logbookIDs)

	if normBand := radio.NormalizeBand(band); normBand != "" && normBand != "all" {
		query = query.Where("band = ?", normBand)
	}
	// Half-open time range [start, end): start inclusive, end exclusive.
	if start != nil {
		query = query.Where("qso_start >= ?", start.UTC())
	}
	if end != nil {
		query = query.Where("qso_start < ?", end.UTC())
	}

	var qsos []model.QSO
	if err := query.Order("qso_start DESC, id DESC").Find(&qsos).Error; err != nil {
		return resp, fmt.Errorf("analysis: query map QSOs: %w", err)
	}

	station := s.resolveHomeStation(ctx, logbookIDs, qsos)
	resp.Station = station

	dxccMap := s.loadDXCCMap(ctx)

	type gridAgg struct {
		confirmed bool
		count     int
	}
	grids := make(map[string]*gridAgg)

	for _, q := range qsos {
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
		}

		lat, lon, hasCoords := resolveRemoteCoords(q, dxccMap)
		if !hasCoords {
			continue
		}

		var myLat, myLon float64
		if ml, mo, ok := radio.GridToLatLon(q.MyGridsquare); ok {
			myLat, myLon = ml, mo
		} else if station != nil {
			myLat, myLon = station.Lat, station.Lon
		}

		distKm := q.DistanceKm
		if distKm == 0 && q.MyGridsquare != "" && q.Grid != "" {
			if d, ok := radio.DistanceKm(q.MyGridsquare, q.Grid); ok {
				distKm = d
			}
		}

		mode := strings.TrimSpace(q.Submode)
		if mode == "" {
			mode = strings.TrimSpace(q.Mode)
		}

		resp.Paths = append(resp.Paths, MapPath{
			Call:       q.Call,
			Band:       q.Band,
			Mode:       mode,
			Grid:       strings.ToUpper(strings.TrimSpace(q.Grid)),
			Lat:        lat,
			Lon:        lon,
			MyLat:      myLat,
			MyLon:      myLon,
			Confirmed:  confirmed,
			DistanceKm: distKm,
			QSOStart:   q.QSOStart.UTC().Format(time.RFC3339),
		})
	}

	resp.Grids = make([]MapGrid, 0, len(grids))
	for g4, agg := range grids {
		lat, lon, _ := radio.GridToLatLon(g4)
		status := "worked"
		if agg.confirmed {
			status = "confirmed"
		}
		resp.Grids = append(resp.Grids, MapGrid{
			Grid:      g4,
			Status:    status,
			Worked:    true,
			Confirmed: agg.confirmed,
			QSOs:      agg.count,
			Count:     agg.count,
			Lat:       lat,
			Lon:       lon,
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

func (s *Service) resolveHomeStation(ctx context.Context, logbookIDs []string, qsos []model.QSO) *MapStation {
	var locs []model.StationLocation
	if err := s.db.WithContext(ctx).
		Where("logbook_id IN ?", logbookIDs).
		Order("is_default DESC, created_at ASC").
		Find(&locs).Error; err == nil {
		for _, loc := range locs {
			if lat, lon, ok := radio.GridToLatLon(loc.Gridsquare); ok {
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
		if lat, lon, ok := radio.GridToLatLon(q.MyGridsquare); ok {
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

func resolveRemoteCoords(q model.QSO, dxccMap map[int]model.DXCCEntity) (float64, float64, bool) {
	if lat, lon, ok := radio.GridToLatLon(q.Grid); ok {
		return lat, lon, true
	}
	if q.DXCC > 0 {
		if ent, ok := dxccMap[q.DXCC]; ok && (ent.Lat != 0 || ent.Lon != 0) {
			return ent.Lat, ent.Lon, true
		}
	}
	if ent, ok := radio.LookupDXCC(q.Call); ok && (ent.Lat != 0 || ent.Lon != 0) {
		return ent.Lat, ent.Lon, true
	}
	return 0, 0, false
}
