package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/buildkeys"
	"github.com/user00265/signalbook/internal/store/model"
)

const defaultDxQSODeleteEndpoint = "https://api.dxqso.net/logbook/delete"

// QSOSnapshot captures the pre-edit or pre-delete natural keys, external IDs,
// and upload/confirmation statuses needed to propagate QSO mutations remotely.
type QSOSnapshot struct {
	ID                 string    `json:"id"`
	LogbookID          string    `json:"logbook_id"`
	StationLocationID  string    `json:"station_location_id"`
	Call               string    `json:"call"`
	QSOStart           time.Time `json:"qso_start"`
	Band               string    `json:"band"`
	Mode               string    `json:"mode"`
	MainMode           string    `json:"main_mode"`
	StationCallsign    string    `json:"station_callsign"`
	QRZLogID           string    `json:"qrz_log_id,omitempty"`
	ClubLogQSOID       string    `json:"clublog_qso_id,omitempty"`
	DxQSOQSOID         string    `json:"dxqso_qso_id,omitempty"`
	HRDLogUploadStatus string    `json:"hrdlog_upload_status,omitempty"`
	QRZQSLRcvd         string    `json:"qrz_qsl_rcvd,omitempty"`
	ClubLogQSLRcvd     string    `json:"clublog_qsl_rcvd,omitempty"`
}

// SnapshotFromQSO builds a QSOSnapshot from a loaded model.QSO.
func SnapshotFromQSO(q model.QSO) QSOSnapshot {
	return QSOSnapshot{
		ID:                 q.ID,
		LogbookID:          q.LogbookID,
		StationLocationID:  q.StationLocationID,
		Call:               q.Call,
		QSOStart:           q.QSOStart.UTC(),
		Band:               q.Band,
		Mode:               q.Mode,
		MainMode:           q.MainMode,
		StationCallsign:    q.StationCallsign,
		QRZLogID:           q.QRZLogID,
		ClubLogQSOID:       q.ClubLogQSOID,
		DxQSOQSOID:         q.DxQSOQSOID,
		HRDLogUploadStatus: q.HRDLogUploadStatus,
		QRZQSLRcvd:         q.QRZQSLRcvd,
		ClubLogQSLRcvd:     q.ClubLogQSLRcvd,
	}
}

// MutationReport summarizes a remote QSO update or delete propagation across
// all realtime-enabled providers for a QSO.
type MutationReport struct {
	QSOID    string   `json:"qso_id"`
	Updated  []string `json:"updated,omitempty"`
	Deleted  []string `json:"deleted,omitempty"`
	Skipped  []string `json:"skipped,omitempty"`
	Disabled []string `json:"disabled,omitempty"`
	Errors   int      `json:"errors"`
}

func formatHRDLogADIFKey(snap QSOSnapshot) string {
	qsoDate, timeOn := adif.FormatDateTime(snap.QSOStart)
	var buf bytes.Buffer
	w := adif.NewWriter(&buf)
	_ = w.WriteRecord(map[string]string{
		"CALL":     strings.ToUpper(strings.TrimSpace(snap.Call)),
		"QSO_DATE": qsoDate,
		"TIME_ON":  timeOn,
	})
	return strings.TrimSpace(buf.String())
}

func normalizeHamQTHMode(mode string) string {
	m := strings.ToUpper(strings.TrimSpace(mode))
	if m == "USB" || m == "LSB" {
		return "SSB"
	}
	return m
}

func dxqsoDeleteEndpoint(uploadEndpoint string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(uploadEndpoint), "/")
	if trimmed == "" {
		return defaultDxQSODeleteEndpoint
	}
	if strings.HasSuffix(strings.ToLower(trimmed), "/upload") {
		return trimmed[:len(trimmed)-len("/upload")] + "/logbook/delete"
	}
	return trimmed + "/logbook/delete"
}

// UpdateRemoteQSO propagates a local QSO edit to every realtime-enabled provider
// that supports remote updates (HRDlog, HamQTH v2, DxQSO, POTACAT, QRZ.com, ClubLog v1).
func (s *Service) UpdateRemoteQSO(ctx context.Context, logbookID, qsoID string, prior QSOSnapshot) (MutationReport, error) {
	logbookID = strings.TrimSpace(logbookID)
	qsoID = strings.TrimSpace(qsoID)
	report := MutationReport{QSOID: qsoID}
	if logbookID == "" || qsoID == "" {
		return report, fmt.Errorf("%w: logbook_id and qso_id are required", ErrInvalidInput)
	}

	var q model.QSO
	if err := s.db.WithContext(ctx).
		Where("id = ? AND logbook_id = ?", qsoID, logbookID).
		First(&q).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return report, ErrQSONotFound
		}
		return report, fmt.Errorf("syncer: load QSO for remote update: %w", err)
	}

	targets, err := s.loadRealtimeTargets(ctx, logbookID, q.StationLocationID)
	if err != nil {
		return report, err
	}
	if len(targets) == 0 {
		return report, nil
	}

	now := time.Now().UTC()
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		prov := target.provider
		var (
			updated  bool
			skipped  bool
			authFail bool
			mutErr   error
		)
		switch prov {
		case ProviderHRDLog:
			updated, skipped, authFail, mutErr = s.updateRemoteHRDLog(ctx, logbookID, q, prior, target.cred)
		case ProviderHamQTH:
			updated, skipped, authFail, mutErr = s.updateRemoteHamQTH(ctx, logbookID, q, prior, target.cred)
		case ProviderDxQSO:
			updated, skipped, authFail, mutErr = s.updateRemoteDxQSO(ctx, logbookID, q, target.cred)
		case ProviderPOTACAT:
			updated, skipped, authFail, mutErr = s.updateRemotePOTACAT(ctx, logbookID, q, target.cred)
		case ProviderQRZ:
			updated, skipped, authFail, mutErr = s.updateRemoteQRZ(ctx, logbookID, q, target.cred, now)
		case ProviderClubLog:
			updated, skipped, authFail, mutErr = s.updateRemoteClubLog(ctx, logbookID, q, now)
		case ProviderEQSL, ProviderDCL, ProviderWebADIF:
			continue
		default:
			continue
		}

		if authFail {
			reason := "authentication rejected by provider"
			if mutErr != nil {
				reason = mutErr.Error()
			}
			s.disableRealtimeTarget(ctx, target, reason)
			report.Disabled = append(report.Disabled, prov)
			report.Errors++
			s.logger.WarnContext(ctx, "auto-disabled realtime sync after update authentication rejection",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"provider", prov,
				"error", mutErr,
			)
			continue
		}
		if mutErr != nil {
			report.Errors++
			s.logger.WarnContext(ctx, "remote QSO update failed",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"provider", prov,
				"error", mutErr,
			)
			continue
		}
		if updated {
			report.Updated = append(report.Updated, prov)
		} else if skipped {
			report.Skipped = append(report.Skipped, prov)
		}
	}

	return report, nil
}

// DeleteRemoteQSO propagates a local QSO deletion to every realtime-enabled provider
// that supports remote deletes (HRDlog, HamQTH v2, QRZ.com, ClubLog v1, DxQSO, POTACAT).
func (s *Service) DeleteRemoteQSO(ctx context.Context, snap QSOSnapshot) (MutationReport, error) {
	logbookID := strings.TrimSpace(snap.LogbookID)
	qsoID := strings.TrimSpace(snap.ID)
	report := MutationReport{QSOID: qsoID}
	if logbookID == "" || qsoID == "" {
		return report, fmt.Errorf("%w: snapshot logbook_id and id are required", ErrInvalidInput)
	}

	targets, err := s.loadRealtimeTargets(ctx, logbookID, snap.StationLocationID)
	if err != nil {
		return report, err
	}
	if len(targets) == 0 {
		return report, nil
	}

	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		prov := target.provider
		var (
			deleted  bool
			skipped  bool
			authFail bool
			mutErr   error
		)
		switch prov {
		case ProviderHRDLog:
			deleted, skipped, authFail, mutErr = s.deleteRemoteHRDLog(ctx, logbookID, snap, target.cred)
		case ProviderHamQTH:
			deleted, skipped, authFail, mutErr = s.deleteRemoteHamQTH(ctx, logbookID, snap, target.cred)
		case ProviderQRZ:
			deleted, skipped, authFail, mutErr = s.deleteRemoteQRZ(ctx, logbookID, snap, target.cred)
		case ProviderClubLog:
			deleted, skipped, authFail, mutErr = s.deleteRemoteClubLog(ctx, logbookID, snap)
		case ProviderDxQSO:
			deleted, skipped, authFail, mutErr = s.deleteRemoteDxQSO(ctx, logbookID, snap, target.cred)
		case ProviderPOTACAT:
			deleted, skipped, authFail, mutErr = s.deleteRemotePOTACAT(ctx, logbookID, snap, target.cred)
		case ProviderEQSL, ProviderDCL, ProviderWebADIF:
			continue
		default:
			continue
		}

		if authFail {
			reason := "authentication rejected by provider"
			if mutErr != nil {
				reason = mutErr.Error()
			}
			s.disableRealtimeTarget(ctx, target, reason)
			report.Disabled = append(report.Disabled, prov)
			report.Errors++
			s.logger.WarnContext(ctx, "auto-disabled realtime sync after delete authentication rejection",
				"logbook_id", logbookID,
				"qso_id", qsoID,
				"provider", prov,
				"error", mutErr,
			)
			continue
		}
		if mutErr != nil {
			report.Errors++
			s.logger.WarnContext(ctx, "remote QSO delete failed",
				"logbook_id", logbookID,
				"qso_id", qsoID,
				"provider", prov,
				"error", mutErr,
			)
			continue
		}
		if deleted {
			report.Deleted = append(report.Deleted, prov)
		} else if skipped {
			report.Skipped = append(report.Skipped, prov)
		}
	}

	return report, nil
}

func (s *Service) updateRemoteHRDLog(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	prior QSOSnapshot,
	cred model.StationLocationCredential,
) (updated, skipped, authFail bool, err error) {
	if q.HRDLogUploadStatus != adif.QSLSentYes {
		return false, true, false, nil
	}
	var linkedAccountID string
	if strings.TrimSpace(cred.Secret) == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderHRDLog)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		cred.Username = acct.Username
		cred.Secret = acct.Secret
		linkedAccountID = acct.ID
	}
	uploadCode := strings.TrimSpace(cred.Secret)
	if uploadCode == "" {
		return false, true, false, nil
	}
	callsign := strings.ToUpper(strings.TrimSpace(cred.Username))
	if callsign == "" {
		callsign = strings.ToUpper(strings.TrimSpace(q.StationCallsign))
	}

	form := url.Values{
		"Callsign": {callsign},
		"Code":     {uploadCode},
		"App":      {"SignalBook"},
		"Cmd":      {"UPDATE"},
		"ADIFKey":  {formatHRDLogADIFKey(prior)},
		"ADIFData": {formatQSOAsADIF(q, hrdLogExtraADIFFields(q))},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hrdLogEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build HRDlog update request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}

	affected, notFound, isAuthFail, parseErr := parseHRDLogMutationResponse("update", status, body)
	if isAuthFail {
		if linkedAccountID != "" {
			reason := "HRDlog rejected credentials"
			if parseErr != nil {
				reason = parseErr.Error()
			}
			s.disableProviderAccount(ctx, linkedAccountID, ProviderHRDLog, reason)
		}
		return false, false, true, parseErr
	}
	if parseErr != nil {
		return false, false, false, parseErr
	}
	if notFound {
		return false, true, false, nil
	}
	return affected, !affected, false, nil
}

func (s *Service) deleteRemoteHRDLog(
	ctx context.Context,
	logbookID string,
	snap QSOSnapshot,
	cred model.StationLocationCredential,
) (deleted, skipped, authFail bool, err error) {
	if snap.HRDLogUploadStatus != adif.QSLSentYes {
		return false, true, false, nil
	}
	var linkedAccountID string
	if strings.TrimSpace(cred.Secret) == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderHRDLog)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		cred.Username = acct.Username
		cred.Secret = acct.Secret
		linkedAccountID = acct.ID
	}
	uploadCode := strings.TrimSpace(cred.Secret)
	if uploadCode == "" {
		return false, true, false, nil
	}
	callsign := strings.ToUpper(strings.TrimSpace(cred.Username))
	if callsign == "" {
		callsign = strings.ToUpper(strings.TrimSpace(snap.StationCallsign))
	}

	form := url.Values{
		"Callsign": {callsign},
		"Code":     {uploadCode},
		"App":      {"SignalBook"},
		"Cmd":      {"DELETE"},
		"ADIFKey":  {formatHRDLogADIFKey(snap)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hrdLogEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build HRDlog delete request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}

	affected, notFound, isAuthFail, parseErr := parseHRDLogMutationResponse("delete", status, body)
	if isAuthFail {
		if linkedAccountID != "" {
			reason := "HRDlog rejected credentials"
			if parseErr != nil {
				reason = parseErr.Error()
			}
			s.disableProviderAccount(ctx, linkedAccountID, ProviderHRDLog, reason)
		}
		return false, false, true, parseErr
	}
	if parseErr != nil {
		return false, false, false, parseErr
	}
	if affected || notFound {
		return true, false, false, nil
	}
	return false, true, false, nil
}

func (s *Service) updateRemoteHamQTH(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	prior QSOSnapshot,
	cred model.StationLocationCredential,
) (updated, skipped, authFail bool, err error) {
	username := strings.TrimSpace(cred.Username)
	secret := cred.Secret
	var linkedAccountID string
	if strings.TrimSpace(secret) == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderHamQTH)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		username = strings.TrimSpace(acct.Username)
		secret = acct.Secret
		linkedAccountID = acct.ID
	}
	if strings.TrimSpace(secret) == "" || (!strings.HasPrefix(strings.TrimSpace(secret), "hqk_") && username == "") {
		return false, true, false, nil
	}

	token, _, isAuthFail, _, tokErr := s.resolveHamQTHBearerToken(ctx, username, secret, linkedAccountID)
	if tokErr != nil {
		if isAuthFail && linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderHamQTH, tokErr.Error())
		}
		return false, false, isAuthFail, tokErr
	}

	callsign := strings.ToUpper(strings.TrimSpace(q.StationCallsign))
	if callsign == "" {
		callsign = strings.ToUpper(strings.TrimSpace(username))
	}
	origDate, origTime := adif.FormatDateTime(prior.QSOStart)
	payload := struct {
		Original map[string]string `json:"original"`
		QSO      map[string]string `json:"qso"`
		Callsign string            `json:"callsign,omitempty"`
	}{
		Original: map[string]string{
			"call":     strings.ToUpper(strings.TrimSpace(prior.Call)),
			"qso_date": origDate,
			"time_on":  origTime,
			"band":     strings.ToLower(strings.TrimSpace(prior.Band)),
			"mode":     normalizeHamQTHMode(prior.Mode),
		},
		QSO:      qsoToHamQTHFields(q),
		Callsign: callsign,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: marshal HamQTH update payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, hamQTHQSOEndpoint, bytes.NewReader(raw))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build HamQTH update request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+trimBearerPrefix(token))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	status, body, headers, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}
	switch status {
	case http.StatusOK, http.StatusNoContent:
		return true, false, false, nil
	case http.StatusNotFound:
		return false, true, false, nil
	case http.StatusUnauthorized:
		reason := extractProblemJSONReason(body, "HamQTH rejected credentials (HTTP 401)")
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderHamQTH, reason)
		}
		return false, false, true, fmt.Errorf("hamqth rejected credentials: %s", reason)
	case http.StatusForbidden:
		reason := extractProblemJSONReason(body, "HamQTH callsign not managed by account (HTTP 403)")
		return false, false, false, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
	case http.StatusTooManyRequests:
		s.recordHamQTHRateLimit(ctx, linkedAccountID, headers)
		reason := extractProblemJSONReason(body, "HamQTH rate limited update (HTTP 429)")
		return false, false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		reason := extractProblemJSONReason(body, fmt.Sprintf("HamQTH rejected update (HTTP %d)", status))
		return false, false, false, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
	default:
		reason := extractProblemJSONReason(body, fmt.Sprintf("HTTP %d", status))
		return false, false, false, fmt.Errorf("hamqth update failed (HTTP %d): %s", status, reason)
	}
}

func (s *Service) deleteRemoteHamQTH(
	ctx context.Context,
	logbookID string,
	snap QSOSnapshot,
	cred model.StationLocationCredential,
) (deleted, skipped, authFail bool, err error) {
	username := strings.TrimSpace(cred.Username)
	secret := cred.Secret
	var linkedAccountID string
	if strings.TrimSpace(secret) == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderHamQTH)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		username = strings.TrimSpace(acct.Username)
		secret = acct.Secret
		linkedAccountID = acct.ID
	}
	if strings.TrimSpace(secret) == "" || (!strings.HasPrefix(strings.TrimSpace(secret), "hqk_") && username == "") {
		return false, true, false, nil
	}

	token, _, isAuthFail, _, tokErr := s.resolveHamQTHBearerToken(ctx, username, secret, linkedAccountID)
	if tokErr != nil {
		if isAuthFail && linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderHamQTH, tokErr.Error())
		}
		return false, false, isAuthFail, tokErr
	}

	qsoDate, timeOn := adif.FormatDateTime(snap.QSOStart)
	params := url.Values{
		"call":     {strings.ToUpper(strings.TrimSpace(snap.Call))},
		"qso_date": {qsoDate},
		"time_on":  {timeOn},
		"band":     {strings.ToLower(strings.TrimSpace(snap.Band))},
		"mode":     {normalizeHamQTHMode(snap.Mode)},
	}
	callsign := strings.ToUpper(strings.TrimSpace(snap.StationCallsign))
	if callsign == "" {
		callsign = strings.ToUpper(strings.TrimSpace(username))
	}
	if callsign != "" {
		params.Set("callsign", callsign)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, hamQTHQSOEndpoint+"?"+params.Encode(), http.NoBody)
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build HamQTH delete request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+trimBearerPrefix(token))
	req.Header.Set("Accept", "application/json")

	status, body, headers, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}
	switch status {
	case http.StatusOK, http.StatusNoContent, http.StatusNotFound:
		return true, false, false, nil
	case http.StatusUnauthorized:
		reason := extractProblemJSONReason(body, "HamQTH rejected credentials (HTTP 401)")
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderHamQTH, reason)
		}
		return false, false, true, fmt.Errorf("hamqth rejected credentials: %s", reason)
	case http.StatusForbidden:
		reason := extractProblemJSONReason(body, "HamQTH callsign not managed by account (HTTP 403)")
		return false, false, false, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
	case http.StatusTooManyRequests:
		s.recordHamQTHRateLimit(ctx, linkedAccountID, headers)
		reason := extractProblemJSONReason(body, "HamQTH rate limited delete (HTTP 429)")
		return false, false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		reason := extractProblemJSONReason(body, fmt.Sprintf("HamQTH rejected delete (HTTP %d)", status))
		return false, false, false, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
	default:
		reason := extractProblemJSONReason(body, fmt.Sprintf("HTTP %d", status))
		return false, false, false, fmt.Errorf("hamqth delete failed (HTTP %d): %s", status, reason)
	}
}

func (s *Service) updateRemoteDxQSO(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
) (updated, skipped, authFail bool, err error) {
	if strings.TrimSpace(q.DxQSOQSOID) == "" {
		return false, true, false, nil
	}
	vendorToken := buildkeys.Resolve(s.dxQSOVendorToken, buildkeys.DxQSOVendorToken)
	if vendorToken == "" {
		return false, false, false, ErrMissingDxQSOVendorToken
	}
	stationToken := trimBearerPrefix(cred.Secret)
	var linkedAccountID string
	if stationToken == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderDxQSO)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		stationToken = trimBearerPrefix(acct.Secret)
		linkedAccountID = acct.ID
	}
	if stationToken == "" {
		return false, true, false, nil
	}
	endpoint := strings.TrimSpace(cred.EndpointURL)
	if endpoint == "" {
		endpoint = defaultDxQSOEndpoint
	}

	resp, status, body, err := s.postDxQSOUpload(ctx, endpoint, vendorToken, stationToken, []model.QSO{q})
	if err != nil {
		return false, false, false, err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		isAuthFail, rateLimited, reason := classifyDxQSOError(status, body)
		if isAuthFail {
			if linkedAccountID != "" {
				s.disableProviderAccount(ctx, linkedAccountID, ProviderDxQSO, reason)
			}
			return false, false, true, fmt.Errorf("dxqso rejected credentials: %s", reason)
		}
		if rateLimited {
			return false, false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
		}
		if status == http.StatusBadRequest {
			return false, false, false, fmt.Errorf("%w: dxqso rejected update (HTTP %d): %s", ErrPermanentRejection, status, reason)
		}
		return false, false, false, fmt.Errorf("dxqso update failed (HTTP %d): %s", status, reason)
	}
	if resp.Rejected > 0 {
		itemReason := ""
		action := ""
		if len(resp.Results) > 0 {
			action = strings.TrimSpace(resp.Results[0].Action)
			itemReason = strings.TrimSpace(resp.Results[0].Reason)
		}
		lowerReason := strings.ToLower(itemReason + " " + resp.Message)
		if strings.EqualFold(action, "rejected") &&
			(strings.Contains(lowerReason, "confirm") || strings.Contains(lowerReason, "immutable") || strings.Contains(lowerReason, "qsl")) {
			return false, true, false, nil
		}
		reason := itemReason
		if reason == "" {
			reason = strings.TrimSpace(resp.Message)
		}
		if reason == "" {
			reason = "rejected by DxQSO"
		}
		return false, false, false, fmt.Errorf("dxqso rejected update: %s", reason)
	}
	if len(resp.Results) > 0 {
		if extID := extractDxQSOID(resp.Results[0].QSOID); extID != "" && extID != q.DxQSOQSOID {
			if dbErr := s.db.WithContext(ctx).
				Model(&model.QSO{}).
				Where("id = ? AND logbook_id = ?", q.ID, logbookID).
				UpdateColumn("dxqso_qso_id", extID).Error; dbErr != nil {
				s.logger.WarnContext(ctx, "failed to update DxQSO external QSO ID",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"dxqso_qso_id", extID,
					"error", dbErr,
				)
			}
		}
	}
	return true, false, false, nil
}

func (s *Service) deleteRemoteDxQSO(
	ctx context.Context,
	logbookID string,
	snap QSOSnapshot,
	cred model.StationLocationCredential,
) (deleted, skipped, authFail bool, err error) {
	extID := strings.TrimSpace(snap.DxQSOQSOID)
	if extID == "" {
		return false, true, false, nil
	}
	vendorToken := buildkeys.Resolve(s.dxQSOVendorToken, buildkeys.DxQSOVendorToken)
	if vendorToken == "" {
		return false, false, false, ErrMissingDxQSOVendorToken
	}
	stationToken := trimBearerPrefix(cred.Secret)
	var linkedAccountID string
	if stationToken == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderDxQSO)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		stationToken = trimBearerPrefix(acct.Secret)
		linkedAccountID = acct.ID
	}
	if stationToken == "" {
		return false, true, false, nil
	}

	raw, err := json.Marshal(struct {
		QSOIDs []string `json:"qso_ids"`
	}{
		QSOIDs: []string{extID},
	})
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: marshal DxQSO delete payload: %w", err)
	}

	endpoint := dxqsoDeleteEndpoint(cred.EndpointURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build DxQSO delete request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+trimBearerPrefix(vendorToken))
	req.Header.Set("dxqso-station-token", "Bearer "+trimBearerPrefix(stationToken))

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		isAuthFail, rateLimited, reason := classifyDxQSOError(status, body)
		if isAuthFail {
			if linkedAccountID != "" {
				s.disableProviderAccount(ctx, linkedAccountID, ProviderDxQSO, reason)
			}
			return false, false, true, fmt.Errorf("dxqso rejected credentials: %s", reason)
		}
		if rateLimited {
			return false, false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
		}
		if status == http.StatusBadRequest {
			return false, false, false, fmt.Errorf("%w: dxqso rejected delete (HTTP %d): %s", ErrPermanentRejection, status, reason)
		}
		return false, false, false, fmt.Errorf("dxqso delete failed (HTTP %d): %s", status, reason)
	}

	var resp struct {
		Deleted  int `json:"deleted"`
		Rejected int `json:"rejected"`
		Message  string `json:"message"`
		Results  []struct {
			Action string `json:"action"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"results"`
	}
	if len(bytes.TrimSpace(body)) > 0 {
		_ = json.Unmarshal(body, &resp)
	}
	if len(resp.Results) > 0 {
		act := strings.ToLower(strings.TrimSpace(resp.Results[0].Action))
		if act == "" {
			act = strings.ToLower(strings.TrimSpace(resp.Results[0].Status))
		}
		switch act {
		case "deleted", "already_deleted", "not_found":
			return true, false, false, nil
		case "rejected":
			return false, true, false, nil
		}
	}
	if resp.Rejected > 0 && resp.Deleted == 0 {
		return false, true, false, nil
	}
	return true, false, false, nil
}

func (s *Service) updateRemotePOTACAT(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
) (updated, skipped, authFail bool, err error) {
	apiKey := trimBearerPrefix(cred.Secret)
	var linkedAccountID string
	if apiKey == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderPOTACAT)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		apiKey = trimBearerPrefix(acct.Secret)
		linkedAccountID = acct.ID
	}
	if apiKey == "" {
		return false, true, false, nil
	}
	endpoint := strings.TrimRight(strings.TrimSpace(cred.EndpointURL), "/")
	if endpoint == "" {
		endpoint = defaultPOTACATEndpoint
	}

	rawJSON, err := json.Marshal(qsoToPOTACATContact(q))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: marshal POTACAT update payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, endpoint+"/"+url.PathEscape(q.ID), bytes.NewReader(rawJSON))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build POTACAT update request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("X-Program-Id", potacatProgramID)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}
	if status == http.StatusOK || status == http.StatusNoContent {
		return true, false, false, nil
	}
	if status == http.StatusNotFound {
		return false, true, false, nil
	}

	isAuthFail, rateLimited, _, _, _, reason := classifyPOTACATError(status, body)
	if isAuthFail {
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderPOTACAT, reason)
		}
		return false, false, true, fmt.Errorf("potacat rejected credentials: %s", reason)
	}
	if rateLimited {
		return false, false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
	}
	if status == http.StatusBadRequest || status == http.StatusConflict || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity {
		return false, false, false, fmt.Errorf("%w: potacat rejected update (HTTP %d): %s", ErrPermanentRejection, status, reason)
	}
	return false, false, false, fmt.Errorf("potacat update failed (HTTP %d): %s", status, reason)
}

func (s *Service) deleteRemotePOTACAT(
	ctx context.Context,
	logbookID string,
	snap QSOSnapshot,
	cred model.StationLocationCredential,
) (deleted, skipped, authFail bool, err error) {
	apiKey := trimBearerPrefix(cred.Secret)
	var linkedAccountID string
	if apiKey == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderPOTACAT)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		apiKey = trimBearerPrefix(acct.Secret)
		linkedAccountID = acct.ID
	}
	if apiKey == "" {
		return false, true, false, nil
	}
	endpoint := strings.TrimRight(strings.TrimSpace(cred.EndpointURL), "/")
	if endpoint == "" {
		endpoint = defaultPOTACATEndpoint
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint+"/"+url.PathEscape(snap.ID), http.NoBody)
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build POTACAT delete request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("X-Program-Id", potacatProgramID)
	req.Header.Set("Accept", "application/json")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}
	if status == http.StatusOK || status == http.StatusNoContent || status == http.StatusNotFound {
		return true, false, false, nil
	}

	isAuthFail, rateLimited, _, _, _, reason := classifyPOTACATError(status, body)
	if isAuthFail {
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderPOTACAT, reason)
		}
		return false, false, true, fmt.Errorf("potacat rejected credentials: %s", reason)
	}
	if rateLimited {
		return false, false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
	}
	if status == http.StatusBadRequest || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return false, false, false, fmt.Errorf("%w: potacat rejected delete (HTTP %d): %s", ErrPermanentRejection, status, reason)
	}
	return false, false, false, fmt.Errorf("potacat delete failed (HTTP %d): %s", status, reason)
}

func (s *Service) updateRemoteQRZ(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
	now time.Time,
) (updated, skipped, authFail bool, err error) {
	if strings.TrimSpace(q.QRZLogID) == "" || q.QRZQSLRcvd == adif.QSLRcvdYes {
		return false, true, false, nil
	}
	apiKey := strings.TrimSpace(cred.Secret)
	var linkedAccountID string
	if apiKey == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderQRZ)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		apiKey = strings.TrimSpace(acct.Secret)
		linkedAccountID = acct.ID
	}
	if apiKey == "" {
		return false, true, false, nil
	}

	form := url.Values{
		"ACTION": {"INSERT"},
		"OPTION": {"REPLACE"},
		"KEY":    {apiKey},
		"ADIF":   {formatQSOAsADIF(q)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, qrzLogbookEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build QRZ replace request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}

	vals := parseQRZResponse(body)
	result := strings.ToUpper(vals["RESULT"])
	reason := strings.TrimSpace(vals["REASON"])
	if isQRZAuthFailure(status, result, reason) {
		if reason == "" {
			reason = fmt.Sprintf("QRZ rejected credentials (HTTP %d, RESULT=%s)", status, result)
		}
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderQRZ, reason)
		}
		return false, false, true, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status == http.StatusTooManyRequests {
		return false, false, false, fmt.Errorf("%w: QRZ returned HTTP 429", ErrRateLimited)
	}
	if status != http.StatusOK || (result != "OK" && result != "REPLACE") {
		if reason == "" {
			reason = fmt.Sprintf("HTTP %d, RESULT=%s", status, result)
		}
		return false, false, false, fmt.Errorf("syncer: QRZ replace failed: %s", reason)
	}

	if newLogID := strings.TrimSpace(vals["LOGID"]); newLogID != "" && newLogID != q.QRZLogID {
		if dbErr := s.db.WithContext(ctx).
			Model(&model.QSO{}).
			Where("id = ? AND logbook_id = ?", q.ID, logbookID).
			Updates(map[string]any{
				"qrz_log_id":      newLogID,
				"qrz_upload_date": &now,
				"updated_at":      now,
			}).Error; dbErr != nil {
			s.logger.WarnContext(ctx, "failed to update QRZ log ID after replace",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"qrz_log_id", newLogID,
				"error", dbErr,
			)
		}
	}
	return true, false, false, nil
}

func (s *Service) deleteRemoteQRZ(
	ctx context.Context,
	logbookID string,
	snap QSOSnapshot,
	cred model.StationLocationCredential,
) (deleted, skipped, authFail bool, err error) {
	logID := strings.TrimSpace(snap.QRZLogID)
	if logID == "" {
		return false, true, false, nil
	}
	apiKey := strings.TrimSpace(cred.Secret)
	var linkedAccountID string
	if apiKey == "" {
		_, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderQRZ)
		if acctErr != nil {
			if errors.Is(acctErr, ErrNoCredentials) {
				return false, true, false, nil
			}
			return false, false, false, acctErr
		}
		apiKey = strings.TrimSpace(acct.Secret)
		linkedAccountID = acct.ID
	}
	if apiKey == "" {
		return false, true, false, nil
	}

	form := url.Values{
		"KEY":    {apiKey},
		"ACTION": {"DELETE"},
		"LOGIDS": {logID},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, qrzLogbookEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build QRZ delete request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}

	vals := parseQRZResponse(body)
	result := strings.ToUpper(vals["RESULT"])
	reason := strings.TrimSpace(vals["REASON"])
	if isQRZAuthFailure(status, result, reason) {
		if reason == "" {
			reason = fmt.Sprintf("QRZ rejected credentials (HTTP %d, RESULT=%s)", status, result)
		}
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderQRZ, reason)
		}
		return false, false, true, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status == http.StatusTooManyRequests {
		return false, false, false, fmt.Errorf("%w: QRZ returned HTTP 429", ErrRateLimited)
	}
	if status == http.StatusOK && (result == "OK" || strings.Contains(strings.ToLower(reason), "not found")) {
		return true, false, false, nil
	}
	if reason == "" {
		reason = fmt.Sprintf("HTTP %d, RESULT=%s", status, result)
	}
	return false, false, false, fmt.Errorf("syncer: QRZ delete failed: %s", reason)
}

func (s *Service) deleteClubLogQSOByID(
	ctx context.Context,
	token, operatorCall, acctID, clubLogQSOID string,
) (authFail bool, err error) {
	status, body, _, rateLimited, reqErr := s.doClubLogRequest(
		ctx,
		http.MethodDelete,
		clubLogAPIBase+"/qso/"+url.PathEscape(clubLogQSOID),
		token,
		operatorCall,
		acctID,
		"",
		nil,
	)
	if rateLimited {
		if reqErr == nil {
			reqErr = ErrRateLimited
		}
		return false, reqErr
	}
	if reqErr != nil {
		return false, reqErr
	}
	if status == http.StatusOK || status == http.StatusNoContent || status == http.StatusNotFound {
		return false, nil
	}
	if status == http.StatusUnauthorized {
		reason := extractProblemJSONReason(body, "ClubLog rejected token (HTTP 401)")
		s.disableProviderAccount(ctx, acctID, ProviderClubLog, reason)
		return true, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status == http.StatusForbidden {
		reason := extractProblemJSONReason(body, "ClubLog callsign not on account (HTTP 403)")
		return true, fmt.Errorf("%w: %w: %s", ErrPermanentRejection, errClubLogForbidden, reason)
	}
	reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog delete returned HTTP %d", status))
	return false, fmt.Errorf("syncer: ClubLog delete failed (HTTP %d): %s", status, reason)
}

func (s *Service) updateRemoteClubLog(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	now time.Time,
) (updated, skipped, authFail bool, err error) {
	clubLogQSOID := strings.TrimSpace(q.ClubLogQSOID)
	if clubLogQSOID == "" || q.ClubLogQSLRcvd == adif.QSLRcvdYes {
		return false, true, false, nil
	}
	_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderClubLog)
	if err != nil {
		if errors.Is(err, ErrNoCredentials) {
			return false, true, false, nil
		}
		return false, false, false, err
	}
	token := strings.TrimSpace(acct.Secret)
	operatorCall := strings.ToUpper(strings.TrimSpace(acct.Username))
	if token == "" || operatorCall == "" || strings.Contains(operatorCall, "@") {
		return false, true, false, nil
	}
	if !strings.HasPrefix(token, "cl_") {
		return false, false, true, fmt.Errorf("%w: ClubLog v1 API token must start with cl_", ErrAccountDisabled)
	}

	if delAuthFail, delErr := s.deleteClubLogQSOByID(ctx, token, operatorCall, acct.ID, clubLogQSOID); delErr != nil {
		return false, false, delAuthFail, delErr
	}

	uploaded, upAuthFail, rateLimited, upErr := s.uploadClubLogSingleQSO(ctx, logbookID, token, operatorCall, acct.ID, q, now)
	if errors.Is(upErr, errClubLogForbidden) {
		upAuthFail = true
	}
	if rateLimited && upErr == nil {
		upErr = ErrRateLimited
	}
	if upErr != nil {
		return false, false, upAuthFail, upErr
	}
	return uploaded, !uploaded, false, nil
}

func (s *Service) deleteRemoteClubLog(
	ctx context.Context,
	logbookID string,
	snap QSOSnapshot,
) (deleted, skipped, authFail bool, err error) {
	clubLogQSOID := strings.TrimSpace(snap.ClubLogQSOID)
	if clubLogQSOID == "" {
		return false, true, false, nil
	}
	_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderClubLog)
	if err != nil {
		if errors.Is(err, ErrNoCredentials) {
			return false, true, false, nil
		}
		return false, false, false, err
	}
	token := strings.TrimSpace(acct.Secret)
	operatorCall := strings.ToUpper(strings.TrimSpace(acct.Username))
	if token == "" || operatorCall == "" || strings.Contains(operatorCall, "@") {
		return false, true, false, nil
	}
	if !strings.HasPrefix(token, "cl_") {
		return false, false, true, fmt.Errorf("%w: ClubLog v1 API token must start with cl_", ErrAccountDisabled)
	}

	if delAuthFail, delErr := s.deleteClubLogQSOByID(ctx, token, operatorCall, acct.ID, clubLogQSOID); delErr != nil {
		return false, false, delAuthFail, delErr
	}
	return true, false, false, nil
}
