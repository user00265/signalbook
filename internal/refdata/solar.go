package refdata

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/store/model"
)

const (
	hamQSLSolarURL   = "https://www.hamqsl.com/solarxml.php"
	solarSnapshotID  = 1
	solarTaskName    = "refdata.solar"
	solarMinInterval = time.Hour
	solarLeaseName   = "refdata:hamqsl"
	solarLeaseTTL    = 5 * time.Minute
)

// SolarBandCondition represents one HF band day/night propagation estimate from HamQSL.
type SolarBandCondition struct {
	Band      string `json:"band"`
	Time      string `json:"time"`
	Condition string `json:"condition"`
}

type hamQSLXML struct {
	SolarData hamQSLSolarData `xml:"solardata"`
}

type hamQSLSolarData struct {
	Updated    string               `xml:"updated"`
	SolarFlux  string               `xml:"solarflux"`
	AIndex     string               `xml:"aindex"`
	KIndex     string               `xml:"kindex"`
	XRay       string               `xml:"xray"`
	Sunspots   string               `xml:"sunspots"`
	SolarWind  string               `xml:"solarwind"`
	Geomag     string               `xml:"geomagfield"`
	SigNoise   string               `xml:"signalnoise"`
	Conditions hamQSLCalculatedCond `xml:"calculatedconditions"`
}

type hamQSLCalculatedCond struct {
	Bands []hamQSLBand `xml:"band"`
}

type hamQSLBand struct {
	Name  string `xml:"name,attr"`
	Time  string `xml:"time,attr"`
	Value string `xml:",chardata"`
}

// SyncSolar fetches HamQSL solar data at most once per hour under a distributed lease.
// On error, any previously cached snapshot is kept and marked stale.
func (s *Service) SyncSolar(ctx context.Context) (string, error) {
	existing, hasExisting, err := s.loadSolarSnapshot(ctx)
	if err != nil {
		return "", err
	}
	if hasExisting && time.Since(existing.FetchedAt) < solarMinInterval {
		return "skipped: solar snapshot fetched less than 1 hour ago", nil
	}
	coolingDown, err := s.isSolarCoolingDown(ctx)
	if err != nil {
		return "", err
	}
	if coolingDown {
		return "skipped: solar sync attempted less than 1 hour ago", nil
	}

	if s.leases != nil {
		holderID := s.instanceID()
		acquired, leaseErr := s.leases.Acquire(ctx, solarLeaseName, holderID, solarLeaseTTL)
		if leaseErr != nil {
			return "", fmt.Errorf("acquire solar lease: %w", leaseErr)
		}
		if !acquired {
			return "skipped: solar sync lease held by another instance", nil
		}
		defer func() {
			if relErr := s.leases.Release(context.WithoutCancel(ctx), solarLeaseName, holderID); relErr != nil {
				s.logger.WarnContext(ctx, "failed to release solar lease", "lease", solarLeaseName, "err", relErr)
			}
		}()

		// Re-check after acquiring the lease in case another replica just refreshed or attempted it.
		existing, hasExisting, err = s.loadSolarSnapshot(ctx)
		if err != nil {
			return "", err
		}
		if hasExisting && time.Since(existing.FetchedAt) < solarMinInterval {
			return "skipped: solar snapshot fetched less than 1 hour ago", nil
		}
		coolingDown, err = s.isSolarCoolingDown(ctx)
		if err != nil {
			return "", err
		}
		if coolingDown {
			return "skipped: solar sync attempted less than 1 hour ago", nil
		}
	}

	raw, fetchErr := s.fetchBytes(ctx, hamQSLSolarURL)
	if fetchErr != nil {
		s.markSolarStale(ctx, hasExisting, fetchErr)
		return "", fetchErr
	}

	var parsed hamQSLXML
	if parseErr := xml.Unmarshal(raw, &parsed); parseErr != nil {
		wrapped := fmt.Errorf("parse hamqsl xml: %w", parseErr)
		s.markSolarStale(ctx, hasExisting, wrapped)
		return "", wrapped
	}

	conds := make([]SolarBandCondition, 0, len(parsed.SolarData.Conditions.Bands))
	for _, b := range parsed.SolarData.Conditions.Bands {
		conds = append(conds, SolarBandCondition{
			Band:      strings.TrimSpace(b.Name),
			Time:      strings.TrimSpace(b.Time),
			Condition: strings.TrimSpace(b.Value),
		})
	}
	condJSON, err := json.Marshal(conds)
	if err != nil {
		return "", fmt.Errorf("marshal solar conditions: %w", err)
	}

	now := time.Now().UTC()
	sourceUpdated := truncateString(strings.TrimSpace(parsed.SolarData.Updated), 64)
	if parsedUpdated := ParseFlexibleTime(sourceUpdated); parsedUpdated != nil {
		sourceUpdated = parsedUpdated.UTC().Format(time.RFC3339)
	}
	snap := model.SolarSnapshot{
		ID:               solarSnapshotID,
		RawXML:           string(raw),
		SFI:              parseIntDefault(parsed.SolarData.SolarFlux),
		Sunspots:         parseIntDefault(parsed.SolarData.Sunspots),
		AIndex:           parseIntDefault(parsed.SolarData.AIndex),
		KIndex:           parseIntDefault(parsed.SolarData.KIndex),
		XRay:             truncateString(strings.TrimSpace(parsed.SolarData.XRay), 16),
		SolarWind:        truncateString(strings.TrimSpace(parsed.SolarData.SolarWind), 32),
		GeomagneticField: truncateString(strings.TrimSpace(parsed.SolarData.Geomag), 32),
		SignalNoise:      truncateString(strings.TrimSpace(parsed.SolarData.SigNoise), 32),
		ConditionsJSON:   string(condJSON),
		SourceUpdated:    sourceUpdated,
		FetchedAt:        now,
		Stale:            false,
		LastError:        "",
	}

	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "id"}},
			UpdateAll: true,
		}).
		Create(&snap).Error; err != nil {
		return "", fmt.Errorf("save solar snapshot: %w", err)
	}

	summary := fmt.Sprintf("updated solar snapshot (SFI %d, SSN %d, A %d, K %d)", snap.SFI, snap.Sunspots, snap.AIndex, snap.KIndex)
	s.logger.InfoContext(
		ctx,
		"synced hamqsl solar data",
		"sfi", snap.SFI,
		"sunspots", snap.Sunspots,
		"a_index", snap.AIndex,
		"k_index", snap.KIndex,
	)
	return summary, nil
}

// GetSolar returns the latest cached HamQSL solar snapshot.
func (s *Service) GetSolar(ctx context.Context) (model.SolarSnapshot, error) {
	var snap model.SolarSnapshot
	if err := s.db.WithContext(ctx).First(&snap, solarSnapshotID).Error; err != nil {
		return model.SolarSnapshot{}, fmt.Errorf("get solar snapshot: %w", err)
	}
	return snap, nil
}

func (s *Service) loadSolarSnapshot(ctx context.Context) (model.SolarSnapshot, bool, error) {
	var snap model.SolarSnapshot
	err := s.db.WithContext(ctx).First(&snap, solarSnapshotID).Error
	if err == nil {
		return snap, true, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.SolarSnapshot{}, false, nil
	}
	return model.SolarSnapshot{}, false, fmt.Errorf("load solar snapshot: %w", err)
}

func (s *Service) isSolarCoolingDown(ctx context.Context) (bool, error) {
	var state model.RefTaskState
	err := s.db.WithContext(ctx).Where("task_name = ?", solarTaskName).First(&state).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("load solar task state: %w", err)
	}
	return state.LastRunAt != nil && time.Since(*state.LastRunAt) < solarMinInterval, nil
}

func (s *Service) markSolarStale(ctx context.Context, hasExisting bool, syncErr error) {
	if !hasExisting {
		return
	}
	if err := s.db.WithContext(ctx).
		Model(&model.SolarSnapshot{}).
		Where("id = ?", solarSnapshotID).
		Updates(map[string]any{
			"stale":      true,
			"last_error": syncErr.Error(),
		}).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to mark solar snapshot stale", "err", err)
	}
}
