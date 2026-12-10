// Package callbook resolves amateur radio callsign metadata from configured
// XML callbook providers (QRZ.com, HamQTH, QRZ.ru) with keyless Callook.info fallback.
package callbook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/refdata"
	"github.com/user00265/signalbook/internal/settings"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	providerQRZCom = "qrz_xml"
	providerHamQTH = "hamqth"
	providerQRZRu  = "qrzru_xml"

	sourceQRZCom  = "QRZ.com"
	sourceHamQTH  = "HamQTH"
	sourceQRZRu   = "QRZ.ru"
	sourceCallook = "Callook.info"

	ownerTypeUser   = "user"
	redisKeyPrefix  = "signalbook:callbook:"
	reapMinInterval = 15 * time.Minute
	sessionTTL      = 55 * time.Minute
)

// providerPriority defines the order in which configured callbook providers are queried.
var providerPriority = []string{
	providerQRZCom,
	providerHamQTH,
	providerQRZRu,
}

// ErrNotFound reports that no callbook provider returned a record for the callsign.
var ErrNotFound = errors.New("callbook: callsign not found")

// ErrProvidersUnavailable reports that every attempted callbook provider failed transiently.
var ErrProvidersUnavailable = errors.New("callbook: all upstream providers failed")

// LookupOptions controls optional behavior for a callbook lookup.
type LookupOptions struct {
	// Force invalidates and bypasses any cached entry for the callsign,
	// querying configured providers sequentially and refreshing the cache.
	Force bool
}

// Result holds normalized operator and station metadata returned by a callbook lookup.
type Result struct {
	Callsign    string     `json:"callsign"`
	Name        string     `json:"name"`
	QTH         string     `json:"qth"`
	Grid        string     `json:"grid"`
	State       string     `json:"state"`
	County      string     `json:"county"`
	Country     string     `json:"country"`
	CountryCode string     `json:"country_code"`
	DXCC        int        `json:"dxcc"`
	CQZone      int        `json:"cq_zone"`
	ITUZone     int        `json:"itu_zone"`
	IOTA        string     `json:"iota,omitempty"`
	DOK         string     `json:"dok,omitempty"`
	Lat         *float64   `json:"lat,omitempty"`
	Lon         *float64   `json:"lon,omitempty"`
	Email       string     `json:"email"`
	QSLInfo     string     `json:"qsl_info"`
	ImageURL    string     `json:"image_url"`
	Source      string     `json:"source"`
	FetchedAt   *time.Time `json:"fetched_at,omitempty"`
	Warnings    []string   `json:"warnings,omitempty"`
}

type sessionKey struct {
	provider string
	username string
}

type sessionEntry struct {
	key       string
	expiresAt time.Time
	warnings  []string
}

// Service performs callsign lookups across configured user callbook accounts
// and falls back to the keyless Callook.info API. Results are cached in
// Redis/Valkey (with native TTL) when configured, or in the database
// callbook_cache table with automatic expiry reaping.
type Service struct {
	db         *gorm.DB
	redis      *redis.Client
	httpClient *http.Client
	settings   *settings.Service
	refdata    *refdata.Service
	version    string
	logger     *slog.Logger

	mu        sync.RWMutex
	sessions  map[sessionKey]sessionEntry
	authLocks map[sessionKey]*sync.Mutex
	lastReap  time.Time
}

// NewService constructs a callbook Service using the shared injected *http.Client.
// redisClient is optional; when nil, callbook caching falls back to the SQL database.
func NewService(db *gorm.DB, redisClient *redis.Client, httpClient *http.Client, settingsSvc *settings.Service, refData *refdata.Service, version string, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	version = strings.TrimSpace(version)
	if version == "" {
		version = "dev"
	}
	return &Service{
		db:         db,
		redis:      redisClient,
		httpClient: httpClient,
		settings:   settingsSvc,
		refdata:    refData,
		version:    version,
		logger:     logger,
		sessions:   make(map[sessionKey]sessionEntry),
		authLocks:  make(map[sessionKey]*sync.Mutex),
	}
}

func (s *Service) agentString() string {
	return "signalbook/" + s.version
}

// Lookup resolves callsign metadata for userID by querying configured XML callbook
// providers in priority order (qrz_xml -> hamqth -> qrzru_xml) and falling back
// to Callook.info when no configured provider matches.
//
// Lookup queries the exact normalized callsign first (supporting per-alias records
// such as KF0ACN/KP4). If no exact alias exists for a modified callsign, it falls
// back to the base callsign, keeping operator metadata while clearing home location
// fields for location-changing or away-from-home modifiers.
func (s *Service) Lookup(ctx context.Context, userID, rawCall string, opts ...LookupOptions) (Result, error) {
	if s.httpClient == nil {
		return Result{}, errors.New("callbook: http client is required")
	}

	var opt LookupOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	parsed := callsign.ParseCallsign(rawCall)
	fullCall := parsed.Normalized
	if fullCall == "" {
		return Result{}, ErrNotFound
	}

	ttlSec := 0
	order := []string{"qrz", "hamqth", "qrzru", "callook"}
	if s.settings != nil {
		if appCfg, err := s.settings.Load(ctx); err == nil {
			ttlSec = appCfg.CallbookCacheTTLSec
			if len(appCfg.CallbookOrder) > 0 {
				order = appCfg.CallbookOrder
			}
		}
	}
	if s.db != nil && userID != "" {
		var u model.User
		if err := s.db.WithContext(ctx).Select("preferences_json").Where("id = ?", userID).First(&u).Error; err == nil {
			prefs := model.ParseUserPreferences(u.PreferencesJSON)
			if len(prefs.CallbookOrder) > 0 {
				order = prefs.CallbookOrder
			}
		}
	}

	accounts, err := s.loadUserAccounts(ctx, userID)
	if err != nil {
		return Result{}, err
	}

	byProvider := make(map[string]model.ProviderAccount, len(accounts))
	for _, acct := range accounts {
		if strings.TrimSpace(acct.Secret) == "" {
			continue
		}
		isHamQTHKey := acct.Provider == providerHamQTH && isHamQTHAPIKey(acct.Secret)
		if strings.TrimSpace(acct.Username) == "" && !isHamQTHKey {
			continue
		}
		if _, exists := byProvider[acct.Provider]; !exists {
			byProvider[acct.Provider] = acct
		}
	}

	cacheKey := fullCall
	if opt.Force {
		s.deleteCached(ctx, cacheKey)
		s.logger.DebugContext(ctx, "callbook cache invalidated (forced lookup)", "callsign", fullCall)
	} else if ttlSec > 0 {
		if cached, ok := s.getCached(ctx, cacheKey); ok {
			s.logger.DebugContext(ctx, "callbook cache hit", "callsign", fullCall, "source", cached.Source)
			s.enrichCountryCode(ctx, &cached)
			cached.Warnings = disabledWarningsBeforeSource(order, byProvider, cached.Source)
			return cached, nil
		}
		s.logger.DebugContext(ctx, "callbook cache miss", "callsign", fullCall)
	}

	storeCache := func(r Result, warnList []string) Result {
		s.enrichCountryCode(ctx, &r)
		providerWarnings := r.Warnings
		now := time.Now().UTC()
		r.FetchedAt = &now
		if ttlSec > 0 {
			toStore := r
			toStore.Warnings = nil
			s.setCached(ctx, cacheKey, toStore, time.Duration(ttlSec)*time.Second)
		}
		r.Warnings = mergeWarnings(warnList, providerWarnings)
		return r
	}

	// Step 1: exact-alias lookup using the full normalized callsign.
	res, warnings, err := s.lookupExact(ctx, order, byProvider, fullCall)
	if err == nil {
		res.Grid = sanitizeGrid(res.Grid)
		return storeCache(res, warnings), nil
	}
	if errors.Is(err, ErrProvidersUnavailable) {
		return Result{Warnings: warnings}, err
	}
	if !errors.Is(err, ErrNotFound) {
		return Result{}, err
	}

	// Step 2: modifier-aware base callsign fallback when no exact alias exists.
	if parsed.HasModifier() && parsed.Base != "" && parsed.Base != fullCall {
		baseRes, baseWarnings, baseErr := s.lookupExact(ctx, order, byProvider, parsed.Base)
		warnings = mergeWarnings(warnings, baseWarnings)
		if baseErr == nil {
			baseRes.Callsign = fullCall
			baseRes.Grid = sanitizeGrid(baseRes.Grid)
			if parsed.HasLocationModifier() || parsed.HasPortableModifier() || parsed.IsMaritimeOrAero() {
				clearLocationFields(&baseRes)
			}
			return storeCache(baseRes, warnings), nil
		}
		if errors.Is(baseErr, ErrProvidersUnavailable) {
			return Result{Warnings: warnings}, baseErr
		}
		if !errors.Is(baseErr, ErrNotFound) {
			return Result{}, baseErr
		}
	}

	return Result{Warnings: warnings}, ErrNotFound
}

func (s *Service) lookupExact(
	ctx context.Context,
	order []string,
	byProvider map[string]model.ProviderAccount,
	call string,
) (Result, []string, error) {
	var (
		warnings           []string
		notFoundCount      int
		transientFailCount int
	)
	for _, name := range order {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "callook":
			res, err := s.lookupCallook(ctx, call)
			if err == nil {
				return res, warnings, nil
			}
			if errors.Is(err, errCallookSkipped) {
				continue
			}
			if errors.Is(err, ErrNotFound) {
				notFoundCount++
				continue
			}
			if ctx.Err() != nil {
				return Result{}, warnings, ctx.Err()
			}
			transientFailCount++
			var twErr *transientWarningError
			if errors.As(err, &twErr) {
				warnings = appendUniqueWarning(warnings, twErr.Message)
			}
			s.logger.WarnContext(ctx, "callook fallback lookup failed", "callsign", call, "error", err)
		case "qrz", "qrz_xml", "hamqth", "qrzru", "qrzru_xml":
			provKey := normalizeProviderKey(name)
			acct, ok := byProvider[provKey]
			if !ok {
				continue
			}
			if acct.Disabled {
				warnings = appendUniqueWarning(warnings, formatDisabledWarning(acct))
				continue
			}
			if acct.BlockedUntil != nil && acct.BlockedUntil.After(time.Now().UTC()) {
				warnings = appendUniqueWarning(warnings, formatCooldownWarning(acct))
				continue
			}
			res, err := s.lookupProvider(ctx, acct, call)
			if err == nil {
				return res, warnings, nil
			}
			if errors.Is(err, ErrNotFound) {
				notFoundCount++
				continue
			}
			if ctx.Err() != nil {
				return Result{}, warnings, ctx.Err()
			}
			var authErr *authError
			if errors.As(err, &authErr) {
				s.clearSession(provKey, acct.Username)
				s.disableAccount(ctx, acct, authErr)
				acct.Disabled = true
				acct.DisabledReason = authErr.Message
				acct.BlockedUntil = authErr.BlockedUntil
				byProvider[provKey] = acct
				warnings = appendUniqueWarning(warnings, formatDisabledWarning(acct))
				s.logger.WarnContext(ctx, "callbook account disabled after auth rejection",
					"provider", provKey,
					"account_id", acct.ID,
					"callsign", call,
					"reason", authErr.Message,
				)
				continue
			}
			transientFailCount++
			var twErr *transientWarningError
			if errors.As(err, &twErr) {
				if twErr.BlockedUntil != nil {
					until := twErr.BlockedUntil.UTC()
					s.setAccountBlockedUntil(ctx, acct, until)
					acct.BlockedUntil = &until
					byProvider[provKey] = acct
				}
				warnings = appendUniqueWarning(warnings, twErr.Message)
			}
			s.logger.WarnContext(ctx, "callbook provider lookup failed",
				"provider", provKey,
				"callsign", call,
				"error", err,
			)
		}
	}

	if transientFailCount > 0 && notFoundCount == 0 {
		return Result{}, warnings, ErrProvidersUnavailable
	}
	return Result{}, warnings, ErrNotFound
}

func (s *Service) enrichCountryCode(ctx context.Context, r *Result) {
	if r == nil {
		return
	}
	if r.CountryCode == "" && r.DXCC > 0 {
		r.CountryCode = refdata.DXCCCountryCode(r.DXCC)
	}
	if r.CountryCode == "" && s.refdata != nil && r.Callsign != "" {
		if entity, ok := s.refdata.LookupDXCC(ctx, r.Callsign, time.Now().UTC()); ok {
			if r.DXCC == 0 && entity.ADIF > 0 {
				r.DXCC = entity.ADIF
			}
			if r.Country == "" && entity.Name != "" {
				r.Country = entity.Name
			}
			if entity.CountryCode != "" {
				r.CountryCode = entity.CountryCode
			} else if entity.ADIF > 0 {
				r.CountryCode = refdata.DXCCCountryCode(entity.ADIF)
			}
		}
	}
}

func clearLocationFields(r *Result) {
	r.Grid = ""
	r.QTH = ""
	r.State = ""
	r.County = ""
	r.Country = ""
	r.CountryCode = ""
	r.DXCC = 0
	r.CQZone = 0
	r.ITUZone = 0
	r.IOTA = ""
	r.DOK = ""
	r.Lat = nil
	r.Lon = nil
}

// ClearSession removes any cached upstream session token for a callbook account.
func (s *Service) ClearSession(provider, username string) {
	s.clearSession(provider, username)
}

func (s *Service) disableAccount(ctx context.Context, acct model.ProviderAccount, ae *authError) {
	if s.db == nil || acct.ID == "" || ae == nil {
		return
	}
	now := time.Now().UTC()
	updates := map[string]any{
		"disabled":        true,
		"disabled_reason": ae.Message,
		"disabled_at":     &now,
		"blocked_until":   ae.BlockedUntil,
		"updated_at":      now,
	}
	if err := s.db.WithContext(ctx).
		Model(&model.ProviderAccount{}).
		Where("id = ?", acct.ID).
		Select("disabled", "disabled_reason", "disabled_at", "blocked_until", "updated_at").
		Updates(updates).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to persist callbook account disable state",
			"account_id", acct.ID,
			"provider", acct.Provider,
			"error", err,
		)
	}
}

func (s *Service) setAccountBlockedUntil(ctx context.Context, acct model.ProviderAccount, until time.Time) {
	if s.db == nil || acct.ID == "" || until.IsZero() {
		return
	}
	ts := until.UTC()
	now := time.Now().UTC()
	if err := s.db.WithContext(ctx).
		Model(&model.ProviderAccount{}).
		Where("id = ?", acct.ID).
		Select("blocked_until", "updated_at").
		Updates(map[string]any{
			"blocked_until": &ts,
			"updated_at":    now,
		}).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to persist callbook account blocked_until",
			"account_id", acct.ID,
			"provider", acct.Provider,
			"error", err,
		)
	}
}

func normalizeProviderKey(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "hamqth":
		return providerHamQTH
	case "qrzru", "qrzru_xml":
		return providerQRZRu
	default:
		return providerQRZCom
	}
}

func providerDisplayName(provider string) string {
	switch provider {
	case providerQRZCom:
		return sourceQRZCom
	case providerHamQTH:
		return sourceHamQTH
	case providerQRZRu:
		return sourceQRZRu
	default:
		return provider
	}
}

func formatCooldownWarning(acct model.ProviderAccount) string {
	name := providerDisplayName(acct.Provider)
	untilStr := acct.BlockedUntil.UTC().Format("2006-01-02 15:04 UTC")
	return fmt.Sprintf("%s is rate-limited until %s.", name, untilStr)
}

func formatDisabledWarning(acct model.ProviderAccount) string {
	name := providerDisplayName(acct.Provider)
	reason := strings.TrimSpace(acct.DisabledReason)
	if acct.BlockedUntil != nil {
		unblock := acct.BlockedUntil.UTC()
		if unblock.After(time.Now().UTC()) {
			untilStr := unblock.Format("2006-01-02 15:04 UTC")
			if reason != "" {
				return fmt.Sprintf("%s login disabled (%s). Blocked until %s. Update credentials in Settings → Callbook & Preferences.", name, reason, untilStr)
			}
			return fmt.Sprintf("%s login is disabled until %s. Update credentials in Settings → Callbook & Preferences.", name, untilStr)
		}
		if reason != "" {
			return fmt.Sprintf("%s login disabled (%s). Block has expired; re-enable or update credentials in Settings → Callbook & Preferences.", name, reason)
		}
		return fmt.Sprintf("%s login is disabled. Block has expired; re-enable or update credentials in Settings → Callbook & Preferences.", name)
	}
	if reason != "" {
		return fmt.Sprintf("%s login disabled (%s). Update credentials in Settings → Callbook & Preferences.", name, reason)
	}
	return fmt.Sprintf("%s login is disabled. Re-enable or update credentials in Settings → Callbook & Preferences.", name)
}

func appendUniqueWarning(existing []string, msg string) []string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return existing
	}
	for _, w := range existing {
		if w == msg {
			return existing
		}
	}
	return append(existing, msg)
}

func mergeWarnings(groups ...[]string) []string {
	var out []string
	for _, g := range groups {
		for _, msg := range g {
			out = appendUniqueWarning(out, msg)
		}
	}
	return out
}

func isHamQTHAPIKey(secret string) bool {
	return strings.HasPrefix(strings.TrimSpace(secret), "hqk_")
}

func disabledWarningsBeforeSource(order []string, byProvider map[string]model.ProviderAccount, source string) []string {
	var out []string
	for _, name := range order {
		lower := strings.ToLower(strings.TrimSpace(name))
		if lower == "callook" {
			if source == sourceCallook {
				break
			}
			continue
		}
		provKey := normalizeProviderKey(lower)
		if providerDisplayName(provKey) == source {
			break
		}
		if acct, ok := byProvider[provKey]; ok {
			if acct.Disabled {
				out = append(out, formatDisabledWarning(acct))
			} else if acct.BlockedUntil != nil && acct.BlockedUntil.After(time.Now().UTC()) {
				out = append(out, formatCooldownWarning(acct))
			}
		}
	}
	return out
}

func (s *Service) loadUserAccounts(ctx context.Context, userID string) ([]model.ProviderAccount, error) {
	if s.db == nil || userID == "" {
		return nil, nil
	}

	var accounts []model.ProviderAccount
	err := s.db.WithContext(ctx).
		Where("owner_type = ? AND owner_id = ? AND provider IN ?", ownerTypeUser, userID, providerPriority).
		Order("created_at ASC").
		Find(&accounts).Error
	if err != nil {
		return nil, fmt.Errorf("callbook: load provider accounts: %w", err)
	}
	return accounts, nil
}

func (s *Service) lookupProvider(ctx context.Context, acct model.ProviderAccount, call string) (Result, error) {
	switch acct.Provider {
	case providerQRZCom:
		return s.lookupQRZCom(ctx, acct.Username, acct.Secret, call)
	case providerHamQTH:
		return s.lookupHamQTH(ctx, acct.Username, acct.Secret, call)
	case providerQRZRu:
		return s.lookupQRZRu(ctx, acct.Username, acct.Secret, call)
	default:
		return Result{}, ErrNotFound
	}
}

func (s *Service) authLockFor(provider, username string) *sync.Mutex {
	k := sessionKey{provider: provider, username: username}
	s.mu.RLock()
	l, ok := s.authLocks[k]
	s.mu.RUnlock()
	if ok {
		return l
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok = s.authLocks[k]; ok {
		return l
	}
	l = &sync.Mutex{}
	s.authLocks[k] = l
	return l
}

func (s *Service) getSession(provider, username string) (sessionEntry, bool) {
	s.mu.RLock()
	entry, ok := s.sessions[sessionKey{provider: provider, username: username}]
	s.mu.RUnlock()
	if !ok || entry.key == "" {
		return sessionEntry{}, false
	}
	if !entry.expiresAt.IsZero() && !time.Now().UTC().Before(entry.expiresAt) {
		return sessionEntry{}, false
	}
	if len(entry.warnings) > 0 {
		copied := make([]string, len(entry.warnings))
		copy(copied, entry.warnings)
		entry.warnings = copied
	}
	return entry, true
}

func (s *Service) setSession(provider, username, key string, ttl time.Duration, warnings []string) sessionEntry {
	if ttl <= 0 {
		ttl = sessionTTL
	}
	var cloned []string
	if len(warnings) > 0 {
		cloned = make([]string, len(warnings))
		copy(cloned, warnings)
	}
	entry := sessionEntry{
		key:       key,
		expiresAt: time.Now().UTC().Add(ttl),
		warnings:  cloned,
	}
	s.mu.Lock()
	s.sessions[sessionKey{provider: provider, username: username}] = entry
	s.mu.Unlock()
	return entry
}

func (s *Service) clearSession(provider, username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sessionKey{provider: provider, username: username})
}

func (s *Service) getCached(ctx context.Context, cacheKey string) (Result, bool) {
	if s.redis != nil {
		raw, err := s.redis.Get(ctx, redisKeyPrefix+cacheKey).Bytes()
		if err == nil {
			var res Result
			if unmarshalErr := json.Unmarshal(raw, &res); unmarshalErr == nil {
				return res, true
			}
		} else if !errors.Is(err, redis.Nil) {
			s.logger.WarnContext(ctx, "callbook redis cache get failed", "cache_key", cacheKey, "error", err)
		}
		return Result{}, false
	}

	if s.db == nil {
		return Result{}, false
	}

	var row model.CallbookCache
	now := time.Now().UTC()
	if err := s.db.WithContext(ctx).
		Where("cache_key = ? AND expires_at > ?", cacheKey, now).
		First(&row).Error; err != nil {
		return Result{}, false
	}
	var res Result
	if err := json.Unmarshal([]byte(row.PayloadJSON), &res); err != nil {
		return Result{}, false
	}
	return res, true
}

func (s *Service) setCached(ctx context.Context, cacheKey string, res Result, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return
	}

	if s.redis != nil {
		if err := s.redis.Set(ctx, redisKeyPrefix+cacheKey, raw, ttl).Err(); err != nil {
			s.logger.WarnContext(ctx, "callbook redis cache set failed", "cache_key", cacheKey, "error", err)
		}
		return
	}

	if s.db == nil {
		return
	}

	now := time.Now().UTC()
	entry := model.CallbookCache{
		CacheKey:    cacheKey,
		PayloadJSON: string(raw),
		ExpiresAt:   now.Add(ttl),
		UpdatedAt:   now,
	}
	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "cache_key"}},
			DoUpdates: clause.AssignmentColumns([]string{"payload_json", "expires_at", "updated_at"}),
		}).
		Create(&entry).Error; err != nil {
		s.logger.WarnContext(ctx, "callbook db cache upsert failed", "cache_key", cacheKey, "error", err)
		return
	}
	s.maybeReapExpired(ctx, now)
}

func (s *Service) deleteCached(ctx context.Context, cacheKey string) {
	if s.redis != nil {
		if err := s.redis.Del(ctx, redisKeyPrefix+cacheKey).Err(); err != nil {
			s.logger.WarnContext(ctx, "callbook redis cache delete failed", "cache_key", cacheKey, "error", err)
		}
		return
	}
	if s.db == nil {
		return
	}
	if err := s.db.WithContext(ctx).
		Where("cache_key = ?", cacheKey).
		Delete(&model.CallbookCache{}).Error; err != nil {
		s.logger.WarnContext(ctx, "callbook db cache delete failed", "cache_key", cacheKey, "error", err)
	}
}

func (s *Service) maybeReapExpired(ctx context.Context, now time.Time) {
	s.mu.Lock()
	if !s.lastReap.IsZero() && now.Sub(s.lastReap) < reapMinInterval {
		s.mu.Unlock()
		return
	}
	s.lastReap = now
	s.mu.Unlock()

	if _, err := s.ReapExpired(ctx); err != nil {
		s.logger.WarnContext(ctx, "failed to reap expired callbook cache rows", "error", err)
	}
}

// ReapExpired deletes expired entries from the SQL callbook_cache table.
// When Redis/Valkey is configured, key expiry is handled natively by Redis.
func (s *Service) ReapExpired(ctx context.Context) (int64, error) {
	if s.redis != nil || s.db == nil {
		return 0, nil
	}
	res := s.db.WithContext(ctx).
		Where("expires_at <= ?", time.Now().UTC()).
		Delete(&model.CallbookCache{})
	if res.Error != nil {
		return 0, fmt.Errorf("callbook: reap expired cache: %w", res.Error)
	}
	return res.RowsAffected, nil
}
