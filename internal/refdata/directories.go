package refdata

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/store/model"
)

const (
	sotaSummitsURL     = "https://storage.sota.org.uk/summitslist.csv"
	wwffDirectoryURL   = "https://wwff.co/wwff-data/wwff_directory.csv"
	potaParksURL       = "https://pota.app/all_parks_ext.csv"
	iotaFullListURL    = "https://www.iota-world.org/islands-on-the-air/downloads/download-file.html?path=fulllist.json"
	dokListURL         = "https://www.df2et.de/cqrlog/dok_and_sdok.txt"
	rdaListURL         = "https://www.rdaward.org/rda_eng.txt"
	vuccGridsURL       = "https://raw.githubusercontent.com/wavelog/dxcc_data/refs/heads/master/vuccgrids.dat"
	vuccGridsBackupURL = "https://sourceforge.net/p/trustedqsl/tqsl/ci/master/tree/apps/vuccgrids.dat?format=raw"

	directoryBatchSize = 500
	vuccBatchSize      = 1000
)

var (
	rdaOblastRe   = regexp.MustCompile(`^(.+?)\s+\(([A-Z]{2})\)\s+`)
	rdaDistrictRe = regexp.MustCompile(`^([A-Z]{2}-\d{2})\s+(.+)$`)
)

// ActivityRefResult holds location metadata resolved from a synced POTA, SOTA, or WWFF reference.
type ActivityRefResult struct {
	Program string
	Ref     string
	Name    string
	Grid    string
	Lat     float64
	Lon     float64
	HasPos  bool
	State   string
	DXCC    int
}

// LookupActivityRef looks up a synced POTA, SOTA, or WWFF reference in award_references.
// Returns false if kind is unsupported, ref is empty, or the reference is not found.
func (s *Service) LookupActivityRef(ctx context.Context, kind, ref string) (ActivityRefResult, bool) {
	if s == nil || s.db == nil {
		return ActivityRefResult{}, false
	}
	prog := strings.ToLower(strings.TrimSpace(kind))
	switch prog {
	case "pota", "sota", "wwff":
	default:
		return ActivityRefResult{}, false
	}

	rawRef := strings.ToUpper(strings.TrimSpace(ref))
	if rawRef == "" {
		return ActivityRefResult{}, false
	}
	// Multi-park strings like "US-1234, US-5678" resolve against the first reference.
	if idx := strings.IndexAny(rawRef, ",; "); idx > 0 {
		rawRef = strings.TrimSpace(rawRef[:idx])
	}
	if rawRef == "" {
		return ActivityRefResult{}, false
	}

	var entry model.AwardReference
	if err := s.db.WithContext(ctx).
		Where("program = ? AND reference = ?", prog, rawRef).
		First(&entry).Error; err != nil {
		return ActivityRefResult{}, false
	}

	res := ActivityRefResult{
		Program: entry.Program,
		Ref:     entry.Reference,
		Name:    entry.Name,
		Grid:    strings.ToUpper(strings.TrimSpace(entry.Grid)),
		DXCC:    entry.EntityADIF,
	}
	if entry.Lat != nil && entry.Lon != nil {
		res.Lat = *entry.Lat
		res.Lon = *entry.Lon
		res.HasPos = true
	}
	if prog == "pota" && entry.LocationDesc != "" && !strings.Contains(entry.LocationDesc, ",") {
		res.State = isoSubdivisionCode(entry.LocationDesc)
	}
	return res, true
}

// SyncSOTA downloads the SOTA summits CSV and upserts entries into award_references.
func (s *Service) SyncSOTA(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, sotaSummitsURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch SOTA summits: %w", err)
	}

	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	// SOTA's summitslist.csv starts with a version banner line followed by the column header line.
	for range 2 {
		if _, err := r.Read(); err != nil {
			return "", fmt.Errorf("refdata: skip SOTA header: %w", err)
		}
	}

	now := time.Now().UTC()
	byRef := make(map[string]model.AwardReference)
	order := make([]string, 0, 4096)

	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("refdata: parse SOTA CSV: %w", err)
		}

		ref := strings.ToUpper(csvCol(row, 0))
		if ref == "" {
			continue
		}

		validFrom := parseRefDate(csvCol(row, 12), "02/01/2006")
		validTill := parseRefDate(csvCol(row, 13), "02/01/2006")
		active := validTill == nil || !validTill.Before(now)

		var altM *int
		if altStr := csvCol(row, 4); altStr != "" {
			if v, convErr := strconv.Atoi(altStr); convErr == nil {
				altM = &v
			}
		}

		loc := csvCol(row, 2)
		if assoc := csvCol(row, 1); assoc != "" && loc != "" {
			loc = assoc + " / " + loc
		} else if assoc != "" {
			loc = assoc
		}

		entry := model.AwardReference{
			Program:      "sota",
			Reference:    truncateRunes(ref, 64),
			Name:         truncateRunes(csvCol(row, 3), 255),
			LocationDesc: truncateRunes(loc, 128),
			Lat:          parseCoord(csvCol(row, 9)),
			Lon:          parseCoord(csvCol(row, 8)),
			AltitudeM:    altM,
			Active:       active,
			ValidFrom:    validFrom,
			ValidTill:    validTill,
			UpdatedAt:    now,
		}
		if _, exists := byRef[entry.Reference]; !exists {
			order = append(order, entry.Reference)
		}
		byRef[entry.Reference] = entry
	}

	if len(order) == 0 {
		return "", errors.New("refdata: SOTA CSV contained no summit records")
	}

	refs := orderedAwardRefs(order, byRef)
	if err := s.upsertAwardReferences(ctx, refs); err != nil {
		return "", fmt.Errorf("refdata: upsert SOTA summits: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced SOTA summits", "count", len(refs))
	}
	return fmt.Sprintf("synced %d SOTA summits", len(refs)), nil
}

// SyncWWFF downloads the WWFF directory CSV and upserts entries into award_references.
func (s *Service) SyncWWFF(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, wwffDirectoryURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch WWFF directory: %w", err)
	}

	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	if _, err := r.Read(); err != nil {
		return "", fmt.Errorf("refdata: skip WWFF header: %w", err)
	}

	now := time.Now().UTC()
	byRef := make(map[string]model.AwardReference)
	order := make([]string, 0, 4096)

	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("refdata: parse WWFF CSV: %w", err)
		}

		ref := strings.ToUpper(csvCol(row, 0))
		if ref == "" {
			continue
		}

		validFrom := parseRefDate(csvCol(row, 13), "2006-01-02")
		validTill := parseRefDate(csvCol(row, 14), "2006-01-02")
		status := strings.ToLower(csvCol(row, 1))
		active := status != "deleted" && (validTill == nil || !validTill.Before(now))

		entry := model.AwardReference{
			Program:   "wwff",
			Reference: truncateRunes(ref, 64),
			Name:      truncateRunes(csvCol(row, 2), 255),
			Lat:       parseCoord(csvCol(row, 10)),
			Lon:       parseCoord(csvCol(row, 11)),
			Active:    active,
			ValidFrom: validFrom,
			ValidTill: validTill,
			UpdatedAt: now,
		}
		if _, exists := byRef[entry.Reference]; !exists {
			order = append(order, entry.Reference)
		}
		byRef[entry.Reference] = entry
	}

	if len(order) == 0 {
		return "", errors.New("refdata: WWFF CSV contained no directory records")
	}

	refs := orderedAwardRefs(order, byRef)
	if err := s.upsertAwardReferences(ctx, refs); err != nil {
		return "", fmt.Errorf("refdata: upsert WWFF directory: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced WWFF directory", "count", len(refs))
	}
	return fmt.Sprintf("synced %d WWFF references", len(refs)), nil
}

// SyncPOTA downloads the POTA parks CSV and upserts entries into award_references.
func (s *Service) SyncPOTA(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, potaParksURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch POTA parks: %w", err)
	}

	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	if _, err := r.Read(); err != nil {
		return "", fmt.Errorf("refdata: skip POTA header: %w", err)
	}

	now := time.Now().UTC()
	byRef := make(map[string]model.AwardReference)
	order := make([]string, 0, 8192)

	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("refdata: parse POTA CSV: %w", err)
		}

		ref := strings.ToUpper(csvCol(row, 0))
		if ref == "" {
			continue
		}

		activeStr := strings.ToLower(csvCol(row, 2))
		active := activeStr == "1" || activeStr == "true"

		entityADIF, _ := strconv.Atoi(csvCol(row, 3))

		entry := model.AwardReference{
			Program:      "pota",
			Reference:    truncateRunes(ref, 64),
			Name:         truncateRunes(csvCol(row, 1), 255),
			EntityADIF:   entityADIF,
			LocationDesc: truncateRunes(csvCol(row, 4), 128),
			Grid:         truncateRunes(strings.ToUpper(csvCol(row, 7)), 12),
			Lat:          parseCoord(csvCol(row, 5)),
			Lon:          parseCoord(csvCol(row, 6)),
			Active:       active,
			UpdatedAt:    now,
		}
		if _, exists := byRef[entry.Reference]; !exists {
			order = append(order, entry.Reference)
		}
		byRef[entry.Reference] = entry
	}

	if len(order) == 0 {
		return "", errors.New("refdata: POTA CSV contained no park records")
	}

	refs := orderedAwardRefs(order, byRef)
	if err := s.upsertAwardReferences(ctx, refs); err != nil {
		return "", fmt.Errorf("refdata: upsert POTA parks: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced POTA parks", "count", len(refs))
	}
	return fmt.Sprintf("synced %d POTA parks", len(refs)), nil
}

type iotaListEntry struct {
	RefNo        string `json:"refno"`
	Name         string `json:"name"`
	DXCCNum      string `json:"dxcc_num"`
	LatitudeMax  string `json:"latitude_max"`
	LatitudeMin  string `json:"latitude_min"`
	LongitudeMax string `json:"longitude_max"`
	LongitudeMin string `json:"longitude_min"`
	GrpRegion    string `json:"grp_region"`
}

// SyncIOTA downloads the IOTA full list JSON and upserts entries into award_references.
func (s *Service) SyncIOTA(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, iotaFullListURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch IOTA list: %w", err)
	}

	var entries []iotaListEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return "", fmt.Errorf("refdata: parse IOTA JSON: %w", err)
	}

	now := time.Now().UTC()
	byRef := make(map[string]model.AwardReference, len(entries))
	order := make([]string, 0, len(entries))

	for _, e := range entries {
		ref := strings.ToUpper(strings.TrimSpace(e.RefNo))
		if ref == "" {
			continue
		}

		entityADIF, _ := strconv.Atoi(strings.TrimSpace(e.DXCCNum))

		entry := model.AwardReference{
			Program:      "iota",
			Reference:    truncateRunes(ref, 64),
			Name:         truncateRunes(strings.TrimSpace(e.Name), 255),
			EntityADIF:   entityADIF,
			LocationDesc: truncateRunes(strings.TrimSpace(e.GrpRegion), 128),
			Lat:          midpointCoord(e.LatitudeMin, e.LatitudeMax),
			Lon:          midpointCoord(e.LongitudeMin, e.LongitudeMax),
			Active:       true,
			UpdatedAt:    now,
		}
		if _, exists := byRef[entry.Reference]; !exists {
			order = append(order, entry.Reference)
		}
		byRef[entry.Reference] = entry
	}

	if len(order) == 0 {
		return "", errors.New("refdata: IOTA JSON contained no island records")
	}

	refs := orderedAwardRefs(order, byRef)
	if err := s.upsertAwardReferences(ctx, refs); err != nil {
		return "", fmt.Errorf("refdata: upsert IOTA references: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced IOTA references", "count", len(refs))
	}
	return fmt.Sprintf("synced %d IOTA references", len(refs)), nil
}

// SyncDOK downloads the DOK and SDOK list and upserts entries into award_references.
func (s *Service) SyncDOK(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, dokListURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch DOK list: %w", err)
	}

	now := time.Now().UTC()
	byRef := make(map[string]model.AwardReference)
	order := make([]string, 0, 2048)

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ref := strings.ToUpper(line)
		entry := model.AwardReference{
			Program:    "dok",
			Reference:  truncateRunes(ref, 64),
			Name:       truncateRunes(ref, 255),
			EntityADIF: 230,
			Active:     true,
			UpdatedAt:  now,
		}
		if _, exists := byRef[entry.Reference]; !exists {
			order = append(order, entry.Reference)
		}
		byRef[entry.Reference] = entry
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("refdata: scan DOK list: %w", err)
	}

	if len(order) == 0 {
		return "", errors.New("refdata: DOK list contained no entries")
	}

	refs := orderedAwardRefs(order, byRef)
	if err := s.upsertAwardReferences(ctx, refs); err != nil {
		return "", fmt.Errorf("refdata: upsert DOK references: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced DOK references", "count", len(refs))
	}
	return fmt.Sprintf("synced %d DOK references", len(refs)), nil
}

// SyncRDA downloads the Russian Districts Award list and upserts districts into award_references.
func (s *Service) SyncRDA(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, rdaListURL)
	if err != nil {
		return "", fmt.Errorf("refdata: fetch RDA list: %w", err)
	}

	now := time.Now().UTC()
	byRef := make(map[string]model.AwardReference)
	order := make([]string, 0, 3000)
	currentOblast := ""

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		if m := rdaDistrictRe.FindStringSubmatch(line); m != nil {
			ref := m[1]
			name := strings.Join(strings.Fields(m[2]), " ")
			active := !strings.HasPrefix(strings.ToLower(name), "deleted")

			entry := model.AwardReference{
				Program:      "rda",
				Reference:    truncateRunes(ref, 64),
				Name:         truncateRunes(name, 255),
				LocationDesc: truncateRunes(currentOblast, 128),
				Active:       active,
				UpdatedAt:    now,
			}
			if _, exists := byRef[entry.Reference]; !exists {
				order = append(order, entry.Reference)
			}
			byRef[entry.Reference] = entry
			continue
		}

		if m := rdaOblastRe.FindStringSubmatch(line); m != nil {
			currentOblast = strings.Join(strings.Fields(m[1]), " ") + " (" + m[2] + ")"
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("refdata: scan RDA list: %w", err)
	}

	if len(order) == 0 {
		return "", errors.New("refdata: RDA list contained no district entries")
	}

	refs := orderedAwardRefs(order, byRef)
	if err := s.upsertAwardReferences(ctx, refs); err != nil {
		return "", fmt.Errorf("refdata: upsert RDA references: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced RDA districts", "count", len(refs))
	}
	return fmt.Sprintf("synced %d RDA districts", len(refs)), nil
}

type vuccGridsDoc struct {
	Entries []struct {
		Entity string `xml:"entity,attr"`
		Grid   string `xml:"grid,attr"`
	} `xml:"vucc"`
}

// SyncVUCCGrids fetches vuccgrids.dat (with SourceForge fallback) and replaces vucc_grids.
func (s *Service) SyncVUCCGrids(ctx context.Context) (string, error) {
	rows, err := s.fetchAndParseVUCC(ctx, vuccGridsURL)
	if err != nil {
		if s.logger != nil {
			s.logger.WarnContext(ctx, "primary VUCC grids fetch failed, trying fallback", "error", err)
		}
		rows, err = s.fetchAndParseVUCC(ctx, vuccGridsBackupURL)
		if err != nil {
			return "", fmt.Errorf("refdata: fetch VUCC grids (primary and fallback failed): %w", err)
		}
	}

	if len(rows) == 0 {
		return "", errors.New("refdata: VUCC grids XML contained no entries")
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.VUCCGrid{}).Error; err != nil {
			return fmt.Errorf("clear vucc_grids: %w", err)
		}
		if err := tx.CreateInBatches(rows, vuccBatchSize).Error; err != nil {
			return fmt.Errorf("insert vucc_grids: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("refdata: replace VUCC grids: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced VUCC grids", "count", len(rows))
	}
	return fmt.Sprintf("synced %d VUCC grids", len(rows)), nil
}

func (s *Service) fetchAndParseVUCC(ctx context.Context, url string) ([]model.VUCCGrid, error) {
	raw, err := s.fetchBytes(ctx, url)
	if err != nil {
		return nil, err
	}

	var doc vuccGridsDoc
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse XML: %w", err)
	}

	type vuccKey struct {
		adif int
		grid string
	}
	seen := make(map[vuccKey]struct{}, len(doc.Entries))
	rows := make([]model.VUCCGrid, 0, len(doc.Entries))

	for _, e := range doc.Entries {
		adif, convErr := strconv.Atoi(strings.TrimSpace(e.Entity))
		grid := truncateRunes(strings.ToUpper(strings.TrimSpace(e.Grid)), 8)
		if convErr != nil || adif <= 0 || grid == "" {
			continue
		}
		k := vuccKey{adif: adif, grid: grid}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		rows = append(rows, model.VUCCGrid{
			ADIF:       adif,
			Gridsquare: grid,
		})
	}
	return rows, nil
}

func (s *Service) upsertAwardReferences(ctx context.Context, refs []model.AwardReference) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "program"},
				{Name: "reference"},
			},
			DoUpdates: clause.AssignmentColumns([]string{
				"name",
				"entity_adif",
				"location_desc",
				"grid",
				"lat",
				"lon",
				"altitude_m",
				"active",
				"valid_from",
				"valid_till",
				"updated_at",
			}),
		}).CreateInBatches(refs, directoryBatchSize).Error
	})
}

func orderedAwardRefs(order []string, byRef map[string]model.AwardReference) []model.AwardReference {
	out := make([]model.AwardReference, 0, len(order))
	for _, ref := range order {
		out = append(out, byRef[ref])
	}
	return out
}

func csvCol(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[idx])
}

func parseCoord(raw string) *float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v == 0 {
		return nil
	}
	return &v
}

func midpointCoord(minRaw, maxRaw string) *float64 {
	minRaw = strings.TrimSpace(minRaw)
	maxRaw = strings.TrimSpace(maxRaw)
	if minRaw == "" || maxRaw == "" {
		return nil
	}
	lo, err1 := strconv.ParseFloat(minRaw, 64)
	hi, err2 := strconv.ParseFloat(maxRaw, 64)
	if err1 != nil || err2 != nil {
		return nil
	}
	mid := (lo + hi) / 2
	return &mid
}

func parseRefDate(raw, layout string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0000-00-00" {
		return nil
	}
	t, err := time.ParseInLocation(layout, raw, time.UTC)
	if err != nil {
		return nil
	}
	return &t
}

func truncateRunes(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	count := 0
	for i := range s {
		if count == max {
			return s[:i]
		}
		count++
	}
	return s
}
