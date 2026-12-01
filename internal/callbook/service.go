// Package callbook resolves amateur radio callsign metadata from configured
// XML callbook providers (QRZ.com, HamQTH, QRZ.ru) with keyless Callook.info fallback.
package callbook

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/settings"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	providerQRZCom = "qrz_xml"
	providerHamQTH = "hamqth"
	providerQRZRu  = "qrzru_xml"

	sourceQRZCom  = "qrz.com"
	sourceHamQTH  = "hamqth"
	sourceQRZRu   = "qrz.ru"
	sourceCallook = "callook.info"

	ownerTypeUser = "user"
)

// providerPriority defines the order in which configured callbook providers are queried.
var providerPriority = []string{
	providerQRZCom,
	providerHamQTH,
	providerQRZRu,
}

// ErrNotFound reports that no callbook provider returned a record for the callsign.
var ErrNotFound = errors.New("callbook: callsign not found")

// Result holds normalized operator and station metadata returned by a callbook lookup.
type Result struct {
	Callsign string `json:"callsign"`
	Name     string `json:"name"`
	QTH      string `json:"qth"`
	Grid     string `json:"grid"`
	State    string `json:"state"`
	County   string `json:"county"`
	Country  string `json:"country"`
	DXCC     int    `json:"dxcc"`
	CQZone   int    `json:"cq_zone"`
	ITUZone  int    `json:"itu_zone"`
	Email    string `json:"email"`
	QSLInfo  string `json:"qsl_info"`
	ImageURL string `json:"image_url"`
	Source   string `json:"source"`
}

type sessionKey struct {
	provider string
	username string
}

type cachedResult struct {
	result    Result
	expiresAt time.Time
}

// Service performs callsign lookups across configured user callbook accounts
// and falls back to the keyless Callook.info API.
type Service struct {
	db         *gorm.DB
	httpClient *http.Client
	settings   *settings.Service
	logger     *slog.Logger

	mu       sync.RWMutex
	sessions map[sessionKey]string
	cache    map[string]cachedResult
}

// NewService constructs a callbook Service using the shared injected *http.Client.
func NewService(db *gorm.DB, httpClient *http.Client, settingsSvc *settings.Service, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db:         db,
		httpClient: httpClient,
		settings:   settingsSvc,
		logger:     logger,
		sessions:   make(map[sessionKey]string),
		cache:      make(map[string]cachedResult),
	}
}

// Lookup resolves callsign metadata for userID by querying configured XML callbook
// providers in priority order (qrz_xml -> hamqth -> qrzru_xml) and falling back
// to Callook.info when no configured provider matches.
func (s *Service) Lookup(ctx context.Context, userID, rawCall string) (Result, error) {
	if s.httpClient == nil {
		return Result{}, errors.New("callbook: http client is required")
	}

	parsed := radio.ParseCallsign(rawCall)
	call := parsed.Base
	if call == "" {
		call = parsed.Normalized
	}
	if call == "" {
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

	cacheKey := userID + ":" + call
	if ttlSec > 0 {
		s.mu.RLock()
		entry, ok := s.cache[cacheKey]
		s.mu.RUnlock()
		if ok && time.Now().Before(entry.expiresAt) {
			s.logger.DebugContext(ctx, "callbook cache hit", "callsign", call, "source", entry.result.Source)
			return entry.result, nil
		}
		s.logger.DebugContext(ctx, "callbook cache miss", "callsign", call)
	}

	accounts, err := s.loadUserAccounts(ctx, userID)
	if err != nil {
		return Result{}, err
	}

	byProvider := make(map[string]model.ProviderAccount, len(accounts))
	for _, acct := range accounts {
		if acct.Username == "" || acct.Secret == "" {
			continue
		}
		if _, exists := byProvider[acct.Provider]; !exists {
			byProvider[acct.Provider] = acct
		}
	}

	storeCache := func(r Result) Result {
		if ttlSec > 0 {
			s.mu.Lock()
			s.cache[cacheKey] = cachedResult{
				result:    r,
				expiresAt: time.Now().Add(time.Duration(ttlSec) * time.Second),
			}
			s.mu.Unlock()
		}
		return r
	}

	for _, name := range order {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "callook":
			res, err := s.lookupCallook(ctx, call)
			if err == nil {
				return storeCache(res), nil
			}
			if !errors.Is(err, ErrNotFound) && ctx.Err() == nil {
				s.logger.WarnContext(ctx, "callook fallback lookup failed", "callsign", call, "error", err)
			}
		case "qrz", "qrz_xml", "hamqth", "qrzru", "qrzru_xml":
			provKey := providerQRZCom
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "hamqth":
				provKey = providerHamQTH
			case "qrzru", "qrzru_xml":
				provKey = providerQRZRu
			}
			acct, ok := byProvider[provKey]
			if !ok {
				continue
			}
			res, err := s.lookupProvider(ctx, acct, call)
			if err == nil {
				return storeCache(res), nil
			}
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			s.logger.WarnContext(ctx, "callbook provider lookup failed",
				"provider", provKey,
				"callsign", call,
				"error", err,
			)
		}
	}

	return Result{}, ErrNotFound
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

func (s *Service) getSession(provider, username string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key, ok := s.sessions[sessionKey{provider: provider, username: username}]
	return key, ok && key != ""
}

func (s *Service) setSession(provider, username, key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[sessionKey{provider: provider, username: username}] = key
}

func (s *Service) clearSession(provider, username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, sessionKey{provider: provider, username: username})
}
