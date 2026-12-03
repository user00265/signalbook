package analysis

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/geo"
	"github.com/user00265/signalbook/internal/refdata"
	"github.com/user00265/signalbook/internal/store/model"
)

// StatsSummary provides top-level logbook totals for the statistics view.
type StatsSummary struct {
	TotalQSOs     int `json:"total_qsos"`
	ConfirmedQSOs int `json:"confirmed_qsos"`
	BandsWorked   int `json:"bands_worked"`
	ModesWorked   int `json:"modes_worked"`
	DXCCWorked    int `json:"dxcc_worked"`
	GridsWorked   int `json:"grids_worked"`
}

// BandModeRow aggregates QSO counts by band across major mode columns.
type BandModeRow struct {
	Band   string `json:"band"`
	FT8    int    `json:"ft8"`
	CW     int    `json:"cw"`
	SSB    int    `json:"ssb"`
	FT4    int    `json:"ft4"`
	FM     int    `json:"fm"`
	MSK144 int    `json:"msk144"`
	Other  int    `json:"other,omitempty"`
	Total  int    `json:"total"`
}

// YearlyStat holds total QSOs logged in a calendar year.
type YearlyStat struct {
	Year int `json:"year"`
	QSOs int `json:"qsos"`
}

// ContinentStat holds QSO totals grouped by continent code.
type ContinentStat struct {
	Continent string `json:"continent"`
	Name      string `json:"name"`
	QSOs      int    `json:"qsos"`
}

// DXCCStat holds QSO totals for a worked DXCC entity.
type DXCCStat struct {
	DXCC        int    `json:"dxcc"`
	Entity      string `json:"entity"`
	CountryCode string `json:"country_code"`
	QSOs        int    `json:"qsos"`
}

// DistanceRecord records the longest great-circle QSO path on a band.
type DistanceRecord struct {
	Band        string `json:"band"`
	Call        string `json:"call"`
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	Mode        string `json:"mode"`
	DistanceKm  int    `json:"distance_km"`
	QSOStart    string `json:"qso_start"`
}

// QSLBreakdownRow holds per-service QSL confirmation totals grouped by band or mode.
type QSLBreakdownRow struct {
	Band      string `json:"band,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Total     int    `json:"total"`
	LoTW      int    `json:"lotw"`
	QRZ       int    `json:"qrz"`
	EQSL      int    `json:"eqsl"`
	Paper     int    `json:"paper"`
	ClubLog   int    `json:"clublog"`
	Confirmed int    `json:"confirmed"`
}

// TimelineRow holds yearly QSO and confirmation totals for the logbook timeline.
type TimelineRow struct {
	Year      int `json:"year"`
	QSOs      int `json:"qsos"`
	Confirmed int `json:"confirmed"`
}

// StatsResponse is the JSON payload returned by the statistics endpoint.
type StatsResponse struct {
	Summary         StatsSummary      `json:"summary"`
	BandMode        []BandModeRow     `json:"band_mode"`
	Yearly          []YearlyStat      `json:"yearly"`
	Continents      []ContinentStat   `json:"continents"`
	TopDXCC         []DXCCStat        `json:"top_dxcc"`
	DistanceRecords []DistanceRecord  `json:"distance_records"`
	QSLByBand       []QSLBreakdownRow `json:"qsl_by_band"`
	QSLByMode       []QSLBreakdownRow `json:"qsl_by_mode"`
	Timeline        []TimelineRow     `json:"timeline"`
}

var continentNames = map[string]string{
	"NA": "North America",
	"SA": "South America",
	"EU": "Europe",
	"AF": "Africa",
	"AS": "Asia",
	"OC": "Oceania",
	"AN": "Antarctica",
}

// StatsData aggregates logbook statistics across the given logbooks, supporting
// optional drill-down filters by band, mode, and half-open time range [start, end).
func (s *Service) StatsData(ctx context.Context, logbookIDs []string, filterBand, filterMode string, start, end *time.Time) (StatsResponse, error) {
	resp := StatsResponse{
		BandMode:        make([]BandModeRow, 0),
		Yearly:          make([]YearlyStat, 0),
		Continents:      make([]ContinentStat, 0),
		TopDXCC:         make([]DXCCStat, 0),
		DistanceRecords: make([]DistanceRecord, 0),
		QSLByBand:       make([]QSLBreakdownRow, 0),
		QSLByMode:       make([]QSLBreakdownRow, 0),
		Timeline:        make([]TimelineRow, 0),
	}
	if len(logbookIDs) == 0 {
		return resp, nil
	}

	query := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("logbook_id IN ?", logbookIDs)

	if normBand := adif.NormalizeBand(filterBand); normBand != "" && normBand != "all" {
		query = query.Where("band = ?", normBand)
	}
	if fm := strings.ToUpper(strings.TrimSpace(filterMode)); fm != "" && fm != "ALL" {
		query = query.Where("UPPER(mode) = ? OR UPPER(submode) = ? OR UPPER(main_mode) = ?", fm, fm, fm)
	}
	// Half-open time range [start, end): start inclusive, end exclusive.
	if start != nil {
		query = query.Where("qso_start >= ?", start.UTC())
	}
	if end != nil {
		query = query.Where("qso_start < ?", end.UTC())
	}

	var qsos []model.QSO
	if err := query.Find(&qsos).Error; err != nil {
		return resp, fmt.Errorf("analysis: query stats QSOs: %w", err)
	}

	dxccMap := s.loadDXCCMap(ctx)

	bandModeMap := make(map[string]*BandModeRow)
	qslByBandMap := make(map[string]*QSLBreakdownRow)
	qslByModeMap := make(map[string]*QSLBreakdownRow)
	yearlyMap := make(map[int]int)
	yearlyConfirmedMap := make(map[int]int)
	continentMap := make(map[string]int)
	dxccCounts := make(map[int]*DXCCStat)
	bestDistByBand := make(map[string]DistanceRecord)
	modesSeen := make(map[string]struct{})
	gridsSeen := make(map[string]struct{})

	for _, q := range qsos {
		lotwConf := adif.IsQSLConfirmed(q.LoTWQSLRcvd)
		qrzConf := adif.IsQSLConfirmed(q.QRZQSLRcvd)
		eqslConf := adif.IsQSLConfirmed(q.EQSLQSLRcvd)
		paperConf := adif.IsQSLConfirmed(q.QSLRcvd)
		clublogConf := adif.IsQSLConfirmed(q.ClubLogQSLRcvd)
		confirmed := isConfirmed(q)

		resp.Summary.TotalQSOs++
		if confirmed {
			resp.Summary.ConfirmedQSOs++
		}

		band := adif.NormalizeBand(q.Band)
		if band == "" {
			band = "unknown"
		}
		row, ok := bandModeMap[band]
		if !ok {
			row = &BandModeRow{Band: band}
			bandModeMap[band] = row
		}
		row.Total++

		modeKey := statsModeBucket(q.Mode, q.Submode, q.MainMode)
		modesSeen[modeKey] = struct{}{}
		switch modeKey {
		case "FT8":
			row.FT8++
		case "CW":
			row.CW++
		case "SSB":
			row.SSB++
		case "FT4":
			row.FT4++
		case "FM":
			row.FM++
		case "MSK144":
			row.MSK144++
		default:
			row.Other++
		}

		qslBand, ok := qslByBandMap[band]
		if !ok {
			qslBand = &QSLBreakdownRow{Band: band}
			qslByBandMap[band] = qslBand
		}
		qslBand.Total++
		if lotwConf {
			qslBand.LoTW++
		}
		if qrzConf {
			qslBand.QRZ++
		}
		if eqslConf {
			qslBand.EQSL++
		}
		if paperConf {
			qslBand.Paper++
		}
		if clublogConf {
			qslBand.ClubLog++
		}
		if confirmed {
			qslBand.Confirmed++
		}

		qslMode, ok := qslByModeMap[modeKey]
		if !ok {
			qslMode = &QSLBreakdownRow{Mode: modeKey}
			qslByModeMap[modeKey] = qslMode
		}
		qslMode.Total++
		if lotwConf {
			qslMode.LoTW++
		}
		if qrzConf {
			qslMode.QRZ++
		}
		if eqslConf {
			qslMode.EQSL++
		}
		if paperConf {
			qslMode.Paper++
		}
		if clublogConf {
			qslMode.ClubLog++
		}
		if confirmed {
			qslMode.Confirmed++
		}

		if g4 := normalizeGrid4(q.Grid); g4 != "" {
			gridsSeen[g4] = struct{}{}
		}

		yr := q.QSOStart.UTC().Year()
		yearlyMap[yr]++
		if confirmed {
			yearlyConfirmedMap[yr]++
		}

		continent := s.resolveContinent(ctx, q, dxccMap)
		if continent != "" {
			continentMap[continent]++
		}

		if q.DXCC > 0 {
			ds, exists := dxccCounts[q.DXCC]
			if !exists {
				entityName := strings.TrimSpace(q.Country)
				if entityName == "" {
					if ent, ok := dxccMap[q.DXCC]; ok {
						entityName = ent.Name
					}
				}
				cc := strings.ToLower(strings.TrimSpace(q.CountryCode))
				if cc == "" && q.DXCC > 0 {
					cc = refdata.DXCCCountryCode(q.DXCC)
				}
				if cc == "" && s.refdata != nil {
					if ent, ok := s.refdata.LookupDXCC(ctx, q.Call, q.QSOStart); ok {
						cc = strings.ToLower(ent.CountryCode)
					}
				}
				ds = &DXCCStat{
					DXCC:        q.DXCC,
					Entity:      entityName,
					CountryCode: cc,
				}
				dxccCounts[q.DXCC] = ds
			}
			ds.QSOs++
		}

		distKm := q.DistanceKm
		if distKm == 0 && q.MyGridsquare != "" && q.Grid != "" {
			if d, ok := geo.DistanceKm(q.MyGridsquare, q.Grid); ok {
				distKm = d
			}
		}
		if distKm > 0 {
			existing, hasExisting := bestDistByBand[band]
			if !hasExisting || distKm > existing.DistanceKm {
				displayMode := strings.TrimSpace(q.Submode)
				if displayMode == "" {
					displayMode = strings.TrimSpace(q.Mode)
				}
				cc := strings.ToLower(strings.TrimSpace(q.CountryCode))
				if cc == "" && q.DXCC > 0 {
					cc = refdata.DXCCCountryCode(q.DXCC)
				}
				if cc == "" && s.refdata != nil {
					if ent, ok := s.refdata.LookupDXCC(ctx, q.Call, q.QSOStart); ok {
						cc = strings.ToLower(ent.CountryCode)
					}
				}
				country := strings.TrimSpace(q.Country)
				if country == "" && q.DXCC > 0 {
					if ent, ok := dxccMap[q.DXCC]; ok {
						country = ent.Name
					}
				}
				bestDistByBand[band] = DistanceRecord{
					Band:        band,
					Call:        q.Call,
					Country:     country,
					CountryCode: cc,
					Mode:        displayMode,
					DistanceKm:  distKm,
					QSOStart:    q.QSOStart.UTC().Format(time.RFC3339),
				}
			}
		}
	}

	resp.Summary.BandsWorked = len(bandModeMap)
	resp.Summary.ModesWorked = len(modesSeen)
	resp.Summary.DXCCWorked = len(dxccCounts)
	resp.Summary.GridsWorked = len(gridsSeen)

	for _, row := range bandModeMap {
		resp.BandMode = append(resp.BandMode, *row)
	}
	sort.Slice(resp.BandMode, func(i, j int) bool {
		ri, rj := bandRank(resp.BandMode[i].Band), bandRank(resp.BandMode[j].Band)
		if ri != rj {
			return ri < rj
		}
		return resp.BandMode[i].Band < resp.BandMode[j].Band
	})

	for year, count := range yearlyMap {
		resp.Yearly = append(resp.Yearly, YearlyStat{Year: year, QSOs: count})
		resp.Timeline = append(resp.Timeline, TimelineRow{
			Year:      year,
			QSOs:      count,
			Confirmed: yearlyConfirmedMap[year],
		})
	}
	sort.Slice(resp.Yearly, func(i, j int) bool {
		return resp.Yearly[i].Year < resp.Yearly[j].Year
	})
	sort.Slice(resp.Timeline, func(i, j int) bool {
		return resp.Timeline[i].Year < resp.Timeline[j].Year
	})

	for _, row := range qslByBandMap {
		resp.QSLByBand = append(resp.QSLByBand, *row)
	}
	sort.Slice(resp.QSLByBand, func(i, j int) bool {
		ri, rj := bandRank(resp.QSLByBand[i].Band), bandRank(resp.QSLByBand[j].Band)
		if ri != rj {
			return ri < rj
		}
		return resp.QSLByBand[i].Band < resp.QSLByBand[j].Band
	})

	for _, row := range qslByModeMap {
		resp.QSLByMode = append(resp.QSLByMode, *row)
	}
	sort.Slice(resp.QSLByMode, func(i, j int) bool {
		if resp.QSLByMode[i].Total != resp.QSLByMode[j].Total {
			return resp.QSLByMode[i].Total > resp.QSLByMode[j].Total
		}
		return resp.QSLByMode[i].Mode < resp.QSLByMode[j].Mode
	})

	for code, count := range continentMap {
		name := continentNames[code]
		if name == "" {
			name = code
		}
		resp.Continents = append(resp.Continents, ContinentStat{
			Continent: code,
			Name:      name,
			QSOs:      count,
		})
	}
	sort.Slice(resp.Continents, func(i, j int) bool {
		if resp.Continents[i].QSOs != resp.Continents[j].QSOs {
			return resp.Continents[i].QSOs > resp.Continents[j].QSOs
		}
		return resp.Continents[i].Continent < resp.Continents[j].Continent
	})

	for _, ds := range dxccCounts {
		resp.TopDXCC = append(resp.TopDXCC, *ds)
	}
	sort.Slice(resp.TopDXCC, func(i, j int) bool {
		if resp.TopDXCC[i].QSOs != resp.TopDXCC[j].QSOs {
			return resp.TopDXCC[i].QSOs > resp.TopDXCC[j].QSOs
		}
		return resp.TopDXCC[i].DXCC < resp.TopDXCC[j].DXCC
	})
	if len(resp.TopDXCC) > 15 {
		resp.TopDXCC = resp.TopDXCC[:15]
	}

	for _, rec := range bestDistByBand {
		resp.DistanceRecords = append(resp.DistanceRecords, rec)
	}
	sort.Slice(resp.DistanceRecords, func(i, j int) bool {
		if resp.DistanceRecords[i].DistanceKm != resp.DistanceRecords[j].DistanceKm {
			return resp.DistanceRecords[i].DistanceKm > resp.DistanceRecords[j].DistanceKm
		}
		return bandRank(resp.DistanceRecords[i].Band) < bandRank(resp.DistanceRecords[j].Band)
	})

	return resp, nil
}

func statsModeBucket(mode, submode, mainMode string) string {
	for _, candidate := range []string{submode, mode, mainMode} {
		switch strings.ToUpper(strings.TrimSpace(candidate)) {
		case "FT8":
			return "FT8"
		case "FT4":
			return "FT4"
		case "MSK144":
			return "MSK144"
		case "CW":
			return "CW"
		case "SSB", "USB", "LSB":
			return "SSB"
		case "FM":
			return "FM"
		}
	}
	if m := strings.ToUpper(strings.TrimSpace(mode)); m != "" {
		return m
	}
	return "OTHER"
}

func (s *Service) resolveContinent(ctx context.Context, q model.QSO, dxccMap map[int]model.DXCCEntity) string {
	if q.DXCC > 0 {
		if ent, ok := dxccMap[q.DXCC]; ok {
			if c := strings.ToUpper(strings.TrimSpace(ent.Continent)); c != "" {
				return c
			}
		}
	}
	if s.refdata != nil {
		if ent, ok := s.refdata.LookupDXCC(ctx, q.Call, q.QSOStart); ok {
			if c := strings.ToUpper(strings.TrimSpace(ent.Continent)); c != "" {
				return c
			}
		}
	}
	return ""
}
