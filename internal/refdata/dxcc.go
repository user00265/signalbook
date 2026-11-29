package refdata

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/buildkeys"
	"github.com/user00265/signalbook/internal/store/model"
)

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
			StartDate: parseFlexibleTime(item.Start),
			EndDate:   parseFlexibleTime(item.End),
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
			StartDate: parseFlexibleTime(item.Start),
			EndDate:   parseFlexibleTime(item.End),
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
			StartDate: parseFlexibleTime(item.Start),
			EndDate:   parseFlexibleTime(item.End),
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
