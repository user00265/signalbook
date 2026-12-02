package refdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	cqZonesFeedKey  = "cq_zones"
	ituZonesFeedKey = "itu_zones"
	admin1FeedKey   = "admin1_boundaries"

	cqZonesURL  = "https://raw.githubusercontent.com/wavelog/wavelog/master/assets/json/geojson/cqzones.geojson"
	ituZonesURL = "https://raw.githubusercontent.com/wavelog/wavelog/master/assets/json/geojson/ituzones.geojson"
	admin1URL   = "https://raw.githubusercontent.com/nvkelso/natural-earth-vector/master/geojson/ne_50m_admin_1_states_provinces.geojson"

	nominatimReverseBaseURL = "https://nominatim.openstreetmap.org/reverse"
	nominatimTimeout        = 5 * time.Second
	maxNominatimBytes       = 1 << 20

	gridCacheMaxEntries = 512
	gridCacheTTL        = 24 * time.Hour
)

// ErrInvalidGrid is returned when a grid locator is not a valid 4- or 6-character Maidenhead square.
var ErrInvalidGrid = errors.New("refdata: invalid Maidenhead grid locator")

// GridLookupResult holds zone and administrative location metadata resolved from a Maidenhead grid.
type GridLookupResult struct {
	Grid        string  `json:"grid"`
	Lat         float64 `json:"lat"`
	Lon         float64 `json:"lon"`
	CQZone      int     `json:"cq_zone"`
	ITUZone     int     `json:"itu_zone"`
	DXCC        int     `json:"dxcc"`
	State       string  `json:"state"`
	County      string  `json:"county"`
	CountryCode string  `json:"country_code"`
	Source      string  `json:"source"`
}

// SyncCQZones fetches the Wavelog CQ zone GeoJSON dataset and caches it in feed_caches.
func (s *Service) SyncCQZones(ctx context.Context) (string, error) {
	return s.syncGeoFeed(ctx, cqZonesFeedKey, cqZonesURL, "CQ zone")
}

// SyncITUZones fetches the Wavelog ITU zone GeoJSON dataset and caches it in feed_caches.
func (s *Service) SyncITUZones(ctx context.Context) (string, error) {
	return s.syncGeoFeed(ctx, ituZonesFeedKey, ituZonesURL, "ITU zone")
}

// SyncAdmin1Boundaries fetches the Natural Earth Admin-1 states/provinces GeoJSON dataset and caches it in feed_caches.
func (s *Service) SyncAdmin1Boundaries(ctx context.Context) (string, error) {
	return s.syncGeoFeed(ctx, admin1FeedKey, admin1URL, "Admin-1 boundary")
}

func (s *Service) syncGeoFeed(ctx context.Context, feedKey, feedURL, label string) (string, error) {
	raw, err := s.fetchBytes(ctx, feedURL)
	if err != nil {
		s.markFeedStale(ctx, feedKey, err)
		return "", fmt.Errorf("refdata: fetch %s GeoJSON: %w", label, err)
	}

	features, err := radio.ParseGeoJSON(raw)
	if err != nil {
		s.markFeedStale(ctx, feedKey, err)
		return "", fmt.Errorf("refdata: parse %s GeoJSON: %w", label, err)
	}
	if len(features) == 0 {
		emptyErr := fmt.Errorf("%s GeoJSON contains no polygon features", label)
		s.markFeedStale(ctx, feedKey, emptyErr)
		return "", fmt.Errorf("refdata: %w", emptyErr)
	}

	fetchedAt := time.Now().UTC()
	if err := s.upsertFeedCache(ctx, feedKey, string(raw), fetchedAt); err != nil {
		return "", fmt.Errorf("refdata: cache %s GeoJSON: %w", label, err)
	}

	s.geoMu.Lock()
	if s.geoCache == nil {
		s.geoCache = make(map[string]geoCacheEntry)
	}
	s.geoCache[feedKey] = geoCacheEntry{
		fetchedAt: fetchedAt,
		features:  features,
	}
	s.geoMu.Unlock()

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced geojson reference data", "feed", feedKey, "features", len(features))
	}
	return fmt.Sprintf("synced %d %s features", len(features), label), nil
}

// LookupGrid resolves coordinates, CQ/ITU zones, and administrative location
// (state, county, country code) for a 4- or 6-character Maidenhead grid locator.
func (s *Service) LookupGrid(ctx context.Context, rawGrid string) (GridLookupResult, error) {
	grid := strings.ToUpper(strings.TrimSpace(rawGrid))
	lat, lon, ok := radio.GridToLatLon(grid)
	if !ok {
		return GridLookupResult{}, ErrInvalidGrid
	}

	if cached, found := s.getCachedGridLookup(grid); found {
		return cached, nil
	}

	res := GridLookupResult{
		Grid:   grid,
		Lat:    lat,
		Lon:    lon,
		Source: "zones_only",
	}

	if cqFeatures, err := s.loadGeoFeatures(ctx, cqZonesFeedKey); err == nil {
		if props, hit := radio.FindGeoFeature(cqFeatures, lat, lon); hit {
			res.CQZone = propInt(props, "cq_zone_number")
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) && s.logger != nil {
		s.logger.WarnContext(ctx, "failed to load cached CQ zones GeoJSON", "error", err)
	}

	if ituFeatures, err := s.loadGeoFeatures(ctx, ituZonesFeedKey); err == nil {
		if props, hit := radio.FindGeoFeature(ituFeatures, lat, lon); hit {
			res.ITUZone = propInt(props, "itu_zone_number")
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) && s.logger != nil {
		s.logger.WarnContext(ctx, "failed to load cached ITU zones GeoJSON", "error", err)
	}

	nomState, nomCounty, nomCountry, nomErr := s.lookupNominatim(ctx, lat, lon)
	if nomErr != nil && s.logger != nil {
		s.logger.DebugContext(ctx, "nominatim reverse geocode failed, falling back to offline boundaries", "grid", grid, "error", nomErr)
	}
	if nomErr == nil {
		res.State = nomState
		res.County = nomCounty
		res.CountryCode = nomCountry
		if res.State != "" {
			res.Source = "nominatim"
		}
	}

	if res.State == "" {
		if adminFeatures, err := s.loadGeoFeatures(ctx, admin1FeedKey); err == nil {
			if props, hit := radio.FindGeoFeature(adminFeatures, lat, lon); hit {
				state, country := extractAdmin1Props(props)
				if state != "" {
					res.State = state
				}
				if country != "" && res.CountryCode == "" {
					res.CountryCode = country
				}
				if state != "" || country != "" {
					res.Source = "offline_boundaries"
				}
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) && s.logger != nil {
			s.logger.WarnContext(ctx, "failed to load cached Admin-1 boundaries GeoJSON", "error", err)
		}
	}

	if res.Source == "zones_only" && nomErr == nil && (res.CountryCode != "" || res.County != "") {
		res.Source = "nominatim"
	}

	if res.CountryCode != "" {
		res.DXCC = radio.DXCCFromCountryCode(res.CountryCode, res.State, lat, lon)
	}

	if ctx.Err() == nil {
		s.putCachedGridLookup(grid, res)
	}

	return res, nil
}

func (s *Service) loadGeoFeatures(ctx context.Context, feedKey string) ([]radio.GeoFeature, error) {
	if s.db == nil {
		return nil, gorm.ErrRecordNotFound
	}

	var meta struct {
		FetchedAt time.Time
	}
	if err := s.db.WithContext(ctx).
		Model(&model.FeedCache{}).
		Select("fetched_at").
		Where("feed_key = ?", feedKey).
		First(&meta).Error; err != nil {
		return nil, err
	}

	s.geoMu.RLock()
	if entry, ok := s.geoCache[feedKey]; ok && entry.fetchedAt.Equal(meta.FetchedAt) {
		s.geoMu.RUnlock()
		return entry.features, nil
	}
	s.geoMu.RUnlock()

	cache, err := s.GetFeedCache(ctx, feedKey)
	if err != nil {
		return nil, err
	}

	features, err := radio.ParseGeoJSON([]byte(cache.Payload))
	if err != nil {
		return nil, fmt.Errorf("parse cached %s GeoJSON: %w", feedKey, err)
	}

	s.geoMu.Lock()
	if s.geoCache == nil {
		s.geoCache = make(map[string]geoCacheEntry)
	}
	s.geoCache[feedKey] = geoCacheEntry{
		fetchedAt: cache.FetchedAt,
		features:  features,
	}
	s.geoMu.Unlock()

	return features, nil
}

func (s *Service) getCachedGridLookup(grid string) (GridLookupResult, bool) {
	now := time.Now()
	s.gridMu.RLock()
	entry, ok := s.gridCache[grid]
	s.gridMu.RUnlock()
	if !ok || !now.Before(entry.expiresAt) {
		return GridLookupResult{}, false
	}
	return entry.result, true
}

func (s *Service) putCachedGridLookup(grid string, res GridLookupResult) {
	now := time.Now()
	s.gridMu.Lock()
	defer s.gridMu.Unlock()

	if s.gridCache == nil {
		s.gridCache = make(map[string]gridCacheEntry)
	}

	if _, exists := s.gridCache[grid]; !exists && len(s.gridCache) >= gridCacheMaxEntries {
		for k, v := range s.gridCache {
			if !now.Before(v.expiresAt) {
				delete(s.gridCache, k)
			}
		}
		if len(s.gridCache) >= gridCacheMaxEntries {
			var oldestKey string
			var oldestTime time.Time
			for k, v := range s.gridCache {
				if oldestKey == "" || v.expiresAt.Before(oldestTime) {
					oldestKey = k
					oldestTime = v.expiresAt
				}
			}
			if oldestKey != "" {
				delete(s.gridCache, oldestKey)
			}
		}
	}

	s.gridCache[grid] = gridCacheEntry{
		result:    res,
		expiresAt: now.Add(gridCacheTTL),
	}
}

type nominatimReverseResponse struct {
	Address struct {
		CountryCode string `json:"country_code"`
		ISO3166Lvl4 string `json:"ISO3166-2-lvl4"`
		State       string `json:"state"`
		County      string `json:"county"`
	} `json:"address"`
}

func (s *Service) lookupNominatim(ctx context.Context, lat, lon float64) (state, county, countryCode string, err error) {
	if s.httpClient == nil {
		return "", "", "", errors.New("http client is not configured")
	}

	nomCtx, cancel := context.WithTimeout(ctx, nominatimTimeout)
	defer cancel()

	endpoint := fmt.Sprintf(
		"%s?format=jsonv2&lat=%.6f&lon=%.6f&zoom=10&addressdetails=1",
		nominatimReverseBaseURL,
		lat,
		lon,
	)

	req, err := http.NewRequestWithContext(nomCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", "", fmt.Errorf("build nominatim request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("request nominatim: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", "", "", fmt.Errorf("nominatim returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxNominatimBytes+1))
	if err != nil {
		return "", "", "", fmt.Errorf("read nominatim response: %w", err)
	}
	if len(body) > maxNominatimBytes {
		return "", "", "", errors.New("nominatim response exceeds size limit")
	}

	var parsed nominatimReverseResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", "", "", fmt.Errorf("decode nominatim response: %w", err)
	}

	countryCode = strings.ToUpper(strings.TrimSpace(parsed.Address.CountryCode))
	state = isoSubdivisionCode(parsed.Address.ISO3166Lvl4)
	if state == "" {
		state = strings.TrimSpace(parsed.Address.State)
	}
	county = cleanCountyName(parsed.Address.County)
	return state, county, countryCode, nil
}

func extractAdmin1Props(props map[string]any) (state, countryCode string) {
	state = propString(props, "postal")
	if state == "" {
		state = isoSubdivisionCode(propString(props, "iso_3166_2"))
	}
	if state == "" {
		state = propString(props, "name")
	}

	cc := strings.ToUpper(propString(props, "iso_a2"))
	if cc != "" && cc != "-99" {
		countryCode = cc
	}
	return state, countryCode
}

func isoSubdivisionCode(iso string) string {
	s := strings.TrimSpace(iso)
	idx := strings.IndexByte(s, '-')
	if idx < 0 || idx+1 >= len(s) {
		return ""
	}
	code := strings.ToUpper(strings.TrimSpace(s[idx+1:]))
	if code == "" || code == "X" {
		return ""
	}
	return code
}

func cleanCountyName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	for _, suffix := range []string{" county", " parish"} {
		if strings.HasSuffix(lower, suffix) {
			s = strings.TrimSpace(s[:len(s)-len(suffix)])
			break
		}
	}
	return s
}

func propInt(props map[string]any, key string) int {
	if props == nil {
		return 0
	}
	val, ok := props[key]
	if !ok || val == nil {
		return 0
	}
	switch v := val.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		n, err := v.Int64()
		if err == nil {
			return int(n)
		}
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil {
			return n
		}
	}
	return 0
}

func propString(props map[string]any, key string) string {
	if props == nil {
		return ""
	}
	val, ok := props[key]
	if !ok || val == nil {
		return ""
	}
	s, ok := val.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}
