// Package refdata fetches, parses, and stores external amateur radio reference datasets.
package refdata

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/dromara/carbon/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/httpx"
	"github.com/user00265/signalbook/internal/lease"
	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/settings"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	maxRefDataResponseBytes     = 64 << 20
	maxRefDataDecompressedBytes = 128 << 20
)

// HTTPStatusError reports a non-200 HTTP response while fetching reference data.
type HTTPStatusError struct {
	URL        string
	StatusCode int
	RetryAfter time.Duration
}

// Error implements the error interface.
func (e *HTTPStatusError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("fetch %s: unexpected status %d (retry after %s)", e.URL, e.StatusCode, e.RetryAfter)
	}
	return fmt.Sprintf("fetch %s: unexpected status %d", e.URL, e.StatusCode)
}

// Config holds runtime settings for reference data synchronization.
type Config struct {
	ClubLogAPIKey string
	InstanceID    string
	Settings      *settings.Service
}

type geoCacheEntry struct {
	fetchedAt time.Time
	features  []radio.GeoFeature
}

type gridCacheEntry struct {
	result    GridLookupResult
	expiresAt time.Time
}

// Service coordinates reference data downloads, parsing, and persistence.
type Service struct {
	db         *gorm.DB
	httpClient *http.Client
	leases     lease.Store
	cfg        Config
	logger     *slog.Logger

	geoMu    sync.RWMutex
	geoCache map[string]geoCacheEntry

	gridMu    sync.RWMutex
	gridCache map[string]gridCacheEntry
}

// NewService constructs a reference data Service using injected dependencies.
func NewService(db *gorm.DB, httpClient *http.Client, leases lease.Store, cfg Config, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db:         db,
		httpClient: httpClient,
		leases:     leases,
		cfg:        cfg,
		logger:     logger,
	}
}

func (s *Service) instanceID() string {
	if id := strings.TrimSpace(s.cfg.InstanceID); id != "" {
		return id
	}
	return "refdata-worker"
}

func (s *Service) fetchBytes(ctx context.Context, url string) ([]byte, error) {
	if s.httpClient == nil {
		return nil, errors.New("http client is required")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build request for %s: %w", url, err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			s.logger.WarnContext(ctx, "failed to close response body", "url", url, "err", closeErr)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		ra, _ := httpx.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		return nil, &HTTPStatusError{
			URL:        url,
			StatusCode: resp.StatusCode,
			RetryAfter: ra,
		}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRefDataResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read response body for %s: %w", url, err)
	}
	if len(body) > maxRefDataResponseBytes {
		return nil, fmt.Errorf("fetch %s: response body exceeds %d bytes", url, maxRefDataResponseBytes)
	}
	return body, nil
}

// RecordTaskRun upserts the execution state for a reference data task.
func (s *Service) RecordTaskRun(ctx context.Context, taskName, cadence, result string, runErr error) error {
	now := time.Now().UTC()

	state := model.RefTaskState{
		TaskName:   taskName,
		Enabled:    true,
		Cadence:    cadence,
		LastRunAt:  &now,
		LastResult: result,
		UpdatedAt:  now,
	}

	var existing model.RefTaskState
	err := s.db.WithContext(ctx).Where("task_name = ?", taskName).First(&existing).Error
	if err == nil {
		state.Enabled = existing.Enabled
		state.LastSuccessAt = existing.LastSuccessAt
		if state.Cadence == "" {
			state.Cadence = existing.Cadence
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("load ref task state %s: %w", taskName, err)
	}

	if runErr != nil {
		state.LastError = runErr.Error()
	} else {
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(result)), "skipped:") {
			state.LastSuccessAt = &now
		}
		state.LastError = ""
	}

	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "task_name"}},
			UpdateAll: true,
		}).
		Create(&state).Error; err != nil {
		return fmt.Errorf("upsert ref task state %s: %w", taskName, err)
	}
	return nil
}

// ListTaskStates returns all tracked reference data task states ordered by task name.
func (s *Service) ListTaskStates(ctx context.Context) ([]model.RefTaskState, error) {
	var states []model.RefTaskState
	if err := s.db.WithContext(ctx).Order("task_name ASC").Find(&states).Error; err != nil {
		return nil, fmt.Errorf("list ref task states: %w", err)
	}
	return states, nil
}

// IsTaskEnabled reports whether the named reference data task is enabled.
// Tasks without a persisted state row default to enabled.
func (s *Service) IsTaskEnabled(ctx context.Context, taskName string) (bool, error) {
	var state model.RefTaskState
	err := s.db.WithContext(ctx).Where("task_name = ?", taskName).First(&state).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return true, nil
		}
		return false, fmt.Errorf("load ref task enabled state %s: %w", taskName, err)
	}
	return state.Enabled, nil
}

// IsTaskDue reports whether the named reference data task is enabled and has
// never succeeded or last succeeded at least interval ago.
func (s *Service) IsTaskDue(ctx context.Context, taskName string, interval time.Duration) (bool, error) {
	var state model.RefTaskState
	err := s.db.WithContext(ctx).Where("task_name = ?", taskName).First(&state).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return true, nil
		}
		return false, fmt.Errorf("load ref task due state %s: %w", taskName, err)
	}
	if !state.Enabled {
		return false, nil
	}
	cooldown := min(interval, time.Hour)
	if state.LastRunAt != nil &&
		(state.LastError != "" || state.LastSuccessAt == nil || state.LastRunAt.After(*state.LastSuccessAt)) &&
		time.Since(*state.LastRunAt) < cooldown {
		return false, nil
	}
	if state.LastSuccessAt == nil {
		return true, nil
	}
	return time.Since(*state.LastSuccessAt) >= interval, nil
}

// SetTaskEnabled upserts the enabled flag for a reference data task while
// preserving its cadence and last-run metadata.
func (s *Service) SetTaskEnabled(ctx context.Context, taskName, cadence string, enabled bool) (model.RefTaskState, error) {
	now := time.Now().UTC()
	state := model.RefTaskState{
		TaskName:  taskName,
		Enabled:   enabled,
		Cadence:   cadence,
		UpdatedAt: now,
	}

	var existing model.RefTaskState
	err := s.db.WithContext(ctx).Where("task_name = ?", taskName).First(&existing).Error
	if err == nil {
		state.LastRunAt = existing.LastRunAt
		state.LastSuccessAt = existing.LastSuccessAt
		state.LastResult = existing.LastResult
		state.LastError = existing.LastError
		if strings.TrimSpace(existing.Cadence) != "" {
			state.Cadence = existing.Cadence
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return model.RefTaskState{}, fmt.Errorf("load ref task state %s: %w", taskName, err)
	}

	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "task_name"}},
			UpdateAll: true,
		}).
		Create(&state).Error; err != nil {
		return model.RefTaskState{}, fmt.Errorf("upsert ref task enabled state %s: %w", taskName, err)
	}
	return state, nil
}

func gunzipIfNeeded(data []byte) ([]byte, error) {
	if len(data) < 2 || data[0] != 0x1f || data[1] != 0x8b {
		return data, nil
	}

	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("open gzip stream: %w", err)
	}
	defer func() { _ = zr.Close() }()

	plain, err := io.ReadAll(io.LimitReader(zr, maxRefDataDecompressedBytes+1))
	if err != nil {
		return nil, fmt.Errorf("decompress gzip stream: %w", err)
	}
	if len(plain) > maxRefDataDecompressedBytes {
		return nil, fmt.Errorf("decompress gzip stream: exceeds %d bytes", maxRefDataDecompressedBytes)
	}
	return plain, nil
}

// ParseFlexibleTime parses feed timestamps in RFC3339, ISO, RFC1123/822,
// HamQSL colonless GMT ("02 Dec 2026 1127 GMT"), or compact ADIF/eQSL
// date formats into UTC using github.com/dromara/carbon/v2.
func ParseFlexibleTime(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}

	if c := carbon.Parse(s, carbon.UTC); c.Error == nil && !c.IsZero() {
		utc := c.StdTime().UTC()
		return &utc
	}

	extraLayouts := []string{
		"02 Jan 2006 1504 MST",
		"2 Jan 2006 1504 MST",
		"02 Jan 2006 15:04 MST",
		"2 Jan 2006 15:04 MST",
		"20060102",
		"2006/01/02",
		"01/02/2006",
	}
	for _, layout := range extraLayouts {
		if c := carbon.ParseByLayout(s, layout, carbon.UTC); c.Error == nil && !c.IsZero() {
			utc := c.StdTime().UTC()
			return &utc
		}
	}
	return nil
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
