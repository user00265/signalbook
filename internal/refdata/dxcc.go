package refdata

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/buildkeys"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/store/model"
)

// DXCCResult holds DXCC entity metadata resolved from synced ClubLog cty.xml tables.
type DXCCResult struct {
	ADIF        int
	Name        string
	CountryCode string
	Continent   string
	CQZone      int
	ITUZone     int
	Lat         float64
	Lon         float64
	MultiZone   bool
}

// multiZoneDXCCEntities lists DXCC entities spanning multiple CQ or ITU zones.
// Entity-level default zones must not be stamped onto stations in these entities.
var multiZoneDXCCEntities = map[int]bool{
	1:   true, // Canada
	13:  true, // Antarctica
	15:  true, // Asiatic Russia
	54:  true, // European Russia
	100: true, // Argentina
	108: true, // Brazil
	112: true, // Chile
	130: true, // Kazakhstan
	150: true, // Australia
	237: true, // Greenland
	291: true, // United States
	318: true, // China
	327: true, // Indonesia
}

// LookupDXCC resolves a callsign to its DXCC entity using the synced ClubLog cty.xml
// tables (dxcc_exceptions with date ranges, then longest-prefix match in dxcc_prefixes
// joined with dxcc_entities). Returns false when DXCC reference data is not synced or
// no match exists; never falls back to static hardcoded tables.
func (s *Service) LookupDXCC(ctx context.Context, rawCall string, qsoDate time.Time) (DXCCResult, bool) {
	parsed := callsign.ParseCallsign(rawCall)
	if parsed.Base == "" {
		return DXCCResult{}, false
	}
	if parsed.Portable == "MM" {
		return DXCCResult{ADIF: 0, Name: "Maritime Mobile"}, true
	}
	if parsed.Portable == "AM" {
		return DXCCResult{ADIF: 0, Name: "Aeronautical Mobile"}, true
	}
	if s == nil || s.db == nil {
		return DXCCResult{}, false
	}

	lookupTime := qsoDate.UTC()
	if qsoDate.IsZero() {
		lookupTime = time.Now().UTC()
	}

	// 1. Check dxcc_exceptions (exact callsign override with date range).
	excCandidates := []string{parsed.Normalized}
	if parsed.Base != parsed.Normalized && !parsed.HasLocationModifier() {
		excCandidates = append(excCandidates, parsed.Base)
	}
	var exceptions []model.DXCCException
	if err := s.db.WithContext(ctx).
		Where("call IN ? AND (start_date IS NULL OR start_date <= ?) AND (end_date IS NULL OR end_date >= ?)", excCandidates, lookupTime, lookupTime).
		Find(&exceptions).Error; err == nil && len(exceptions) > 0 {
		best := pickBestException(exceptions, parsed.Normalized)
		if res, ok := s.assembleDXCCResult(ctx, best.ADIF, best.Entity, best.Continent, best.CQZone, best.Lat, best.Lon, true); ok {
			return res, true
		}
	}

	// 2. Longest-prefix match in dxcc_prefixes.
	targets := dxccPrefixTargets(parsed)
	candidateSet := make(map[string]struct{}, 16)
	candidates := make([]string, 0, 16)
	for _, target := range targets {
		for n := len(target); n >= 1; n-- {
			p := target[:n]
			if _, seen := candidateSet[p]; !seen {
				candidateSet[p] = struct{}{}
				candidates = append(candidates, p)
			}
		}
	}
	if len(candidates) == 0 {
		return DXCCResult{}, false
	}

	var prefixes []model.DXCCPrefix
	if err := s.db.WithContext(ctx).
		Where("call IN ? AND (start_date IS NULL OR start_date <= ?) AND (end_date IS NULL OR end_date >= ?)", candidates, lookupTime, lookupTime).
		Find(&prefixes).Error; err != nil || len(prefixes) == 0 {
		return DXCCResult{}, false
	}

	bestPrefix := pickBestPrefix(prefixes, targets)
	return s.assembleDXCCResult(ctx, bestPrefix.ADIF, bestPrefix.Entity, bestPrefix.Continent, bestPrefix.CQZone, bestPrefix.Lat, bestPrefix.Lon, false)
}

func dxccPrefixTargets(parsed callsign.ParsedCallsign) []string {
	if parsed.PrefixOverride != "" {
		return []string{parsed.PrefixOverride}
	}
	if len(parsed.Modifier) == 1 && parsed.Modifier[0] >= '0' && parsed.Modifier[0] <= '9' {
		if replaced := replaceCallAreaDigit(parsed.Base, parsed.Modifier[0]); replaced != "" && replaced != parsed.Base {
			return []string{replaced, parsed.Base}
		}
	}
	return []string{parsed.Base}
}

func replaceCallAreaDigit(base string, digit byte) string {
	for i := 0; i < len(base); i++ {
		if base[i] >= '0' && base[i] <= '9' {
			// Skip leading digit of prefixes like 2E0ABC or 3DA0AB.
			if i == 0 {
				continue
			}
			return base[:i] + string(digit) + base[i+1:]
		}
	}
	return ""
}

func pickBestException(rows []model.DXCCException, exactCall string) model.DXCCException {
	best := rows[0]
	for _, r := range rows[1:] {
		bestExact := best.Call == exactCall
		curExact := r.Call == exactCall
		if curExact && !bestExact {
			best = r
			continue
		}
		if curExact == bestExact && r.StartDate != nil && (best.StartDate == nil || r.StartDate.After(*best.StartDate)) {
			best = r
		}
	}
	return best
}

func pickBestPrefix(rows []model.DXCCPrefix, targets []string) model.DXCCPrefix {
	byCall := make(map[string]model.DXCCPrefix, len(rows))
	for _, r := range rows {
		prev, exists := byCall[r.Call]
		if !exists {
			byCall[r.Call] = r
			continue
		}
		if r.StartDate != nil && (prev.StartDate == nil || r.StartDate.After(*prev.StartDate)) {
			byCall[r.Call] = r
		}
	}
	for _, target := range targets {
		for n := len(target); n >= 1; n-- {
			if match, ok := byCall[target[:n]]; ok {
				return match
			}
		}
	}
	return rows[0]
}

func (s *Service) assembleDXCCResult(
	ctx context.Context,
	adif int,
	matchName string,
	matchContinent string,
	matchCQZone int,
	matchLat float64,
	matchLon float64,
	fromException bool,
) (DXCCResult, bool) {
	if adif <= 0 {
		return DXCCResult{}, false
	}

	var ent model.DXCCEntity
	if err := s.db.WithContext(ctx).Where("adif = ?", adif).First(&ent).Error; err != nil {
		return DXCCResult{}, false
	}

	name := strings.TrimSpace(ent.Name)
	if name == "" {
		name = strings.TrimSpace(matchName)
	}
	continent := strings.TrimSpace(matchContinent)
	if continent == "" {
		continent = strings.TrimSpace(ent.Continent)
	}
	lat, lon := matchLat, matchLon
	if lat == 0 && lon == 0 {
		lat, lon = ent.Lat, ent.Lon
	}

	multiZone := multiZoneDXCCEntities[ent.ADIF]
	var cqZone, ituZone int
	if !multiZone {
		cqZone = matchCQZone
		if cqZone <= 0 {
			cqZone = ent.CQZone
		}
		ituZone = ent.ITUZone
	} else {
		// For multi-zone entities, only keep an explicit exception zone or a
		// prefix zone that differs from the entity-level default. Never stamp
		// entity-level defaults (such as US East Coast CQ 5 / ITU 8).
		if fromException && matchCQZone > 0 {
			cqZone = matchCQZone
		} else if !fromException && matchCQZone > 0 && matchCQZone != ent.CQZone {
			cqZone = matchCQZone
		}
	}

	return DXCCResult{
		ADIF:        ent.ADIF,
		Name:        FormatDXCCEntityName(name),
		CountryCode: DXCCCountryCode(ent.ADIF),
		Continent:   continent,
		CQZone:      cqZone,
		ITUZone:     ituZone,
		Lat:         lat,
		Lon:         lon,
		MultiZone:   multiZone,
	}, true
}

// LookupDXCCByADIF returns the canonical synced DXCC entity for an ADIF entity
// code, formatted in Wavelog's title-case convention (preserving ADIF/ARRL "&"
// spelling such as "Trinidad & Tobago"). Returns false when dxcc_entities has
// not been synced or the code is not found.
func (s *Service) LookupDXCCByADIF(ctx context.Context, adif int) (DXCCResult, bool) {
	if s == nil || s.db == nil || adif <= 0 {
		return DXCCResult{}, false
	}
	var ent model.DXCCEntity
	if err := s.db.WithContext(ctx).Where("adif = ?", adif).First(&ent).Error; err != nil {
		return DXCCResult{}, false
	}
	return DXCCResult{
		ADIF:        ent.ADIF,
		Name:        FormatDXCCEntityName(ent.Name),
		CountryCode: DXCCCountryCode(ent.ADIF),
		Continent:   strings.TrimSpace(ent.Continent),
		CQZone:      ent.CQZone,
		ITUZone:     ent.ITUZone,
		Lat:         ent.Lat,
		Lon:         ent.Lon,
		MultiZone:   multiZoneDXCCEntities[ent.ADIF],
	}, true
}

// FormatDXCCEntityName formats an ALL-CAPS ClubLog/ADIF DXCC entity name into
// Wavelog's title-case style (matching PHP ucwords(strtolower($name), "- (/")).
func FormatDXCCEntityName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(lower))
	capNext := true
	for _, r := range lower {
		if capNext && r >= 'a' && r <= 'z' {
			b.WriteRune(r - 'a' + 'A')
			capNext = false
			continue
		}
		b.WriteRune(r)
		capNext = r == ' ' || r == '-' || r == '(' || r == '/'
	}
	return b.String()
}

const (
	clubLogCTYBaseURL  = "https://cdn.clublog.org/cty.php?api="
	wavelogCTYFallback = "https://github.com/wavelog/dxcc_data/raw/refs/heads/master/cty.xml.gz"
	dxccBatchSize      = 500
)

type clubLogXML struct {
	Entities   []clubLogEntity    `xml:"entities>entity"`
	Exceptions []clubLogException `xml:"exceptions>exception"`
	Prefixes   []clubLogPrefix    `xml:"prefixes>prefix"`
}

type clubLogEntity struct {
	ADIF      string `xml:"adif"`
	Name      string `xml:"name"`
	Prefix    string `xml:"prefix"`
	Continent string `xml:"cont"`
	CQZone    string `xml:"cqz"`
	ITUZone   string `xml:"ituz"`
	Lat       string `xml:"lat"`
	Lon       string `xml:"long"`
	Start     string `xml:"start"`
	End       string `xml:"end"`
}

type clubLogPrefix struct {
	Record    string `xml:"record,attr"`
	Call      string `xml:"call"`
	Entity    string `xml:"entity"`
	ADIF      string `xml:"adif"`
	CQZone    string `xml:"cqz"`
	Continent string `xml:"cont"`
	Lat       string `xml:"lat"`
	Lon       string `xml:"long"`
	Start     string `xml:"start"`
	End       string `xml:"end"`
}

type clubLogException struct {
	Record    string `xml:"record,attr"`
	Call      string `xml:"call"`
	Entity    string `xml:"entity"`
	ADIF      string `xml:"adif"`
	CQZone    string `xml:"cqz"`
	Continent string `xml:"cont"`
	Lat       string `xml:"lat"`
	Lon       string `xml:"long"`
	Start     string `xml:"start"`
	End       string `xml:"end"`
}

// SyncDXCC fetches ClubLog cty.xml (or the Wavelog fallback mirror when no API key is set)
// and replaces dxcc_entities, dxcc_prefixes, and dxcc_exceptions in a single transaction.
func (s *Service) SyncDXCC(ctx context.Context) (string, error) {
	var (
		raw    []byte
		source string
		err    error
	)

	if key := buildkeys.Resolve(s.cfg.ClubLogAPIKey, buildkeys.ClubLogAPIKey); key != "" {
		clubLogURL := clubLogCTYBaseURL + url.QueryEscape(key)
		raw, err = s.fetchBytes(ctx, clubLogURL)
		if err == nil {
			source = "clublog"
		} else {
			s.logger.WarnContext(ctx, "clublog cty fetch failed, falling back to mirror", "err", err)
		}
	}

	if len(raw) == 0 {
		raw, err = s.fetchBytes(ctx, wavelogCTYFallback)
		if err != nil {
			return "", fmt.Errorf("fetch dxcc fallback: %w", err)
		}
		source = "wavelog-mirror"
	}

	xmlBytes, err := gunzipIfNeeded(raw)
	if err != nil {
		return "", fmt.Errorf("decompress dxcc xml: %w", err)
	}

	var parsed clubLogXML
	if err := xml.Unmarshal(xmlBytes, &parsed); err != nil {
		return "", fmt.Errorf("parse dxcc xml: %w", err)
	}

	entities := buildDXCCEntities(parsed.Entities)
	prefixes := buildDXCCPrefixes(parsed.Prefixes)
	exceptions := buildDXCCExceptions(parsed.Exceptions)

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.DXCCEntity{}).Error; err != nil {
			return fmt.Errorf("clear dxcc_entities: %w", err)
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.DXCCPrefix{}).Error; err != nil {
			return fmt.Errorf("clear dxcc_prefixes: %w", err)
		}
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.DXCCException{}).Error; err != nil {
			return fmt.Errorf("clear dxcc_exceptions: %w", err)
		}

		if len(entities) > 0 {
			if err := tx.CreateInBatches(entities, dxccBatchSize).Error; err != nil {
				return fmt.Errorf("insert dxcc_entities: %w", err)
			}
		}
		if len(prefixes) > 0 {
			if err := tx.CreateInBatches(prefixes, dxccBatchSize).Error; err != nil {
				return fmt.Errorf("insert dxcc_prefixes: %w", err)
			}
		}
		if len(exceptions) > 0 {
			if err := tx.CreateInBatches(exceptions, dxccBatchSize).Error; err != nil {
				return fmt.Errorf("insert dxcc_exceptions: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	summary := fmt.Sprintf("synced %d entities, %d prefixes, %d exceptions from %s", len(entities), len(prefixes), len(exceptions), source)
	s.logger.InfoContext(
		ctx,
		"synced dxcc reference data",
		"source", source,
		"entities", len(entities),
		"prefixes", len(prefixes),
		"exceptions", len(exceptions),
	)
	return summary, nil
}

func buildDXCCEntities(raw []clubLogEntity) []model.DXCCEntity {
	seen := make(map[int]struct{}, len(raw))
	out := make([]model.DXCCEntity, 0, len(raw))
	for _, item := range raw {
		adif := parseIntDefault(item.ADIF)
		if adif <= 0 {
			continue
		}
		if _, dup := seen[adif]; dup {
			continue
		}
		seen[adif] = struct{}{}
		out = append(out, model.DXCCEntity{
			ADIF:      adif,
			Name:      truncateString(strings.TrimSpace(item.Name), 128),
			Prefix:    truncateString(strings.ToUpper(strings.TrimSpace(item.Prefix)), 32),
			Continent: truncateString(strings.ToUpper(strings.TrimSpace(item.Continent)), 8),
			CQZone:    parseIntDefault(item.CQZone),
			ITUZone:   parseIntDefault(item.ITUZone),
			Lat:       parseFloatDefault(item.Lat),
			Lon:       parseFloatDefault(item.Lon),
			StartDate: ParseFlexibleTime(item.Start),
			EndDate:   ParseFlexibleTime(item.End),
		})
	}
	return out
}

func buildDXCCPrefixes(raw []clubLogPrefix) []model.DXCCPrefix {
	seen := make(map[int]struct{}, len(raw))
	out := make([]model.DXCCPrefix, 0, len(raw))
	nextID := 1
	for _, item := range raw {
		call := strings.ToUpper(strings.TrimSpace(item.Call))
		adif := parseIntDefault(item.ADIF)
		if call == "" || adif <= 0 {
			continue
		}
		recID := parseIntDefault(item.Record)
		if recID <= 0 {
			for {
				if _, exists := seen[nextID]; !exists {
					recID = nextID
					nextID++
					break
				}
				nextID++
			}
		}
		if _, dup := seen[recID]; dup {
			continue
		}
		seen[recID] = struct{}{}
		out = append(out, model.DXCCPrefix{
			RecordID:  recID,
			Call:      truncateString(call, 32),
			Entity:    truncateString(strings.TrimSpace(item.Entity), 128),
			ADIF:      adif,
			CQZone:    parseIntDefault(item.CQZone),
			Continent: truncateString(strings.ToUpper(strings.TrimSpace(item.Continent)), 8),
			Lat:       parseFloatDefault(item.Lat),
			Lon:       parseFloatDefault(item.Lon),
			StartDate: ParseFlexibleTime(item.Start),
			EndDate:   ParseFlexibleTime(item.End),
		})
	}
	return out
}

func buildDXCCExceptions(raw []clubLogException) []model.DXCCException {
	seen := make(map[int]struct{}, len(raw))
	out := make([]model.DXCCException, 0, len(raw))
	nextID := 1
	for _, item := range raw {
		call := strings.ToUpper(strings.TrimSpace(item.Call))
		adif := parseIntDefault(item.ADIF)
		if call == "" || adif <= 0 {
			continue
		}
		recID := parseIntDefault(item.Record)
		if recID <= 0 {
			for {
				if _, exists := seen[nextID]; !exists {
					recID = nextID
					nextID++
					break
				}
				nextID++
			}
		}
		if _, dup := seen[recID]; dup {
			continue
		}
		seen[recID] = struct{}{}
		out = append(out, model.DXCCException{
			RecordID:  recID,
			Call:      truncateString(call, 32),
			Entity:    truncateString(strings.TrimSpace(item.Entity), 128),
			ADIF:      adif,
			CQZone:    parseIntDefault(item.CQZone),
			Continent: truncateString(strings.ToUpper(strings.TrimSpace(item.Continent)), 8),
			Lat:       parseFloatDefault(item.Lat),
			Lon:       parseFloatDefault(item.Lon),
			StartDate: ParseFlexibleTime(item.Start),
			EndDate:   ParseFlexibleTime(item.End),
		})
	}
	return out
}

func parseIntDefault(raw string) int {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0
	}
	return v
}

func parseFloatDefault(raw string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return 0
	}
	return v
}
