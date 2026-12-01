// Package settings manages instance-wide application settings, encrypted
// instance secrets, enabled ADIF modes, and contest definitions.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	// DefaultMapTileURL is the default raster tile URL template for QSO and grid maps.
	DefaultMapTileURL = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	// DefaultMapAttribution is the default attribution string for map tiles.
	DefaultMapAttribution = "© OpenStreetMap contributors"
	// DefaultMapSubdomains is the default subdomain set for tiled map servers.
	DefaultMapSubdomains = "abc"
	// DefaultHamsOfNoteURL is the default Hams of Note feed URL.
	DefaultHamsOfNoteURL = "https://ham2k.com/data/hams-of-note.txt"

	secretKeySMTPPassword = "smtp_password"
)

// AppSettings holds all runtime instance-wide settings stored in the database.
type AppSettings struct {
	// General & Security
	OpenRegistration    bool     `json:"open_registration"`
	LocalAuthEnabled    bool     `json:"local_auth_enabled"`
	MaxLoginAttempts    int      `json:"max_login_attempts"`
	LockoutMinutes      int      `json:"lockout_minutes"`
	DefaultUnits        string   `json:"default_units"`
	DefaultDateFormat   string   `json:"default_date_format"`
	CallbookOrder       []string `json:"callbook_order"`
	CallbookCacheTTLSec int      `json:"callbook_cache_ttl_sec"`

	// Feature Toggles
	EnableDCL              bool `json:"enable_dcl"`
	EnableClubStations     bool `json:"enable_club_stations"`
	EnableEQSLMassDownload bool `json:"enable_eqsl_massdownload"`
	EnableVersionCheck     bool `json:"enable_version_check"`
	EnableOQRS             bool `json:"enable_oqrs"`

	// Appearance
	DefaultPalette   string `json:"default_palette"`
	ShowDashboardMap bool   `json:"show_dashboard_map"`
	EnablePublicMaps bool   `json:"enable_public_maps"`

	// Email (SMTP)
	EmailEnabled    bool   `json:"email_enabled"`
	SMTPHost        string `json:"smtp_host"`
	SMTPPort        int    `json:"smtp_port"`
	SMTPEncryption  string `json:"smtp_encryption"`
	SMTPUsername    string `json:"smtp_username"`
	SMTPPassword    string `json:"smtp_password,omitempty"`
	SMTPPasswordSet bool   `json:"smtp_password_set"`
	EmailFromName   string `json:"email_from_name"`
	EmailFromAddr   string `json:"email_from_address"`

	// Maptiles
	MapTileURL     string `json:"map_tile_url"`
	MapAttribution string `json:"map_attribution"`
	MapSubdomains  string `json:"map_subdomains"`

	// DXCluster
	DXCacheURL    string `json:"dxcache_url"`
	DXMaxAgeMins  int    `json:"dxcluster_maxage"`
	DXDEContinent string `json:"dxcluster_decont"`

	// Hams of Note
	HamsOfNoteURL string `json:"hams_of_note_url"`
}

// Defaults returns the baseline instance settings before DB overrides are applied.
func Defaults() AppSettings {
	return AppSettings{
		OpenRegistration:       false,
		LocalAuthEnabled:       true,
		MaxLoginAttempts:       5,
		LockoutMinutes:         15,
		DefaultUnits:           "km",
		DefaultDateFormat:      "YYYY-MM-DD",
		CallbookOrder:          []string{"qrz", "hamqth", "qrzru", "callook"},
		CallbookCacheTTLSec:    86400,
		EnableDCL:              true,
		EnableClubStations:     true,
		EnableEQSLMassDownload: false,
		EnableVersionCheck:     true,
		EnableOQRS:             true,
		DefaultPalette:         "primer",
		ShowDashboardMap:       true,
		EnablePublicMaps:       false,
		EmailEnabled:           false,
		SMTPPort:               587,
		SMTPEncryption:         "starttls",
		EmailFromName:          "Signal Book",
		MapTileURL:             DefaultMapTileURL,
		MapAttribution:         DefaultMapAttribution,
		MapSubdomains:          DefaultMapSubdomains,
		DXMaxAgeMins:           60,
		DXDEContinent:          "NA",
		HamsOfNoteURL:          DefaultHamsOfNoteURL,
	}
}

// DefaultContests returns a baseline list of well-known amateur radio contests.
func DefaultContests() []model.AppContest {
	items := []struct {
		id   string
		name string
	}{
		{"CQ-WW-CW", "CQ World Wide DX Contest (CW)"},
		{"CQ-WW-SSB", "CQ World Wide DX Contest (SSB)"},
		{"CQ-WW-RTTY", "CQ World Wide DX Contest (RTTY)"},
		{"CQ-WPX-CW", "CQ World Wide WPX Contest (CW)"},
		{"CQ-WPX-SSB", "CQ World Wide WPX Contest (SSB)"},
		{"ARRL-DX-CW", "ARRL International DX Contest (CW)"},
		{"ARRL-DX-SSB", "ARRL International DX Contest (SSB)"},
		{"ARRL-FD", "ARRL Field Day"},
		{"ARRL-SS-CW", "ARRL November Sweepstakes (CW)"},
		{"ARRL-SS-SSB", "ARRL November Sweepstakes (SSB)"},
		{"WFD", "Winter Field Day"},
		{"IARU-HF", "IARU HF World Championship"},
		{"NAQP-CW", "North American QSO Party (CW)"},
		{"NAQP-SSB", "North American QSO Party (SSB)"},
		{"NAQP-RTTY", "North American QSO Party (RTTY)"},
		{"ARRL-VHF-JAN", "ARRL January VHF Contest"},
		{"ARRL-VHF-JUN", "ARRL June VHF Contest"},
		{"POTA", "Parks on the Air"},
		{"SOTA", "Summits on the Air"},
	}
	out := make([]model.AppContest, 0, len(items))
	for _, item := range items {
		out = append(out, model.AppContest{
			ADIFID:  item.id,
			Name:    item.name,
			Enabled: true,
		})
	}
	return out
}

// Service reads and writes instance settings, encrypted secrets, modes, and contests.
type Service struct {
	db *gorm.DB
}

// NewService constructs a settings service backed by gormDB (may be nil in demo mode).
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// Load returns the current instance settings merged over Defaults().
// SMTPPassword is always empty on Load; SMTPPasswordSet indicates whether one is stored.
func (s *Service) Load(ctx context.Context) (AppSettings, error) {
	cfg := Defaults()
	if s == nil || s.db == nil {
		return cfg, nil
	}

	var rows []model.InstanceSetting
	if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
		return cfg, fmt.Errorf("settings: load instance_settings: %w", err)
	}

	kv := make(map[string]string, len(rows))
	for _, r := range rows {
		kv[r.Key] = r.Value
	}

	applyBool(kv, "open_registration", &cfg.OpenRegistration)
	applyBool(kv, "local_auth_enabled", &cfg.LocalAuthEnabled)
	applyInt(kv, "max_login_attempts", &cfg.MaxLoginAttempts)
	applyInt(kv, "lockout_minutes", &cfg.LockoutMinutes)
	applyString(kv, "default_units", &cfg.DefaultUnits)
	applyString(kv, "default_date_format", &cfg.DefaultDateFormat)
	applyStringSlice(kv, "callbook_order", &cfg.CallbookOrder)
	applyInt(kv, "callbook_cache_ttl_sec", &cfg.CallbookCacheTTLSec)

	applyBool(kv, "enable_dcl", &cfg.EnableDCL)
	applyBool(kv, "enable_club_stations", &cfg.EnableClubStations)
	applyBool(kv, "enable_eqsl_massdownload", &cfg.EnableEQSLMassDownload)
	applyBool(kv, "enable_version_check", &cfg.EnableVersionCheck)
	applyBool(kv, "enable_oqrs", &cfg.EnableOQRS)

	applyString(kv, "default_palette", &cfg.DefaultPalette)
	applyBool(kv, "show_dashboard_map", &cfg.ShowDashboardMap)
	applyBool(kv, "enable_public_maps", &cfg.EnablePublicMaps)

	applyBool(kv, "email_enabled", &cfg.EmailEnabled)
	applyString(kv, "smtp_host", &cfg.SMTPHost)
	applyInt(kv, "smtp_port", &cfg.SMTPPort)
	applyString(kv, "smtp_encryption", &cfg.SMTPEncryption)
	applyString(kv, "smtp_username", &cfg.SMTPUsername)
	applyString(kv, "email_from_name", &cfg.EmailFromName)
	applyString(kv, "email_from_address", &cfg.EmailFromAddr)

	applyString(kv, "map_tile_url", &cfg.MapTileURL)
	applyString(kv, "map_attribution", &cfg.MapAttribution)
	applyString(kv, "map_subdomains", &cfg.MapSubdomains)

	applyString(kv, "dxcache_url", &cfg.DXCacheURL)
	applyInt(kv, "dxcluster_maxage", &cfg.DXMaxAgeMins)
	applyString(kv, "dxcluster_decont", &cfg.DXDEContinent)

	applyString(kv, "hams_of_note_url", &cfg.HamsOfNoteURL)

	var secretCount int64
	if err := s.db.WithContext(ctx).Model(&model.InstanceSecret{}).
		Where(clause.Eq{Column: "key", Value: secretKeySMTPPassword}).
		Count(&secretCount).Error; err == nil {
		cfg.SMTPPasswordSet = secretCount > 0
	}

	return cfg, nil
}

// SMTPPassword returns the decrypted SMTP password from instance_secrets, or "" if unset.
func (s *Service) SMTPPassword(ctx context.Context) (string, error) {
	if s == nil || s.db == nil {
		return "", nil
	}
	var sec model.InstanceSecret
	err := s.db.WithContext(ctx).Where(clause.Eq{Column: "key", Value: secretKeySMTPPassword}).First(&sec).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", fmt.Errorf("settings: load smtp password: %w", err)
	}
	return sec.Value, nil
}

// Validate normalizes and checks an AppSettings value.
func Validate(cfg *AppSettings) error {
	if cfg.MaxLoginAttempts < 0 || cfg.MaxLoginAttempts > 100 {
		return errors.New("max_login_attempts must be between 0 and 100")
	}
	if cfg.LockoutMinutes < 1 || cfg.LockoutMinutes > 1440 {
		return errors.New("lockout_minutes must be between 1 and 1440")
	}
	cfg.DefaultUnits = strings.ToLower(strings.TrimSpace(cfg.DefaultUnits))
	if cfg.DefaultUnits != "km" && cfg.DefaultUnits != "mi" {
		return fmt.Errorf("invalid default_units %q: must be km or mi", cfg.DefaultUnits)
	}
	switch strings.TrimSpace(cfg.DefaultDateFormat) {
	case "YYYY-MM-DD", "DD/MM/YYYY", "MM/DD/YYYY":
		cfg.DefaultDateFormat = strings.TrimSpace(cfg.DefaultDateFormat)
	default:
		return fmt.Errorf("invalid default_date_format %q", cfg.DefaultDateFormat)
	}
	if cfg.CallbookCacheTTLSec < 0 || cfg.CallbookCacheTTLSec > 30*86400 {
		return errors.New("callbook_cache_ttl_sec must be between 0 and 2592000")
	}
	cfg.DefaultPalette = strings.ToLower(strings.TrimSpace(cfg.DefaultPalette))
	switch cfg.DefaultPalette {
	case "primer", "slate", "amber", "high-contrast":
	default:
		return fmt.Errorf("invalid default_palette %q", cfg.DefaultPalette)
	}
	if cfg.SMTPPort < 1 || cfg.SMTPPort > 65535 {
		return errors.New("smtp_port must be between 1 and 65535")
	}
	cfg.SMTPEncryption = strings.ToLower(strings.TrimSpace(cfg.SMTPEncryption))
	switch cfg.SMTPEncryption {
	case "starttls", "tls", "none":
	default:
		return fmt.Errorf("invalid smtp_encryption %q: must be starttls, tls, or none", cfg.SMTPEncryption)
	}
	cfg.MapTileURL = strings.TrimSpace(cfg.MapTileURL)
	if cfg.MapTileURL == "" {
		cfg.MapTileURL = DefaultMapTileURL
	}
	cfg.MapAttribution = strings.TrimSpace(cfg.MapAttribution)
	if cfg.MapAttribution == "" {
		cfg.MapAttribution = DefaultMapAttribution
	}
	cfg.MapSubdomains = strings.TrimSpace(cfg.MapSubdomains)
	if cfg.DXMaxAgeMins < 1 || cfg.DXMaxAgeMins > 1440 {
		return errors.New("dxcluster_maxage must be between 1 and 1440")
	}
	cfg.DXDEContinent = strings.ToUpper(strings.TrimSpace(cfg.DXDEContinent))
	if cfg.DXDEContinent == "" {
		cfg.DXDEContinent = "NA"
	}
	cfg.HamsOfNoteURL = strings.TrimSpace(cfg.HamsOfNoteURL)
	if cfg.HamsOfNoteURL == "" {
		cfg.HamsOfNoteURL = DefaultHamsOfNoteURL
	}
	cfg.EmailFromName = strings.TrimSpace(cfg.EmailFromName)
	if cfg.EmailFromName == "" {
		cfg.EmailFromName = "Signal Book"
	}
	cfg.EmailFromAddr = strings.TrimSpace(cfg.EmailFromAddr)
	cfg.SMTPHost = strings.TrimSpace(cfg.SMTPHost)
	cfg.SMTPUsername = strings.TrimSpace(cfg.SMTPUsername)
	cfg.DXCacheURL = strings.TrimSpace(cfg.DXCacheURL)

	cleanOrder := make([]string, 0, len(cfg.CallbookOrder))
	seen := make(map[string]bool, len(cfg.CallbookOrder))
	for _, p := range cfg.CallbookOrder {
		name := strings.ToLower(strings.TrimSpace(p))
		switch name {
		case "qrz", "hamqth", "qrzru", "callook":
			if !seen[name] {
				seen[name] = true
				cleanOrder = append(cleanOrder, name)
			}
		}
	}
	if len(cleanOrder) == 0 {
		cleanOrder = []string{"qrz", "hamqth", "qrzru", "callook"}
	}
	cfg.CallbookOrder = cleanOrder
	return nil
}

// Save persists cfg to instance_settings and, when SMTPPassword is non-empty,
// stores it encrypted in instance_secrets.
func (s *Service) Save(ctx context.Context, cfg AppSettings) (AppSettings, error) {
	if err := Validate(&cfg); err != nil {
		return cfg, err
	}
	if s == nil || s.db == nil {
		cfg.SMTPPassword = ""
		return cfg, nil
	}

	now := time.Now().UTC()
	orderJSON, _ := json.Marshal(cfg.CallbookOrder)

	pairs := map[string]string{
		"open_registration":        strconv.FormatBool(cfg.OpenRegistration),
		"local_auth_enabled":       strconv.FormatBool(cfg.LocalAuthEnabled),
		"max_login_attempts":       strconv.Itoa(cfg.MaxLoginAttempts),
		"lockout_minutes":          strconv.Itoa(cfg.LockoutMinutes),
		"default_units":            cfg.DefaultUnits,
		"default_date_format":      cfg.DefaultDateFormat,
		"callbook_order":           string(orderJSON),
		"callbook_cache_ttl_sec":   strconv.Itoa(cfg.CallbookCacheTTLSec),
		"enable_dcl":               strconv.FormatBool(cfg.EnableDCL),
		"enable_club_stations":     strconv.FormatBool(cfg.EnableClubStations),
		"enable_eqsl_massdownload": strconv.FormatBool(cfg.EnableEQSLMassDownload),
		"enable_version_check":     strconv.FormatBool(cfg.EnableVersionCheck),
		"enable_oqrs":              strconv.FormatBool(cfg.EnableOQRS),
		"default_palette":          cfg.DefaultPalette,
		"show_dashboard_map":       strconv.FormatBool(cfg.ShowDashboardMap),
		"enable_public_maps":       strconv.FormatBool(cfg.EnablePublicMaps),
		"email_enabled":            strconv.FormatBool(cfg.EmailEnabled),
		"smtp_host":                cfg.SMTPHost,
		"smtp_port":                strconv.Itoa(cfg.SMTPPort),
		"smtp_encryption":          cfg.SMTPEncryption,
		"smtp_username":            cfg.SMTPUsername,
		"email_from_name":          cfg.EmailFromName,
		"email_from_address":       cfg.EmailFromAddr,
		"map_tile_url":             cfg.MapTileURL,
		"map_attribution":          cfg.MapAttribution,
		"map_subdomains":           cfg.MapSubdomains,
		"dxcache_url":              cfg.DXCacheURL,
		"dxcluster_maxage":         strconv.Itoa(cfg.DXMaxAgeMins),
		"dxcluster_decont":         cfg.DXDEContinent,
		"hams_of_note_url":         cfg.HamsOfNoteURL,
	}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for k, v := range pairs {
			row := model.InstanceSetting{
				Key:       k,
				Value:     v,
				UpdatedAt: now,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "key"}},
				DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
			}).Create(&row).Error; err != nil {
				return fmt.Errorf("settings: upsert %q: %w", k, err)
			}
		}

		if strings.TrimSpace(cfg.SMTPPassword) != "" {
			var existing model.InstanceSecret
			err := tx.Where(clause.Eq{Column: "key", Value: secretKeySMTPPassword}).First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				secID, idErr := id.New()
				if idErr != nil {
					return fmt.Errorf("settings: generate secret id: %w", idErr)
				}
				sec := model.InstanceSecret{
					ID:        secID,
					Key:       secretKeySMTPPassword,
					Value:     cfg.SMTPPassword,
					UpdatedAt: now,
				}
				if err := tx.Create(&sec).Error; err != nil {
					return fmt.Errorf("settings: create smtp password secret: %w", err)
				}
			} else if err != nil {
				return fmt.Errorf("settings: lookup smtp password secret: %w", err)
			} else {
				existing.Value = cfg.SMTPPassword
				existing.UpdatedAt = now
				if err := tx.Save(&existing).Error; err != nil {
					return fmt.Errorf("settings: update smtp password secret: %w", err)
				}
			}
		}
		return nil
	})
	if err != nil {
		return cfg, err
	}

	return s.Load(ctx)
}

// ResetMapTiles resets map tile URL, attribution, and subdomains back to defaults.
func (s *Service) ResetMapTiles(ctx context.Context) (AppSettings, error) {
	cfg, err := s.Load(ctx)
	if err != nil {
		return cfg, err
	}
	cfg.MapTileURL = DefaultMapTileURL
	cfg.MapAttribution = DefaultMapAttribution
	cfg.MapSubdomains = DefaultMapSubdomains
	return s.Save(ctx, cfg)
}

// ListModes returns all ADIF modes merged with any admin enable/disable overrides.
func (s *Service) ListModes(ctx context.Context) ([]model.AppMode, error) {
	overrides := make(map[string]bool)
	if s != nil && s.db != nil {
		var rows []model.AppMode
		if err := s.db.WithContext(ctx).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("settings: list app_modes: %w", err)
		}
		for _, r := range rows {
			overrides[r.Mode+"|"+r.Submode] = r.Enabled
		}
	}

	now := time.Now().UTC()
	adifModes := radio.Modes()
	out := make([]model.AppMode, 0, len(adifModes))
	for _, m := range adifModes {
		enabled := true
		if v, ok := overrides[m.Mode+"|"+m.Submode]; ok {
			enabled = v
		}
		out = append(out, model.AppMode{
			Mode:      m.Mode,
			Submode:   m.Submode,
			Enabled:   enabled,
			UpdatedAt: now,
		})
	}
	return out, nil
}

// SaveModes persists admin enable/disable toggles for ADIF modes.
func (s *Service) SaveModes(ctx context.Context, modes []model.AppMode) ([]model.AppMode, error) {
	if s == nil || s.db == nil {
		return s.ListModes(ctx)
	}
	now := time.Now().UTC()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, m := range modes {
			mode := strings.ToUpper(strings.TrimSpace(m.Mode))
			submode := strings.ToUpper(strings.TrimSpace(m.Submode))
			if mode == "" {
				continue
			}
			row := model.AppMode{
				Mode:      mode,
				Submode:   submode,
				Enabled:   m.Enabled,
				UpdatedAt: now,
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "mode"}, {Name: "submode"}},
				DoUpdates: clause.AssignmentColumns([]string{"enabled", "updated_at"}),
			}).Create(&row).Error; err != nil {
				return fmt.Errorf("settings: upsert mode %s/%s: %w", mode, submode, err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.ListModes(ctx)
}

// ListContests returns all configured contests, seeding defaults if the table is empty.
func (s *Service) ListContests(ctx context.Context) ([]model.AppContest, error) {
	if s == nil || s.db == nil {
		return DefaultContests(), nil
	}
	var rows []model.AppContest
	if err := s.db.WithContext(ctx).Order("name ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("settings: list app_contests: %w", err)
	}
	if len(rows) == 0 {
		defaults := DefaultContests()
		now := time.Now().UTC()
		for i := range defaults {
			cid, err := id.New()
			if err != nil {
				return nil, fmt.Errorf("settings: generate contest id: %w", err)
			}
			defaults[i].ID = cid
			defaults[i].UpdatedAt = now
		}
		if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "adif_id"}},
			DoNothing: true,
		}).Create(&defaults).Error; err != nil {
			return nil, fmt.Errorf("settings: seed default contests: %w", err)
		}
		if err := s.db.WithContext(ctx).Order("name ASC").Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("settings: reload app_contests: %w", err)
		}
	}
	return rows, nil
}

// UpsertContest creates or updates an AppContest.
func (s *Service) UpsertContest(ctx context.Context, c model.AppContest) (model.AppContest, error) {
	c.ADIFID = strings.ToUpper(strings.TrimSpace(c.ADIFID))
	c.Name = strings.TrimSpace(c.Name)
	if c.ADIFID == "" || c.Name == "" {
		return c, errors.New("adif_id and name are required")
	}
	c.UpdatedAt = time.Now().UTC()
	if s == nil || s.db == nil {
		if c.ID == "" {
			c.ID, _ = id.New()
		}
		return c, nil
	}
	if strings.TrimSpace(c.ID) == "" {
		newID, err := id.New()
		if err != nil {
			return c, fmt.Errorf("settings: generate contest id: %w", err)
		}
		c.ID = newID
		if err := s.db.WithContext(ctx).Create(&c).Error; err != nil {
			return c, fmt.Errorf("settings: create contest: %w", err)
		}
		return c, nil
	}
	if err := s.db.WithContext(ctx).Model(&model.AppContest{}).
		Where("id = ?", c.ID).
		Updates(map[string]any{
			"adif_id":    c.ADIFID,
			"name":       c.Name,
			"enabled":    c.Enabled,
			"updated_at": c.UpdatedAt,
		}).Error; err != nil {
		return c, fmt.Errorf("settings: update contest: %w", err)
	}
	return c, nil
}

// DeleteContest removes an AppContest by ID.
func (s *Service) DeleteContest(ctx context.Context, contestID string) error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.WithContext(ctx).Where("id = ?", contestID).Delete(&model.AppContest{}).Error
}

func applyBool(kv map[string]string, key string, dst *bool) {
	if raw, ok := kv[key]; ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(raw)); err == nil {
			*dst = b
		}
	}
}

func applyInt(kv map[string]string, key string, dst *int) {
	if raw, ok := kv[key]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil {
			*dst = n
		}
	}
}

func applyString(kv map[string]string, key string, dst *string) {
	if raw, ok := kv[key]; ok {
		*dst = raw
	}
}

func applyStringSlice(kv map[string]string, key string, dst *[]string) {
	if raw, ok := kv[key]; ok {
		var parsed []string
		if err := json.Unmarshal([]byte(raw), &parsed); err == nil && len(parsed) > 0 {
			*dst = parsed
		}
	}
}
