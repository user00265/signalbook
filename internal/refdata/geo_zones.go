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

	"github.com/user00265/signalbook/internal/geo"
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

// GeoQuery specifies the known station attributes used to resolve geographic,
// zone, and DXCC metadata from synced local reference datasets.
type GeoQuery struct {
	Call    string
	Date    time.Time
	Grid    string
	POTARef string
	SOTARef string
	WWFFRef string
}

// ResolvedGeo holds station geographic, zone, and DXCC metadata resolved
// purely from synced local reference datasets without external HTTP calls.
type ResolvedGeo struct {
	Grid        string
	Lat         float64
	Lon         float64
	HasPos      bool
	CQZone      int
	ITUZone     int
	State       string
	DXCC        int
	Country     string
	CountryCode string
	Continent   string
	MultiZone   bool
}

// HasZoneGeoJSON reports whether the requested zone GeoJSON dataset ("cq" or "itu")
// is synced in feed_caches and contains at least one polygon feature.
func (s *Service) HasZoneGeoJSON(ctx context.Context, zoneType string) bool {
	if s == nil || s.db == nil {
		return false
	}
	feedKey, _, ok := zoneFeedSpec(zoneType)
	if !ok {
		return false
	}
	features, err := s.loadGeoFeatures(ctx, feedKey)
	return err == nil && len(features) > 0
}

// LookupZoneFromGrid resolves the exact CQ or ITU zone integer for a Maidenhead
// grid locator using cached GeoJSON polygons from feed_caches (zero external HTTP).
// Rejects invalid grids and QRZ's AA00/AA00aa placeholder.
func (s *Service) LookupZoneFromGrid(ctx context.Context, grid, zoneType string) (int, bool) {
	if s == nil {
		return 0, false
	}
	_, lat, lon, ok := parseUsableGrid(grid)
	if !ok {
		return 0, false
	}
	feedKey, propKey, ok := zoneFeedSpec(zoneType)
	if !ok {
		return 0, false
	}
	return s.lookupZoneAtCoords(ctx, lat, lon, feedKey, propKey)
}

// ResolveStationGeo resolves station geographic, zone, and DXCC metadata from
// synced local reference datasets with strict priority:
//  1. Activity references (POTA, SOTA, WWFF) -> Grid, Lat, Lon, State, DXCC.
//  2. Valid Maidenhead grid (or coordinates from activity ref) -> CQ/ITU zones
//     and Admin-1 state/country from cached GeoJSON polygons.
//  3. Date-aware ClubLog cty.xml DXCC lookup -> DXCC, Country, CountryCode,
//     Continent, Lat/Lon, and zones (only when not already resolved from grid
//     and never stamping entity defaults for multi-zone entities).
func (s *Service) ResolveStationGeo(ctx context.Context, q GeoQuery) ResolvedGeo {
	var res ResolvedGeo
	if s == nil {
		return res
	}

	if g, lat, lon, ok := parseUsableGrid(q.Grid); ok {
		res.Grid = g
		res.Lat = lat
		res.Lon = lon
		res.HasPos = true
	}

	// 1. Activity references (POTA, SOTA, WWFF).
	for _, item := range []struct {
		kind string
		ref  string
	}{
		{kind: "pota", ref: q.POTARef},
		{kind: "sota", ref: q.SOTARef},
		{kind: "wwff", ref: q.WWFFRef},
	} {
		if strings.TrimSpace(item.ref) == "" {
			continue
		}
		if ar, ok := s.LookupActivityRef(ctx, item.kind, item.ref); ok {
			if res.Grid == "" {
				if g, lat, lon, gok := parseUsableGrid(ar.Grid); gok {
					res.Grid = g
					res.Lat = lat
					res.Lon = lon
					res.HasPos = true
				}
			}
			if !res.HasPos && ar.HasPos {
				res.Lat = ar.Lat
				res.Lon = ar.Lon
				res.HasPos = true
			}
			if res.State == "" && ar.State != "" {
				res.State = ar.State
			}
			if res.DXCC == 0 && ar.DXCC > 0 {
				res.DXCC = ar.DXCC
			}
			break
		}
	}

	// 2. Cached GeoJSON polygons (CQ zones, ITU zones, Admin-1 boundaries).
	if res.HasPos {
		if z, ok := s.lookupZoneAtCoords(ctx, res.Lat, res.Lon, cqZonesFeedKey, "cq_zone_number"); ok {
			res.CQZone = z
		}
		if z, ok := s.lookupZoneAtCoords(ctx, res.Lat, res.Lon, ituZonesFeedKey, "itu_zone_number"); ok {
			res.ITUZone = z
		}
		if adminFeatures, err := s.loadGeoFeatures(ctx, admin1FeedKey); err == nil {
			if props, hit := geo.FindGeoFeature(adminFeatures, res.Lat, res.Lon); hit {
				state, cc := extractAdmin1Props(props)
				if res.State == "" && state != "" {
					res.State = state
				}
				if res.CountryCode == "" && cc != "" {
					res.CountryCode = strings.ToLower(cc)
				}
			}
		}
	}

	// 3. Date-aware synced ClubLog cty.xml lookup.
	if strings.TrimSpace(q.Call) != "" {
		if dx, ok := s.LookupDXCC(ctx, q.Call, q.Date); ok {
			if res.DXCC == 0 && dx.ADIF > 0 {
				res.DXCC = dx.ADIF
			}
			if res.Country == "" {
				res.Country = dx.Name
			}
			if res.CountryCode == "" && dx.CountryCode != "" {
				res.CountryCode = dx.CountryCode
			}
			if res.Continent == "" {
				res.Continent = dx.Continent
			}
			res.MultiZone = dx.MultiZone
			if !res.HasPos && (dx.Lat != 0 || dx.Lon != 0) {
				res.Lat = dx.Lat
				res.Lon = dx.Lon
				res.HasPos = true
			}
			if res.CQZone == 0 && dx.CQZone > 0 {
				res.CQZone = dx.CQZone
			}
			if res.ITUZone == 0 && dx.ITUZone > 0 {
				res.ITUZone = dx.ITUZone
			}
		}
	}

	if res.DXCC > 0 && res.CountryCode == "" {
		res.CountryCode = DXCCCountryCode(res.DXCC)
	}
	return res
}

func (s *Service) lookupZoneAtCoords(ctx context.Context, lat, lon float64, feedKey, propKey string) (int, bool) {
	features, err := s.loadGeoFeatures(ctx, feedKey)
	if err != nil {
		return 0, false
	}
	props, hit := geo.FindGeoFeature(features, lat, lon)
	if !hit {
		return 0, false
	}
	zone := propInt(props, propKey)
	if zone <= 0 {
		return 0, false
	}
	return zone, true
}

func zoneFeedSpec(zoneType string) (feedKey, propKey string, ok bool) {
	switch strings.ToLower(strings.TrimSpace(zoneType)) {
	case "cq", "cq_zone", "cq_zones":
		return cqZonesFeedKey, "cq_zone_number", true
	case "itu", "itu_zone", "itu_zones":
		return ituZonesFeedKey, "itu_zone_number", true
	default:
		return "", "", false
	}
}

func parseUsableGrid(raw string) (grid string, lat, lon float64, ok bool) {
	g := strings.ToUpper(strings.TrimSpace(raw))
	if len(g) < 4 {
		return "", 0, 0, false
	}
	// Reject QRZ's AA00 / AA00aa placeholder grid.
	if strings.HasPrefix(g, "AA00") {
		return "", 0, 0, false
	}
	if len(g) >= 6 {
		if lat, lon, valid := geo.GridToLatLon(g[:6]); valid {
			return g[:6], lat, lon, true
		}
	}
	if lat, lon, valid := geo.GridToLatLon(g[:4]); valid {
		return g[:4], lat, lon, true
	}
	return "", 0, 0, false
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

	features, err := geo.ParseGeoJSON(raw)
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
	lat, lon, ok := geo.GridToLatLon(grid)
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
		if props, hit := geo.FindGeoFeature(cqFeatures, lat, lon); hit {
			res.CQZone = propInt(props, "cq_zone_number")
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) && s.logger != nil {
		s.logger.WarnContext(ctx, "failed to load cached CQ zones GeoJSON", "error", err)
	}

	if ituFeatures, err := s.loadGeoFeatures(ctx, ituZonesFeedKey); err == nil {
		if props, hit := geo.FindGeoFeature(ituFeatures, lat, lon); hit {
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
			if props, hit := geo.FindGeoFeature(adminFeatures, lat, lon); hit {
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
		res.DXCC = DXCCFromCountryCode(res.CountryCode, res.State, lat, lon)
	}

	if ctx.Err() == nil {
		s.putCachedGridLookup(grid, res)
	}

	return res, nil
}

func (s *Service) loadGeoFeatures(ctx context.Context, feedKey string) ([]geo.GeoFeature, error) {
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

	features, err := geo.ParseGeoJSON([]byte(cache.Payload))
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
