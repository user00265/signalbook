// Package lotw implements ARRL Logbook of the World certificate management,
// QSO signing and upload, and QSL confirmation downloads using go-gabbi.
package lotw

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	gabbi "github.com/user00265/go-gabbi"
	"github.com/user00265/go-gabbi/service"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/httpx"
	"github.com/user00265/signalbook/internal/qso"
	"github.com/user00265/signalbook/internal/refdata"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	// programName must never include ARRL marks per TrustedQSL license terms.
	programName = "Signal Book"

	lotwConfigFeedKey = "lotw_config"
	expiringSoonDays  = 60
	dedupeWindow      = 15 * time.Minute
	maxDupeKeyLen     = 128
)

var (
	// ErrNotFound reports that the requested certificate or record does not exist.
	ErrNotFound = errors.New("lotw: not found")

	// ErrInvalidInput reports missing or malformed arguments.
	ErrInvalidInput = errors.New("lotw: invalid input")

	// ErrCertExpired reports an attempt to renew a certificate that has already expired.
	ErrCertExpired = errors.New("lotw: expired certificates cannot be renewed; request a new certificate instead")

	// ErrNoMatchingPending reports that no pending renewal key matched the uploaded .tq6 file.
	ErrNoMatchingPending = errors.New("lotw: no pending renewal matches the uploaded certificate")

	// ErrNoProviderAccount reports that no LoTW download account is linked to the logbook.
	ErrNoProviderAccount = errors.New("lotw: no linked LoTW account configured for logbook")

	// ErrNoCertificates reports that no callsign certificates are configured for the owner.
	ErrNoCertificates = errors.New("lotw: no callsign certificates configured")

	// ErrAccountDisabled reports that the linked LoTW provider account is disabled.
	ErrAccountDisabled = errors.New("lotw: provider account disabled")
)

// Service coordinates LoTW certificate lifecycle, QSO signing/uploads, and confirmation downloads.
type Service struct {
	db      *gorm.DB
	client  *service.Client
	refData *refdata.Service
	qsos    *qso.Service
	version string
	logger  *slog.Logger
}

// NewService constructs a LoTW Service using the shared injected *http.Client.
func NewService(
	db *gorm.DB,
	httpClient *http.Client,
	refData *refdata.Service,
	qsos *qso.Service,
	version string,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}

	return &Service{
		db: db,
		client: &service.Client{
			HTTP:      httpClient,
			UserAgent: httpx.FormatUserAgent(version),
		},
		refData: refData,
		qsos:    qsos,
		version: strings.TrimSpace(version),
		logger:  logger,
	}
}

func (s *Service) ident() gabbi.Ident {
	return gabbi.Ident{
		Program: programName,
		Version: s.version,
	}
}

// loadConfig loads the cached TrustedQSL configuration from feed_caches ("lotw_config"),
// fetching via refData.SyncLoTWConfig when absent or outdated, and parses it with gabbi.ParseConfig.
func (s *Service) loadConfig(ctx context.Context) (*gabbi.Config, error) {
	payload, err := s.getCachedConfigPayload(ctx)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("lotw: load cached config: %w", err)
		}
		payload = ""
	}

	if payload == "" {
		if err := s.refreshConfig(ctx); err != nil {
			return nil, err
		}
		payload, err = s.getCachedConfigPayload(ctx)
		if err != nil {
			return nil, fmt.Errorf("lotw: load refreshed config: %w", err)
		}
	}

	cfg, err := gabbi.ParseConfig(strings.NewReader(payload))
	if err == nil {
		return cfg, nil
	}

	if errors.Is(err, gabbi.ErrConfigOutdated) && s.refData != nil {
		s.logger.WarnContext(ctx, "cached LoTW config is outdated, refreshing", "error", err)
		if syncErr := s.refreshConfig(ctx); syncErr != nil {
			return nil, fmt.Errorf("lotw: refresh outdated config: %w", syncErr)
		}
		payload, loadErr := s.getCachedConfigPayload(ctx)
		if loadErr != nil {
			return nil, fmt.Errorf("lotw: reload refreshed config: %w", loadErr)
		}
		cfg, err = gabbi.ParseConfig(strings.NewReader(payload))
		if err == nil {
			return cfg, nil
		}
	}

	return nil, fmt.Errorf("lotw: parse config: %w", err)
}

func (s *Service) getCachedConfigPayload(ctx context.Context) (string, error) {
	if s.refData != nil {
		row, err := s.refData.GetFeedCache(ctx, lotwConfigFeedKey)
		if err != nil {
			return "", err
		}
		return row.Payload, nil
	}

	var row model.FeedCache
	if err := s.db.WithContext(ctx).Where("feed_key = ?", lotwConfigFeedKey).First(&row).Error; err != nil {
		return "", err
	}
	return row.Payload, nil
}

func (s *Service) refreshConfig(ctx context.Context) error {
	if s.refData == nil {
		return errors.New("lotw: refdata service is required to fetch config.tq6")
	}
	if _, err := s.refData.SyncLoTWConfig(ctx); err != nil {
		return fmt.Errorf("lotw: sync config.tq6: %w", err)
	}
	return nil
}

// dbDupeStore implements gabbi.DupeStore backed by the lotw_dupes table.
type dbDupeStore struct {
	db     *gorm.DB
	certID string
}

func normalizeDupeKey(key string) string {
	if len(key) <= maxDupeKeyLen {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (d *dbDupeStore) Get(ctx context.Context, key string) (string, bool, error) {
	if key == "" {
		return "", false, nil
	}

	var row model.LoTWDupe
	err := d.db.WithContext(ctx).Where("dupe_key = ?", normalizeDupeKey(key)).First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("lotw: lookup dupe key: %w", err)
	}
	return row.StationDetails, true, nil
}

func (d *dbDupeStore) Put(ctx context.Context, key, stationDetails string) error {
	if key == "" {
		return nil
	}

	row := model.LoTWDupe{
		DupeKey:        normalizeDupeKey(key),
		CertID:         d.certID,
		StationDetails: stationDetails,
		SignedAt:       time.Now().UTC(),
	}
	if err := d.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "dupe_key"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"cert_id",
			"signed_at",
			"station_details",
		}),
	}).Create(&row).Error; err != nil {
		return fmt.Errorf("lotw: store dupe key: %w", err)
	}
	return nil
}

func (d *dbDupeStore) Delete(ctx context.Context, key string) error {
	if key == "" {
		return nil
	}
	if err := d.db.WithContext(ctx).Where("dupe_key = ?", normalizeDupeKey(key)).Delete(&model.LoTWDupe{}).Error; err != nil {
		return fmt.Errorf("lotw: delete dupe key: %w", err)
	}
	return nil
}
