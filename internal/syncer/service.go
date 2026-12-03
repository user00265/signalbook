// Package syncer implements QSO upload, confirmation download, and eQSL card
// image retrieval for external amateur radio logbook services.
package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/store/model"
)

// Supported external logbook sync providers.
const (
	ProviderQRZ     = "qrz"
	ProviderClubLog = "clublog"
	ProviderEQSL    = "eqsl"
	ProviderHRDLog  = "hrdlog"
	ProviderHamQTH  = "hamqth"
	ProviderDxQSO   = "dxqso"
	ProviderPOTACAT = "potacat"
	ProviderDCL     = "dcl"
	ProviderWebADIF = "webadif"
)

// Station-location-scoped credential provider keys in model.StationLocationCredential.
const (
	locCredQRZ     = "qrz_logbook"
	locCredHRDLog  = "hrdlog"
	locCredEQSLQTH = "eqsl_qth"
	locCredWebADIF = "webadif"
	locCredPOTACAT = "potacat"
	locCredDxQSO   = "dxqso"
	locCredDCL     = "dcl"
	locCredHamQTH  = "hamqth"
)

const (
	dedupeWindow     = 15 * time.Minute
	maxResponseBytes = 16 << 20 // 16 MiB
	maxImageBytes    = 10 << 20 // 10 MiB
	adifProgramID    = "Signal Book"
)

var (
	// ErrUnsupportedProvider reports an unrecognized external logbook provider.
	ErrUnsupportedProvider = errors.New("syncer: unsupported provider")
	// ErrInvalidInput reports missing or malformed arguments.
	ErrInvalidInput = errors.New("syncer: invalid input")
	// ErrNoCredentials reports that no credentials are configured for the requested provider.
	ErrNoCredentials = errors.New("syncer: provider credentials not configured")
	// ErrDownloadUnsupported reports that the provider does not support confirmation downloads.
	ErrDownloadUnsupported = errors.New("syncer: provider does not support confirmation download")
	// ErrMissingClubLogAPIKey reports that no ClubLog application API key is configured.
	ErrMissingClubLogAPIKey = errors.New("syncer: clublog API key not configured")
	// ErrQSONotFound reports that the requested QSO does not exist in the logbook.
	ErrQSONotFound = errors.New("syncer: QSO not found")
	// ErrAccountDisabled reports that the provider account or credential is disabled after an auth rejection.
	ErrAccountDisabled = errors.New("syncer: provider credentials disabled after authentication failure")
	// ErrRateLimited reports that a provider rate-limited or blocked requests.
	ErrRateLimited = errors.New("syncer: provider rate limited or blocked")
	// ErrPermanentRejection reports that a provider permanently rejected a request.
	ErrPermanentRejection = errors.New("syncer: provider permanently rejected request")
	// ErrEQSLRejected reports that eQSL rejected an upload or download request.
	ErrEQSLRejected = errors.New("syncer: eQSL rejected request")
	// ErrMissingDxQSOVendorToken reports that no DxQSO application vendor token is configured.
	ErrMissingDxQSOVendorToken = errors.New("syncer: dxqso vendor token not configured")
)

// Config holds optional provider keys and application version metadata for Service.
type Config struct {
	ClubLogAPIKey    string
	DxQSOVendorToken string
	Version          string
}

// UploadOptions configures optional upload behavior for providers that support it.
type UploadOptions struct {
	FullReplace bool
}

// IsSupportedProvider reports whether p is one of the supported logbook sync providers.
func IsSupportedProvider(p string) bool {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case ProviderQRZ, ProviderClubLog, ProviderEQSL, ProviderHRDLog,
		ProviderHamQTH, ProviderDxQSO, ProviderPOTACAT, ProviderDCL, ProviderWebADIF:
		return true
	default:
		return false
	}
}

// SupportsDownload reports whether p supports confirmation downloads.
func SupportsDownload(p string) bool {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case ProviderQRZ, ProviderClubLog, ProviderEQSL:
		return true
	default:
		return false
	}
}

// SyncReport summarizes the result of a provider upload or confirmation download run.
type SyncReport struct {
	Provider   string `json:"provider"`
	Direction  string `json:"direction"`
	Uploaded   int    `json:"uploaded"`
	Confirmed  int    `json:"confirmed"`
	Reconciled int    `json:"reconciled,omitempty"`
	Skipped    int    `json:"skipped"`
	Errors     int    `json:"errors"`
	Message    string `json:"message"`
}

// Service coordinates QSO uploads and confirmation downloads across external logbook providers.
type Service struct {
	db               *gorm.DB
	httpClient       *http.Client
	blobs            blobstore.Store
	clubLogAPIKey    string
	dxQSOVendorToken string //nolint:unused // consumed by DxQSO upload provider
	version          string
	logger           *slog.Logger
}

// NewService constructs a syncer Service using injected shared dependencies.
func NewService(
	db *gorm.DB,
	httpClient *http.Client,
	blobs blobstore.Store,
	cfg Config,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		db:               db,
		httpClient:       httpClient,
		blobs:            blobs,
		clubLogAPIKey:    strings.TrimSpace(cfg.ClubLogAPIKey),
		dxQSOVendorToken: strings.TrimSpace(cfg.DxQSOVendorToken),
		version:          strings.TrimSpace(cfg.Version),
		logger:           logger,
	}
}

// Upload sends pending QSOs in logbookID to the specified external provider.
func (s *Service) Upload(ctx context.Context, logbookID, provider string, opts ...UploadOptions) (SyncReport, error) {
	logbookID = strings.TrimSpace(logbookID)
	p := strings.ToLower(strings.TrimSpace(provider))
	if logbookID == "" {
		return SyncReport{Provider: p, Direction: "upload"}, fmt.Errorf("%w: logbook_id is required", ErrInvalidInput)
	}
	if s.httpClient == nil {
		return SyncReport{Provider: p, Direction: "upload"}, errors.New("syncer: http client is required")
	}

	var opt UploadOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	switch p {
	case ProviderQRZ:
		return s.uploadQRZ(ctx, logbookID)
	case ProviderClubLog:
		return s.uploadClubLog(ctx, logbookID)
	case ProviderEQSL:
		return s.uploadEQSL(ctx, logbookID)
	case ProviderHRDLog:
		return s.uploadHRDLog(ctx, logbookID)
	case ProviderHamQTH:
		return s.uploadHamQTH(ctx, logbookID, opt.FullReplace)
	case ProviderDxQSO:
		return s.uploadDxQSO(ctx, logbookID)
	case ProviderPOTACAT:
		return s.uploadPOTACAT(ctx, logbookID)
	case ProviderDCL:
		return s.uploadDCL(ctx, logbookID)
	case ProviderWebADIF:
		return s.uploadWebADIF(ctx, logbookID)
	default:
		return SyncReport{Provider: p, Direction: "upload"}, fmt.Errorf("%w: %s", ErrUnsupportedProvider, provider)
	}
}

// Download pulls QSL records from provider for logbookID and reconciles matching
// local QSOs without inserting new QSOs or overwriting user-entered fields.
// Routine runs (fullReconcile=false) pull confirmations only; fullReconcile=true
// pulls all remote QSOs bounded by the logbook's earliest QSO date to mark
// already-uploaded QSOs as sent.
func (s *Service) Download(ctx context.Context, logbookID, provider string, fullReconcile bool) (SyncReport, error) {
	p := strings.ToLower(strings.TrimSpace(provider))
	logbookID = strings.TrimSpace(logbookID)
	if logbookID == "" {
		return SyncReport{Provider: p, Direction: "download"}, fmt.Errorf("%w: logbook_id is required", ErrInvalidInput)
	}
	if s.httpClient == nil {
		return SyncReport{Provider: p, Direction: "download"}, errors.New("syncer: http client is required")
	}

	switch p {
	case ProviderQRZ:
		return s.downloadQRZ(ctx, logbookID, fullReconcile)
	case ProviderClubLog:
		return s.downloadClubLog(ctx, logbookID, fullReconcile)
	case ProviderEQSL:
		return s.downloadEQSL(ctx, logbookID)
	case ProviderHRDLog, ProviderHamQTH, ProviderDxQSO,
		ProviderPOTACAT, ProviderDCL, ProviderWebADIF:
		return SyncReport{
			Provider:  p,
			Direction: "download",
			Message:   "confirmation download not supported for provider",
		}, fmt.Errorf("%w: %s", ErrDownloadUnsupported, p)
	default:
		return SyncReport{Provider: p, Direction: "download"}, fmt.Errorf("%w: %s", ErrUnsupportedProvider, provider)
	}
}

func qsoToADIFFields(q model.QSO) map[string]string {
	qsoDate, timeOn := adif.FormatDateTime(q.QSOStart)
	fields := map[string]string{
		"CALL":             strings.ToUpper(strings.TrimSpace(q.Call)),
		"QSO_DATE":         qsoDate,
		"TIME_ON":          timeOn,
		"BAND":             strings.ToLower(strings.TrimSpace(q.Band)),
		"MODE":             strings.ToUpper(strings.TrimSpace(q.Mode)),
		"SUBMODE":          strings.ToUpper(strings.TrimSpace(q.Submode)),
		"RST_SENT":         strings.TrimSpace(q.RSTSent),
		"RST_RCVD":         strings.TrimSpace(q.RSTRcvd),
		"NAME":             strings.TrimSpace(q.Name),
		"QTH":              strings.TrimSpace(q.QTH),
		"GRIDSQUARE":       strings.TrimSpace(q.Grid),
		"STATE":            strings.TrimSpace(q.State),
		"CNTY":             strings.TrimSpace(q.County),
		"IOTA":             strings.TrimSpace(q.IOTA),
		"SOTA_REF":         strings.TrimSpace(q.SOTARef),
		"POTA_REF":         strings.TrimSpace(q.POTARef),
		"WWFF_REF":         strings.TrimSpace(q.WWFFRef),
		"DARC_DOK":         strings.TrimSpace(q.DOK),
		"PROP_MODE":        strings.ToUpper(strings.TrimSpace(q.PropMode)),
		"SAT_NAME":         strings.TrimSpace(q.SatName),
		"SAT_MODE":         strings.TrimSpace(q.SatMode),
		"COMMENT":          strings.TrimSpace(q.Comment),
		"STATION_CALLSIGN": strings.ToUpper(strings.TrimSpace(q.StationCallsign)),
		"OPERATOR":         strings.ToUpper(strings.TrimSpace(q.Operator)),
		"MY_GRIDSQUARE":    strings.TrimSpace(q.MyGridsquare),
		"MY_STATE":         strings.TrimSpace(q.MyState),
		"MY_CNTY":          strings.TrimSpace(q.MyCounty),
		"MY_IOTA":          strings.TrimSpace(q.MyIOTA),
		"MY_SOTA_REF":      strings.TrimSpace(q.MySOTARef),
		"MY_POTA_REF":      strings.TrimSpace(q.MyPOTARef),
		"MY_WWFF_REF":      strings.TrimSpace(q.MyWWFFRef),
	}

	if q.QSOEnd != nil && !q.QSOEnd.IsZero() {
		dateOff, timeOff := adif.FormatDateTime(*q.QSOEnd)
		fields["QSO_DATE_OFF"] = dateOff
		fields["TIME_OFF"] = timeOff
	}
	if q.FreqHz > 0 {
		fields["FREQ"] = adif.FormatHzToMHz(q.FreqHz)
	}
	if q.RXBand != "" {
		fields["BAND_RX"] = strings.ToLower(strings.TrimSpace(q.RXBand))
	}
	if q.RXFreqHz > 0 {
		fields["FREQ_RX"] = adif.FormatHzToMHz(q.RXFreqHz)
	}
	if q.DXCC > 0 {
		fields["DXCC"] = strconv.Itoa(q.DXCC)
	}
	if q.CQZone > 0 {
		fields["CQZ"] = strconv.Itoa(q.CQZone)
	}
	if q.ITUZone > 0 {
		fields["ITUZ"] = strconv.Itoa(q.ITUZone)
	}
	if q.MyDXCC > 0 {
		fields["MY_DXCC"] = strconv.Itoa(q.MyDXCC)
	}
	return fields
}

// formatQSOAsADIF formats a single QSO as an ADIF 3.1.8 record using adif.NewWriter
// and exact integer-Hz to MHz conversion via adif.FormatHzToMHz. Any non-empty
// entries in extra are merged onto the record with upper-cased field names.
func formatQSOAsADIF(q model.QSO, extra ...map[string]string) string {
	fields := qsoToADIFFields(q)
	for _, m := range extra {
		for k, v := range m {
			key := strings.ToUpper(strings.TrimSpace(k))
			val := strings.TrimSpace(v)
			if key != "" && val != "" {
				fields[key] = val
			}
		}
	}
	var buf bytes.Buffer
	w := adif.NewWriter(&buf)
	_ = w.WriteRecord(fields)
	return buf.String()
}

func (s *Service) formatQSOsAsADIF(qsos []model.QSO, headerFields, recordFields map[string]string) string {
	var buf bytes.Buffer
	w := adif.NewWriter(&buf)
	_ = w.WriteHeader(adifProgramID, s.version, headerFields)
	for _, q := range qsos {
		fields := qsoToADIFFields(q)
		for k, v := range recordFields {
			if strings.TrimSpace(v) != "" {
				fields[k] = v
			}
		}
		_ = w.WriteRecord(fields)
	}
	return buf.String()
}

// matchAndConfirmQSO finds a QSO in logbookID matching rec within +/-15 minutes on
// (call, station_callsign, band, main_mode) and updates only the provider's QSL status
// and date columns. User-entered QSO fields are never overwritten.
type reconcileSpec struct {
	sentStatusCol     string
	sentDateCol       string
	rcvdStatusCol     string
	rcvdDateCol       string
	extIDCol          string
	extIDVal          string
	isConfirmed       bool
	storeEQSLMetadata bool
}

func (s *Service) reconcileRemoteQSO(
	ctx context.Context,
	logbookID string,
	rec adif.Record,
	spec reconcileSpec,
	now time.Time,
) (confirmed bool, reconciled bool, err error) {
	call := callsign.ParseCallsign(rec.Fields["CALL"]).Normalized
	if call == "" {
		return false, false, nil
	}

	band := adif.NormalizeBand(rec.Fields["BAND"])
	if band == "" {
		if freqRaw := strings.TrimSpace(rec.Fields["FREQ"]); freqRaw != "" {
			if hz, parseErr := adif.ParseMHzToHz(freqRaw); parseErr == nil {
				if inferred, ok := adif.BandFromFreqHz(hz); ok {
					band = inferred
				}
			}
		}
	}
	if band == "" {
		return false, false, nil
	}

	mainMode := adif.MainMode(rec.Fields["MODE"], rec.Fields["SUBMODE"])
	if mainMode == "" {
		return false, false, nil
	}

	qsoTime, parseErr := adif.ParseDateTime(rec.Fields["QSO_DATE"], rec.Fields["TIME_ON"])
	if parseErr != nil {
		return false, false, nil
	}

	stationCall := callsign.ParseCallsign(rec.Fields["STATION_CALLSIGN"]).Normalized
	windowStart := qsoTime.Add(-dedupeWindow)
	windowEnd := qsoTime.Add(dedupeWindow)

	q := s.db.WithContext(ctx).
		Where(map[string]any{"call": call}).
		Where(
			"logbook_id = ? AND band = ? AND main_mode = ? AND qso_start >= ? AND qso_start <= ?",
			logbookID, band, mainMode, windowStart, windowEnd,
		)
	if stationCall != "" {
		q = q.Where("station_callsign = ?", stationCall)
	}
	if strings.EqualFold(strings.TrimSpace(rec.Fields["PROP_MODE"]), "SAT") {
		q = q.Where("prop_mode = ?", "SAT")
		if satName := strings.ToUpper(strings.TrimSpace(rec.Fields["SAT_NAME"])); satName != "" {
			q = q.Where("sat_name = ?", satName)
		}
	}

	var existing model.QSO
	if err := q.Order("qso_start ASC, id ASC").First(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, false, nil
		}
		return false, false, fmt.Errorf("syncer: match confirmation QSO: %w", err)
	}

	updates := map[string]any{}
	if spec.sentStatusCol != "" {
		alreadySent := (spec.sentStatusCol == "qrz_upload_status" && existing.QRZUploadStatus == adif.QSLSentYes) ||
			(spec.sentStatusCol == "eqsl_qsl_sent" && existing.EQSLQSLSent == adif.QSLSentYes) ||
			(spec.sentStatusCol == "clublog_upload_status" && existing.ClubLogUploadStatus == adif.QSLSentYes)
		if !alreadySent {
			updates[spec.sentStatusCol] = adif.QSLSentYes
			if spec.sentDateCol != "" {
				sentDate := now
				updates[spec.sentDateCol] = &sentDate
			}
			reconciled = true
		}
	}

	if spec.isConfirmed && spec.rcvdStatusCol != "" {
		rcvdDate := parseConfirmationDate(rec, now)
		updates[spec.rcvdStatusCol] = adif.QSLRcvdYes
		if spec.rcvdDateCol != "" {
			updates[spec.rcvdDateCol] = &rcvdDate
		}
		confirmed = true
	}

	if col, val := strings.TrimSpace(spec.extIDCol), strings.TrimSpace(spec.extIDVal); col != "" && val != "" {
		existingExtID := ""
		switch col {
		case "qrz_log_id":
			existingExtID = strings.TrimSpace(existing.QRZLogID)
		case "clublog_qso_id":
			existingExtID = strings.TrimSpace(existing.ClubLogQSOID)
		}
		if existingExtID != val {
			updates[col] = val
		}
	}

	if spec.storeEQSLMetadata {
		if strings.TrimSpace(existing.QSLMsgRcvd) == "" {
			msg := strings.TrimSpace(rec.Fields["QSLMSG"])
			if msg == "" {
				msg = strings.TrimSpace(rec.Fields["QSLMSG_INTL"])
			}
			if msg != "" {
				updates["qsl_msg_rcvd"] = msg
			}
		}
		appAG := strings.TrimSpace(rec.Fields["APP_EQSL_AG"])
		eqslAG := strings.TrimSpace(rec.Fields["EQSL_AG"])
		if appAG != "" || eqslAG != "" {
			extra := make(map[string]string)
			if strings.TrimSpace(existing.ExtraADIF) != "" {
				_ = json.Unmarshal([]byte(existing.ExtraADIF), &extra)
			}
			changed := false
			if appAG != "" && extra["APP_EQSL_AG"] != appAG {
				extra["APP_EQSL_AG"] = appAG
				changed = true
			}
			if eqslAG != "" && extra["EQSL_AG"] != eqslAG {
				extra["EQSL_AG"] = eqslAG
				changed = true
			}
			if changed {
				if encoded, marshalErr := json.Marshal(extra); marshalErr == nil {
					updates["extra_adif"] = string(encoded)
				}
			}
		}
	}

	if len(updates) == 0 {
		return spec.isConfirmed, false, nil
	}
	updates["updated_at"] = now

	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id = ? AND logbook_id = ?", existing.ID, logbookID).
		Updates(updates).Error; err != nil {
		return false, false, fmt.Errorf("syncer: update confirmation status: %w", err)
	}
	return confirmed, reconciled, nil
}

func parseConfirmationDate(rec adif.Record, fallback time.Time) time.Time {
	for _, key := range []string{"QSLRDATE", "EQSL_QSLRDATE", "APP_QRZLOG_QSLDATE"} {
		if t := parseFlexibleADIFDate(rec.Fields[key]); !t.IsZero() {
			return t
		}
	}
	return fallback
}

func parseFlexibleADIFDate(raw string) time.Time {
	d := strings.TrimSpace(raw)
	if len(d) == 8 {
		if t, err := time.Parse("20060102", d); err == nil {
			return t.UTC()
		}
	}
	if t, err := time.Parse("2006-01-02", d); err == nil {
		return t.UTC()
	}
	return time.Time{}
}

func (s *Service) loadProviderAccount(
	ctx context.Context,
	logbookID, provider string,
) (model.LogbookProviderLink, model.ProviderAccount, error) {
	var link model.LogbookProviderLink
	err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND provider = ?", logbookID, provider).
		First(&link).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.LogbookProviderLink{}, model.ProviderAccount{}, ErrNoCredentials
		}
		return model.LogbookProviderLink{}, model.ProviderAccount{}, fmt.Errorf("syncer: load provider link: %w", err)
	}

	var acct model.ProviderAccount
	err = s.db.WithContext(ctx).
		Where("id = ?", link.ProviderAccountID).
		First(&acct).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return link, model.ProviderAccount{}, ErrNoCredentials
		}
		return link, model.ProviderAccount{}, fmt.Errorf("syncer: load provider account: %w", err)
	}
	if acct.Disabled {
		reason := strings.TrimSpace(acct.DisabledReason)
		if reason == "" {
			reason = "account disabled"
		}
		return link, acct, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if acct.BlockedUntil != nil && acct.BlockedUntil.After(time.Now().UTC()) {
		return link, acct, fmt.Errorf("%w: rate-limited or blocked until %s UTC", ErrRateLimited, acct.BlockedUntil.UTC().Format("2006-01-02 15:04"))
	}
	return link, acct, nil
}

func (s *Service) updateLinkSyncState(
	ctx context.Context,
	linkID, direction, result string,
	advanceWatermark bool,
	syncAt *time.Time,
) {
	if s.db == nil || strings.TrimSpace(linkID) == "" {
		return
	}
	now := time.Now().UTC()
	updates := map[string]any{
		"last_sync_result": result,
		"updated_at":       now,
	}
	if advanceWatermark && syncAt != nil && !syncAt.IsZero() {
		ts := syncAt.UTC()
		updates["last_sync_at"] = &ts
		switch strings.ToLower(strings.TrimSpace(direction)) {
		case "upload":
			updates["last_upload_at"] = &ts
		case "download":
			updates["last_download_at"] = &ts
		}
	}
	if err := s.db.WithContext(ctx).
		Model(&model.LogbookProviderLink{}).
		Where("id = ?", linkID).
		Updates(updates).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to update provider link sync state",
			"link_id", linkID,
			"direction", direction,
			"error", err,
		)
	}
}

//nolint:unused // consumed by location-scoped provider sync handlers
func (s *Service) updateLocationCredSyncState(
	ctx context.Context,
	credID, result, cursor string,
	syncAt *time.Time,
) {
	if s.db == nil || strings.TrimSpace(credID) == "" {
		return
	}
	now := time.Now().UTC()
	updates := map[string]any{
		"last_sync_result": result,
		"updated_at":       now,
	}
	if trimmed := strings.TrimSpace(cursor); trimmed != "" {
		updates["sync_cursor"] = trimmed
	}
	if syncAt != nil && !syncAt.IsZero() {
		ts := syncAt.UTC()
		updates["last_sync_at"] = &ts
	}
	if err := s.db.WithContext(ctx).
		Model(&model.StationLocationCredential{}).
		Where("id = ?", credID).
		Updates(updates).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to update station location credential sync state",
			"credential_id", credID,
			"error", err,
		)
	}
}

func (s *Service) setProviderAccountBlockedUntil(ctx context.Context, accountID string, until time.Time) {
	if s.db == nil || strings.TrimSpace(accountID) == "" || until.IsZero() {
		return
	}
	ts := until.UTC()
	now := time.Now().UTC()
	if err := s.db.WithContext(ctx).
		Model(&model.ProviderAccount{}).
		Where("id = ?", accountID).
		Select("blocked_until", "updated_at").
		Updates(map[string]any{
			"blocked_until": &ts,
			"updated_at":    now,
		}).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to update provider account blocked_until",
			"account_id", accountID,
			"error", err,
		)
	}
}

func (s *Service) disableLogbookProviderLink(ctx context.Context, linkID, direction, reason string) {
	if s.db == nil || strings.TrimSpace(linkID) == "" {
		return
	}
	now := time.Now().UTC()
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "provider permanently rejected sync for this logbook"
	}
	updates := map[string]any{
		"last_sync_result": reason,
		"updated_at":       now,
	}
	cols := []string{"last_sync_result", "updated_at"}
	switch direction {
	case "download":
		updates["download_enabled"] = false
		cols = append(cols, "download_enabled")
	case "upload":
		updates["upload_enabled"] = false
		cols = append(cols, "upload_enabled")
	case "realtime":
		updates["realtime_enabled"] = false
		cols = append(cols, "realtime_enabled")
	default:
		updates["upload_enabled"] = false
		updates["download_enabled"] = false
		cols = append(cols, "upload_enabled", "download_enabled")
	}
	if err := s.db.WithContext(ctx).
		Model(&model.LogbookProviderLink{}).
		Where("id = ?", linkID).
		Select(cols).
		Updates(updates).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to disable logbook provider link",
			"link_id", linkID,
			"direction", direction,
			"error", err,
		)
		return
	}
	s.logger.WarnContext(ctx, "auto-disabled logbook provider link after permanent rejection",
		"link_id", linkID,
		"direction", direction,
		"reason", reason,
	)
}

func (s *Service) loadStationLocationCredentials(
	ctx context.Context,
	logbookID, credProvider string,
) ([]model.StationLocationCredential, error) {
	var locIDs []string
	if err := s.db.WithContext(ctx).
		Model(&model.LogbookStationLocation{}).
		Where("logbook_id = ?", logbookID).
		Pluck("station_location_id", &locIDs).Error; err != nil {
		return nil, fmt.Errorf("syncer: load station locations: %w", err)
	}
	if len(locIDs) == 0 {
		return nil, nil
	}

	var all []model.StationLocationCredential
	if err := s.db.WithContext(ctx).
		Where("station_location_id IN ? AND provider = ?", locIDs, credProvider).
		Order("station_location_id ASC").
		Find(&all).Error; err != nil {
		return nil, fmt.Errorf("syncer: load station location credentials: %w", err)
	}
	if len(all) == 0 {
		return nil, nil
	}

	creds := make([]model.StationLocationCredential, 0, len(all))
	disabledReason := ""
	for _, c := range all {
		if c.Disabled {
			if disabledReason == "" {
				disabledReason = strings.TrimSpace(c.DisabledReason)
			}
			continue
		}
		creds = append(creds, c)
	}
	if len(creds) == 0 {
		if disabledReason == "" {
			disabledReason = "station location credential disabled"
		}
		return nil, fmt.Errorf("%w: %s", ErrAccountDisabled, disabledReason)
	}
	return creds, nil
}

func (s *Service) disableProviderAccount(ctx context.Context, accountID, provider, reason string) {
	if s.db == nil || strings.TrimSpace(accountID) == "" {
		return
	}
	now := time.Now().UTC()
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "authentication rejected by provider"
	}
	if err := s.db.WithContext(ctx).
		Model(&model.ProviderAccount{}).
		Where("id = ?", accountID).
		Select("disabled", "disabled_reason", "disabled_at", "updated_at").
		Updates(map[string]any{
			"disabled":        true,
			"disabled_reason": reason,
			"disabled_at":     &now,
			"updated_at":      now,
		}).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to disable provider account after auth error",
			"account_id", accountID,
			"provider", provider,
			"error", err,
		)
		return
	}
	s.logger.WarnContext(ctx, "auto-disabled provider account after auth rejection",
		"account_id", accountID,
		"provider", provider,
		"reason", reason,
	)
}

func (s *Service) disableLocationCredential(ctx context.Context, credID, provider, reason string) {
	if s.db == nil || strings.TrimSpace(credID) == "" {
		return
	}
	now := time.Now().UTC()
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "authentication rejected by provider"
	}
	if err := s.db.WithContext(ctx).
		Model(&model.StationLocationCredential{}).
		Where("id = ?", credID).
		Select("disabled", "disabled_reason", "disabled_at", "realtime_enabled", "updated_at").
		Updates(map[string]any{
			"disabled":         true,
			"disabled_reason":  reason,
			"disabled_at":      &now,
			"realtime_enabled": false,
			"updated_at":       now,
		}).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to disable station location credential after auth error",
			"credential_id", credID,
			"provider", provider,
			"error", err,
		)
		return
	}
	s.logger.WarnContext(ctx, "auto-disabled station location credential after auth rejection",
		"credential_id", credID,
		"provider", provider,
		"reason", reason,
	)
}

// extractJSONErrorReason parses standard {"error","message"} or {"error":{"code","message"}}
// JSON error bodies returned by DxQSO, POTACAT, and ClubLog APIs.
func extractJSONErrorReason(body []byte, fallback string) string {
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err == nil {
		if msg, ok := raw["message"].(string); ok && strings.TrimSpace(msg) != "" {
			if code, ok := raw["error"].(string); ok && strings.TrimSpace(code) != "" {
				return fmt.Sprintf("%s: %s", strings.TrimSpace(code), strings.TrimSpace(msg))
			}
			return strings.TrimSpace(msg)
		}
		if nested, ok := raw["error"].(map[string]any); ok {
			code, _ := nested["code"].(string)
			msg, _ := nested["message"].(string)
			switch {
			case strings.TrimSpace(code) != "" && strings.TrimSpace(msg) != "":
				return fmt.Sprintf("%s: %s", strings.TrimSpace(code), strings.TrimSpace(msg))
			case strings.TrimSpace(msg) != "":
				return strings.TrimSpace(msg)
			case strings.TrimSpace(code) != "":
				return strings.TrimSpace(code)
			}
		}
		if code, ok := raw["error"].(string); ok && strings.TrimSpace(code) != "" {
			return strings.TrimSpace(code)
		}
	}
	if text := strings.TrimSpace(string(body)); text != "" && len(text) <= 240 {
		return text
	}
	return fallback
}

// extractProblemJSONReason parses RFC 9457 application/problem+json error bodies
// (title, detail, violations[]) and falls back to extractJSONErrorReason.
//
//nolint:unused // consumed by RFC 9457 provider sync handlers
func extractProblemJSONReason(body []byte, fallback string) string {
	var problem struct {
		Title      string            `json:"title"`
		Detail     string            `json:"detail"`
		Violations []json.RawMessage `json:"violations"`
	}
	if err := json.Unmarshal(body, &problem); err == nil {
		title := strings.TrimSpace(problem.Title)
		detail := strings.TrimSpace(problem.Detail)
		var viols []string
		for _, raw := range problem.Violations {
			var s string
			if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
				viols = append(viols, strings.TrimSpace(s))
				continue
			}
			var obj map[string]any
			if json.Unmarshal(raw, &obj) != nil {
				continue
			}
			field := firstNonEmptyString(obj, "field", "propertyPath", "name", "pointer")
			msg := firstNonEmptyString(obj, "message", "reason", "detail", "title")
			switch {
			case field != "" && msg != "":
				viols = append(viols, field+": "+msg)
			case msg != "":
				viols = append(viols, msg)
			case field != "":
				viols = append(viols, field)
			}
		}

		var parts []string
		if title != "" && detail != "" && !strings.EqualFold(title, detail) {
			parts = append(parts, title+": "+detail)
		} else if detail != "" {
			parts = append(parts, detail)
		} else if title != "" {
			parts = append(parts, title)
		}
		if len(viols) > 0 {
			parts = append(parts, strings.Join(viols, "; "))
		}
		if len(parts) > 0 {
			return strings.Join(parts, " — ")
		}
	}
	return extractJSONErrorReason(body, fallback)
}

//nolint:unused // helper for extractProblemJSONReason
func firstNonEmptyString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// isQRZAuthFailure classifies QRZ Logbook API auth rejections per QRZLogbookAPI.html:
// RESULT=AUTH, HTTP 401/403, or RESULT=FAIL with an invalid key / subscription / unauthorized reason.
func isQRZAuthFailure(status int, result, reason string) bool {
	if status == http.StatusUnauthorized || status == http.StatusForbidden || result == "AUTH" {
		return true
	}
	lower := strings.ToLower(reason)
	return strings.Contains(lower, "invalid api key") ||
		strings.Contains(lower, "invalid key") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "subscription")
}

// eqslAuthError returns the exact documented auth error message from eQSL.cc
// (ImportADIF.txt / DownloadInBox.txt) when credentials are rejected. Maintenance
// messages ("system is down") and date-range mismatches are NOT auth failures.
func eqslAuthError(status int, body string) (string, bool) {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return fmt.Sprintf("eQSL rejected credentials (HTTP %d)", status), true
	}
	lower := strings.ToLower(body)
	if strings.Contains(lower, "system is down") || strings.Contains(lower, "for date") {
		return "", false
	}
	for _, needle := range []string{
		"no match on eqsl_user/eqsl_pswd",
		"no match on username/password",
		"missing eqsl_user",
		"missing eqsl_pswd",
		"missing username",
		"missing password",
		"invalid username",
		"invalid password",
	} {
		if strings.Contains(lower, needle) {
			return "eQSL authentication failed: " + needle, true
		}
	}
	return "", false
}

func (s *Service) doHTTPRequest(
	ctx context.Context,
	req *http.Request,
	maxBytes int64,
) (int, []byte, http.Header, error) {
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			s.logger.WarnContext(ctx, "failed to close sync response body",
				"url", req.URL.Redacted(),
				"error", closeErr,
			)
		}
	}()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return resp.StatusCode, nil, resp.Header.Clone(), fmt.Errorf("read response body: %w", err)
	}
	return resp.StatusCode, body, resp.Header.Clone(), nil
}
