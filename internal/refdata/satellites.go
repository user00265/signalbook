package refdata

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	gabbi "github.com/user00265/go-gabbi"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/store/model"
)

const (
	lotwConfigVersionURL = "https://lotw.arrl.org/lotw/config_xml_version"
	lotwConfigURL        = "https://lotw.arrl.org/lotw/config.tq6"
	lotwNoradURL          = "https://www.df2et.de/cqrlog/lotw_norad.csv"
	amsatDailyTLEURL      = "https://www.amsat.org/tle/dailytle.txt"
	celestrakAmateurURL   = "https://celestrak.org/NORAD/elements/gp.php?GROUP=amateur&FORMAT=JSON"
	satnogsTransmitterURL = "https://db.satnogs.org/api/transmitters/?format=json&status=active"

	lotwConfigFeedKey = "lotw_config"
)

// SyncLoTWConfig checks LoTW's config version, downloads and validates config.tq6 via go-gabbi,
// upserts LoTW satellites, and caches the decompressed config XML in feed_caches.
func (s *Service) SyncLoTWConfig(ctx context.Context) (string, error) {
	verRaw, err := s.fetchBytes(ctx, lotwConfigVersionURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch LoTW config version: %w", err)
	}
	remoteMajor, remoteMinor, err := parseLoTWConfigVersion(string(verRaw))
	if err != nil {
		return "", fmt.Errorf("refdata: parse LoTW config version: %w", err)
	}

	if cached, cacheErr := s.GetFeedCache(ctx, lotwConfigFeedKey); cacheErr == nil && cached.Payload != "" {
		if prevCfg, parseErr := gabbi.ParseConfig(strings.NewReader(cached.Payload)); parseErr == nil {
			curMajor, curMinor := prevCfg.Version()
			if curMajor > remoteMajor || (curMajor == remoteMajor && curMinor >= remoteMinor) {
				var lotwCount int64
				if err := s.db.WithContext(ctx).Model(&model.Satellite{}).Where("lo_tw = ?", true).Count(&lotwCount).Error; err == nil && lotwCount > 0 {
					if s.logger != nil {
						s.logger.InfoContext(ctx, "LoTW config already current", "major", curMajor, "minor", curMinor)
					}
					return fmt.Sprintf("LoTW config unchanged at version %d.%d (%d satellites)", curMajor, curMinor, lotwCount), nil
				}
			}
		}
	}

	raw, err := s.fetchBytes(ctx, lotwConfigURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch LoTW config.tq6: %w", err)
	}

	// Validate before replacing any stored state so a corrupt download never clobbers the prior config.
	parsedCfg, err := gabbi.ParseConfig(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("refdata: parse LoTW config.tq6: %w", err)
	}
	major, minor := parsedCfg.Version()

	xmlBytes, err := gunzipIfNeeded(raw)
	if err != nil {
		return "", fmt.Errorf("refdata: decompress LoTW config.tq6: %w", err)
	}

	sats, err := extractLoTWSatellites(xmlBytes, time.Now().UTC())
	if err != nil {
		return "", fmt.Errorf("refdata: extract LoTW satellites: %w", err)
	}

	now := time.Now().UTC()
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(sats) > 0 {
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "name"}},
				DoUpdates: clause.AssignmentColumns([]string{
					"display_name",
					"lo_tw",
					"updated_at",
				}),
			}).CreateInBatches(sats, directoryBatchSize).Error; err != nil {
				return fmt.Errorf("upsert satellites: %w", err)
			}
		}

		cacheRow := model.FeedCache{
			FeedKey:   lotwConfigFeedKey,
			Payload:   string(xmlBytes),
			FetchedAt: now,
			Stale:     false,
			LastError: "",
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "feed_key"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"payload",
				"fetched_at",
				"stale",
				"last_error",
			}),
		}).Create(&cacheRow).Error; err != nil {
			return fmt.Errorf("cache lotw_config: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("refdata: save LoTW config: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced LoTW config", "major", major, "minor", minor, "satellites", len(sats))
	}
	return fmt.Sprintf("synced LoTW config %d.%d (%d satellites)", major, minor, len(sats)), nil
}

// SyncNORAD fetches the DF2ET LoTW-to-NORAD CSV and updates satellites.norad_id.
func (s *Service) SyncNORAD(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, lotwNoradURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch NORAD mapping: %w", err)
	}

	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	type noradPair struct {
		name    string
		noradID int
	}
	var pairs []noradPair

	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("refdata: parse NORAD CSV: %w", err)
		}
		name := csvCol(row, 0)
		idStr := csvCol(row, 1)
		if name == "" || idStr == "" {
			continue
		}
		noradID, convErr := strconv.Atoi(idStr)
		if convErr != nil || noradID <= 0 {
			continue
		}
		pairs = append(pairs, noradPair{name: name, noradID: noradID})
	}

	if len(pairs) == 0 {
		return "", errors.New("refdata: NORAD CSV contained no valid mappings")
	}

	now := time.Now().UTC()
	var updated int64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, p := range pairs {
			res := tx.Model(&model.Satellite{}).
				Where("name = ?", p.name).
				Updates(map[string]any{
					"norad_id":   p.noradID,
					"updated_at": now,
				})
			if res.Error != nil {
				return res.Error
			}
			updated += res.RowsAffected
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("refdata: update NORAD IDs: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced NORAD mappings", "parsed", len(pairs), "updated", updated)
	}
	return fmt.Sprintf("updated %d satellite NORAD IDs (%d mappings parsed)", updated, len(pairs)), nil
}

type tleEntry struct {
	noradID int
	line1   string
	line2   string
}

// SyncTLEs fetches AMSAT 3-line TLE sets and gap-fills remaining satellites from CelesTrak OMM JSON.
func (s *Service) SyncTLEs(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, amsatDailyTLEURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch AMSAT TLEs: %w", err)
	}
	if len(raw) < 140 {
		return "", errors.New("refdata: AMSAT TLE response too short")
	}

	entries := parseAMSATTLEs(raw)
	if len(entries) == 0 {
		return "", errors.New("refdata: AMSAT TLE response contained no valid TLE sets")
	}

	now := time.Now().UTC()
	var amsatUpdated int64

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Clear stale orbital elements so re-entered satellites drop out of pass predictions.
		if err := tx.Model(&model.Satellite{}).
			Where("name <> ''").
			Updates(map[string]any{
				"tle_line1":      "",
				"tle_line2":      "",
				"omm_json":       "",
				"tle_updated_at": nil,
			}).Error; err != nil {
			return fmt.Errorf("clear stale TLEs: %w", err)
		}

		for _, e := range entries {
			res := tx.Model(&model.Satellite{}).
				Where("norad_id = ?", e.noradID).
				Updates(map[string]any{
					"tle_line1":      truncateRunes(e.line1, 128),
					"tle_line2":      truncateRunes(e.line2, 128),
					"tle_updated_at": &now,
					"updated_at":     now,
				})
			if res.Error != nil {
				return fmt.Errorf("update AMSAT TLE for NORAD %d: %w", e.noradID, res.Error)
			}
			amsatUpdated += res.RowsAffected
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("refdata: apply AMSAT TLEs: %w", err)
	}

	ommUpdated := s.gapFillCelestrakOMM(ctx, now)
	txUpdated := s.syncSatNOGSTransponders(ctx, now)

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced satellite TLEs", "amsat_updated", amsatUpdated, "omm_updated", ommUpdated, "transponders_updated", txUpdated)
	}
	return fmt.Sprintf("synced TLEs: %d AMSAT, %d CelesTrak OMM, %d transponders", amsatUpdated, ommUpdated, txUpdated), nil
}

type satnogsTransmitter struct {
	NoradCatID   int    `json:"norad_cat_id"`
	Description  string `json:"description"`
	Type         string `json:"type"`
	Mode         string `json:"mode"`
	Service      string `json:"service"`
	UplinkLow    *int64 `json:"uplink_low"`
	UplinkHigh   *int64 `json:"uplink_high"`
	DownlinkLow  *int64 `json:"downlink_low"`
	DownlinkHigh *int64 `json:"downlink_high"`
	Alive        bool   `json:"alive"`
	Status       string `json:"status"`
}

// NeedsTransponderBackfill reports whether satellites already have TLEs and NORAD IDs
// loaded but no transponder uplink/downlink frequencies populated yet (e.g. after upgrading).
func (s *Service) NeedsTransponderBackfill(ctx context.Context) bool {
	if s.db == nil {
		return false
	}
	var withTLE int64
	if err := s.db.WithContext(ctx).
		Model(&model.Satellite{}).
		Where("norad_id > 0 AND tle_line1 <> ''").
		Count(&withTLE).Error; err != nil || withTLE == 0 {
		return false
	}
	var withFreq int64
	if err := s.db.WithContext(ctx).
		Model(&model.Satellite{}).
		Where("uplink_hz > 0 OR downlink_hz > 0").
		Count(&withFreq).Error; err != nil {
		return false
	}
	return withFreq == 0
}

func (s *Service) syncSatNOGSTransponders(ctx context.Context, now time.Time) int64 {
	raw, err := s.fetchBytes(ctx, satnogsTransmitterURL)
	if err != nil {
		if s.logger != nil {
			s.logger.WarnContext(ctx, "SatNOGS transmitters fetch failed", "error", err)
		}
		return 0
	}

	var items []satnogsTransmitter
	if err := json.Unmarshal(raw, &items); err != nil {
		if s.logger != nil {
			s.logger.WarnContext(ctx, "SatNOGS transmitters JSON decode failed", "error", err)
		}
		return 0
	}

	type bestTx struct {
		score      int
		mode       string
		uplinkHz   int64
		downlinkHz int64
	}
	bestByNorad := make(map[int]bestTx)

	for _, it := range items {
		if it.NoradCatID <= 0 || !it.Alive || !strings.EqualFold(it.Status, "active") {
			continue
		}
		upHz := centerHz(it.UplinkLow, it.UplinkHigh)
		downHz := centerHz(it.DownlinkLow, it.DownlinkHigh)
		if upHz <= 0 && downHz <= 0 {
			continue
		}
		score := scoreSatNOGSTransmitter(it, upHz, downHz)
		if prev, exists := bestByNorad[it.NoradCatID]; exists && prev.score >= score {
			continue
		}
		bestByNorad[it.NoradCatID] = bestTx{
			score:      score,
			mode:       formatSatNOGSMode(upHz, downHz, it.Mode, it.Type),
			uplinkHz:   upHz,
			downlinkHz: downHz,
		}
	}

	if len(bestByNorad) == 0 {
		return 0
	}

	var updated int64
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for noradID, info := range bestByNorad {
			res := tx.Model(&model.Satellite{}).
				Where("norad_id = ?", noradID).
				Updates(map[string]any{
					"mode":        truncateRunes(info.mode, 64),
					"uplink_hz":   info.uplinkHz,
					"downlink_hz": info.downlinkHz,
					"updated_at":  now,
				})
			if res.Error != nil {
				return res.Error
			}
			updated += res.RowsAffected
		}
		return nil
	})
	if err != nil {
		if s.logger != nil {
			s.logger.WarnContext(ctx, "SatNOGS transponder DB update failed", "error", err)
		}
		return 0
	}
	return updated
}

func centerHz(low, high *int64) int64 {
	var lo, hi int64
	if low != nil && *low > 0 {
		lo = *low
	}
	if high != nil && *high > 0 {
		hi = *high
	}
	if lo > 0 && hi > lo {
		return lo + (hi-lo)/2
	}
	if lo > 0 {
		return lo
	}
	return hi
}

func scoreSatNOGSTransmitter(it satnogsTransmitter, upHz, downHz int64) int {
	score := 0
	txType := strings.ToLower(strings.TrimSpace(it.Type))
	mode := strings.ToUpper(strings.TrimSpace(it.Mode))
	desc := strings.ToLower(strings.TrimSpace(it.Description))

	if upHz > 0 && downHz > 0 {
		score += 100
	} else if downHz > 0 {
		score += 10
	}
	if strings.EqualFold(strings.TrimSpace(it.Service), "Amateur") {
		score += 15
	}
	if satBandLetter(upHz) != "" || satBandLetter(downHz) != "" {
		score += 20
	}
	switch txType {
	case "transponder":
		score += 40
	case "transceiver":
		score += 30
	}
	switch mode {
	case "FM", "FMN":
		score += 25
	case "USB", "LSB", "SSB", "CW":
		score += 20
	case "AFSK", "FSK", "GMSK", "BPSK":
		score += 10
	}
	if strings.Contains(desc, "beacon") || strings.Contains(desc, "tlm") || strings.Contains(desc, "telemetry") {
		score -= 20
	}
	return score
}

func formatSatNOGSMode(upHz, downHz int64, rawMode, rawType string) string {
	upBand := satBandLetter(upHz)
	downBand := satBandLetter(downHz)
	bandPair := ""
	switch {
	case upBand != "" && downBand != "":
		bandPair = upBand + "/" + downBand
	case downBand != "":
		bandPair = downBand
	case upBand != "":
		bandPair = upBand
	}

	mode := strings.ToUpper(strings.TrimSpace(rawMode))
	switch mode {
	case "FMN":
		mode = "FM"
	case "USB", "LSB", "SSB":
		if strings.EqualFold(strings.TrimSpace(rawType), "transponder") {
			mode = "Linear"
		}
	case "AFSK", "GMSK", "FSK", "BPSK":
		mode = "PKT"
	}

	switch {
	case bandPair != "" && mode != "":
		return bandPair + " " + mode
	case bandPair != "":
		return bandPair
	case mode != "":
		return mode
	default:
		return "LEO"
	}
}

func satBandLetter(hz int64) string {
	switch {
	case hz >= 21000000 && hz < 22000000:
		return "H"
	case hz >= 28000000 && hz < 30000000:
		return "A"
	case hz >= 144000000 && hz < 148000000:
		return "V"
	case hz >= 420000000 && hz < 450000000:
		return "U"
	case hz >= 1240000000 && hz < 1300000000:
		return "L"
	case hz >= 2300000000 && hz < 2450000000:
		return "S"
	case hz >= 5650000000 && hz < 5925000000:
		return "C"
	case hz >= 10000000000 && hz < 10500000000:
		return "X"
	default:
		return ""
	}
}

func (s *Service) gapFillCelestrakOMM(ctx context.Context, now time.Time) int64 {
	raw, err := s.fetchBytes(ctx, celestrakAmateurURL)
	if err != nil {
		if s.logger != nil {
			s.logger.WarnContext(ctx, "CelesTrak OMM fetch failed", "error", err)
		}
		return 0
	}

	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		if s.logger != nil {
			s.logger.WarnContext(ctx, "CelesTrak OMM JSON decode failed", "error", err)
		}
		return 0
	}

	type ommHeader struct {
		NoradCatID int `json:"NORAD_CAT_ID"`
	}

	var updated int64
	for _, item := range items {
		var hdr ommHeader
		if err := json.Unmarshal(item, &hdr); err != nil || hdr.NoradCatID <= 0 {
			continue
		}
		res := s.db.WithContext(ctx).Model(&model.Satellite{}).
			Where("norad_id = ? AND tle_updated_at IS NULL", hdr.NoradCatID).
			Updates(map[string]any{
				"omm_json":       string(bytes.TrimSpace(item)),
				"tle_updated_at": &now,
				"updated_at":     now,
			})
		if res.Error != nil {
			if s.logger != nil {
				s.logger.WarnContext(ctx, "CelesTrak OMM update failed", "norad_id", hdr.NoradCatID, "error", res.Error)
			}
			continue
		}
		updated += res.RowsAffected
	}
	return updated
}

func parseLoTWConfigVersion(body string) (major, minor int, err error) {
	line := strings.TrimSpace(body)
	idx := strings.Index(strings.ToLower(line), "version")
	if idx < 0 {
		return 0, 0, fmt.Errorf("unexpected version line %q", line)
	}
	verPart := strings.TrimSpace(line[idx+len("version"):])
	fields := strings.Fields(verPart)
	if len(fields) == 0 {
		return 0, 0, fmt.Errorf("missing version number in %q", line)
	}
	majStr, minStr, ok := strings.Cut(fields[0], ".")
	if !ok {
		return 0, 0, fmt.Errorf("invalid version %q", fields[0])
	}
	major, err = strconv.Atoi(majStr)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid major version %q: %w", majStr, err)
	}
	minor, err = strconv.Atoi(minStr)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid minor version %q: %w", minStr, err)
	}
	return major, minor, nil
}

func extractLoTWSatellites(xmlBytes []byte, now time.Time) ([]model.Satellite, error) {
	type xmlSat struct {
		Name        string `xml:"name,attr"`
		DisplayName string `xml:",chardata"`
	}
	type xmlSatellites struct {
		Satellites []xmlSat `xml:"satellite"`
	}

	d := xml.NewDecoder(bytes.NewReader(xmlBytes))
	var section *xmlSatellites

	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local == "satellites" {
			var s xmlSatellites
			if err := d.DecodeElement(&s, &start); err != nil {
				return nil, err
			}
			section = &s
			break
		}
	}

	if section == nil {
		return nil, errors.New("no satellites section in LoTW config XML")
	}

	byName := make(map[string]model.Satellite, len(section.Satellites))
	order := make([]string, 0, len(section.Satellites))
	for _, sat := range section.Satellites {
		name := truncateRunes(strings.TrimSpace(sat.Name), 64)
		if name == "" {
			continue
		}
		row := model.Satellite{
			Name:        name,
			DisplayName: truncateRunes(strings.TrimSpace(sat.DisplayName), 128),
			LoTW:        true,
			UpdatedAt:   now,
		}
		if _, exists := byName[name]; !exists {
			order = append(order, name)
		}
		byName[name] = row
	}

	out := make([]model.Satellite, 0, len(order))
	for _, name := range order {
		out = append(out, byName[name])
	}
	return out, nil
}

func parseAMSATTLEs(raw []byte) []tleEntry {
	normalized := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var out []tleEntry
	for i := 0; i+2 < len(lines); {
		l1 := strings.TrimSpace(lines[i+1])
		l2 := strings.TrimSpace(lines[i+2])
		if strings.HasPrefix(l1, "1 ") && strings.HasPrefix(l2, "2 ") && len(l1) >= 7 {
			idStr := strings.TrimSpace(l1[2:7])
			if noradID, err := strconv.Atoi(idStr); err == nil && noradID > 0 {
				out = append(out, tleEntry{
					noradID: noradID,
					line1:   l1,
					line2:   l2,
				})
			}
			i += 3
			continue
		}
		i++
	}
	return out
}
