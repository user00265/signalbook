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

	"github.com/user00265/signalbook/internal/buildkeys"
	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
)

// RealtimeReport summarizes a single-QSO realtime push across all enabled providers
// on the QSO's station location.
type RealtimeReport struct {
	QSOID    string   `json:"qso_id"`
	Pushed   []string `json:"pushed"`
	Disabled []string `json:"disabled,omitempty"`
	Errors   int      `json:"errors"`
}

// PushRealtimeQSO pushes a single newly logged QSO to every realtime-capable provider
// enabled on the QSO's station location (QRZ, ClubLog, HRDlog, WebADIF/QO-100, DxQSO).
// Bulk imports (ADIF, SimpleFLE, CLI) must not invoke this; they rely on batch uploaders.
// On an explicit authentication rejection, realtime_enabled is automatically turned off
// on that station-location credential to prevent repeated failed requests.
func (s *Service) PushRealtimeQSO(ctx context.Context, logbookID, qsoID string) (RealtimeReport, error) {
	logbookID = strings.TrimSpace(logbookID)
	qsoID = strings.TrimSpace(qsoID)
	report := RealtimeReport{QSOID: qsoID, Pushed: make([]string, 0)}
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
		return report, fmt.Errorf("syncer: load QSO for realtime push: %w", err)
	}
	if strings.TrimSpace(q.StationLocationID) == "" {
		return report, nil
	}

	var creds []model.StationLocationCredential
	if err := s.db.WithContext(ctx).
		Where("station_location_id = ? AND realtime_enabled = ?", q.StationLocationID, true).
		Find(&creds).Error; err != nil {
		return report, fmt.Errorf("syncer: load realtime station credentials: %w", err)
	}
	if len(creds) == 0 {
		return report, nil
	}

	now := time.Now().UTC()
	for _, cred := range creds {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		prov := strings.ToLower(strings.TrimSpace(cred.Provider))
		var (
			pushed   bool
			authFail bool
			pushErr  error
		)
		switch prov {
		case locCredQRZ, ProviderQRZ:
			pushed, authFail, pushErr = s.pushRealtimeQRZ(ctx, logbookID, q, cred, now)
		case ProviderClubLog:
			pushed, authFail, pushErr = s.pushRealtimeClubLog(ctx, logbookID, q, now)
		case locCredHRDLog:
			pushed, authFail, pushErr = s.pushRealtimeHRDLog(ctx, logbookID, q, cred, now)
		case locCredWebADIF:
			pushed, authFail, pushErr = s.pushRealtimeWebADIF(ctx, q, cred)
		case locCredDxQSO:
			pushed, authFail, pushErr = s.pushRealtimeDxQSO(ctx, q, cred)
		default:
			continue
		}

		if authFail {
			if err := s.db.WithContext(ctx).
				Model(&model.StationLocationCredential{}).
				Where("id = ?", cred.ID).
				Updates(map[string]any{
					"realtime_enabled": false,
					"updated_at":       now,
				}).Error; err != nil {
				s.logger.WarnContext(ctx, "failed to auto-disable realtime credential after auth error",
					"credential_id", cred.ID,
					"provider", prov,
					"error", err,
				)
			}
			report.Disabled = append(report.Disabled, prov)
			report.Errors++
			s.logger.WarnContext(ctx, "auto-disabled realtime push after authentication rejection",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"provider", prov,
				"error", pushErr,
			)
			continue
		}

		if pushErr != nil {
			report.Errors++
			s.logger.WarnContext(ctx, "realtime QSO push failed",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"provider", prov,
				"error", pushErr,
			)
			continue
		}

		if pushed {
			report.Pushed = append(report.Pushed, prov)
		}
	}

	return report, nil
}

func (s *Service) pushRealtimeQRZ(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
	now time.Time,
) (bool, bool, error) {
	apiKey := strings.TrimSpace(cred.Secret)
	if apiKey == "" || q.QRZUploadStatus == radio.QSLSentYes {
		return false, false, nil
	}
	form := url.Values{
		"ACTION": {"INSERT"},
		"KEY":    {apiKey},
		"OPTION": {"REPLACE"},
		"ADIF":   {formatQSOAsADIF(q)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, qrzLogbookEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, err
	}
	vals, _ := url.ParseQuery(strings.TrimSpace(string(body)))
	result := strings.ToUpper(vals.Get("RESULT"))
	reason := strings.TrimSpace(vals.Get("REASON"))
	if status == http.StatusUnauthorized || status == http.StatusForbidden ||
		strings.Contains(strings.ToLower(reason), "invalid api key") ||
		strings.Contains(strings.ToLower(reason), "unauthorized") {
		return false, true, fmt.Errorf("qrz rejected credentials: %s", reason)
	}
	if status != http.StatusOK || (result != "OK" && result != "PARTIAL") {
		return false, false, fmt.Errorf("qrz rejected realtime QSO (status=%d result=%s reason=%s)", status, result, reason)
	}
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id = ? AND logbook_id = ?", q.ID, logbookID).
		Updates(map[string]any{
			"qrz_upload_status": radio.QSLSentYes,
			"qrz_upload_date":   &now,
			"updated_at":        now,
		}).Error; err != nil {
		return false, false, err
	}
	return true, false, nil
}

func (s *Service) pushRealtimeClubLog(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	now time.Time,
) (bool, bool, error) {
	if q.ClubLogUploadStatus == radio.QSLSentYes {
		return false, false, nil
	}
	apiKey := buildkeys.Resolve(s.clubLogAPIKey, buildkeys.ClubLogAPIKey)
	if apiKey == "" {
		return false, false, ErrMissingClubLogAPIKey
	}
	_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderClubLog)
	if err != nil {
		return false, false, err
	}
	email := strings.TrimSpace(acct.Username)
	password := acct.Secret
	callsign := strings.ToUpper(strings.TrimSpace(q.StationCallsign))
	if email == "" || password == "" || callsign == "" {
		return false, false, ErrNoCredentials
	}

	form := url.Values{
		"email":    {email},
		"password": {password},
		"callsign": {callsign},
		"api":      {apiKey},
		"adif":     {formatQSOAsADIF(q)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, clubLogEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return false, true, fmt.Errorf("clublog rejected credentials (HTTP %d): %s", status, strings.TrimSpace(string(body)))
	}
	if status != http.StatusOK {
		return false, false, fmt.Errorf("clublog rejected realtime QSO (HTTP %d): %s", status, strings.TrimSpace(string(body)))
	}
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id = ? AND logbook_id = ?", q.ID, logbookID).
		Updates(map[string]any{
			"clublog_upload_status": radio.QSLSentYes,
			"clublog_upload_date":   &now,
			"updated_at":            now,
		}).Error; err != nil {
		return false, false, err
	}
	return true, false, nil
}

func (s *Service) pushRealtimeHRDLog(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
	now time.Time,
) (bool, bool, error) {
	uploadCode := strings.TrimSpace(cred.Secret)
	if uploadCode == "" || q.HRDLogUploadStatus == radio.QSLSentYes {
		return false, false, nil
	}
	callsign := strings.ToUpper(strings.TrimSpace(cred.Username))
	if callsign == "" {
		callsign = strings.ToUpper(strings.TrimSpace(q.StationCallsign))
	}
	form := url.Values{
		"Callsign": {callsign},
		"Code":     {uploadCode},
		"App":      {"SignalBook"},
		"ADIFData": {formatQSOAsADIF(q)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hrdLogEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, err
	}
	lowerBody := strings.ToLower(string(body))
	if status == http.StatusUnauthorized || status == http.StatusForbidden ||
		strings.Contains(lowerBody, "unknown user") || strings.Contains(lowerBody, "invalid code") {
		return false, true, fmt.Errorf("hrdlog rejected credentials (HTTP %d)", status)
	}
	if status != http.StatusOK || strings.Contains(lowerBody, "<error>") {
		return false, false, fmt.Errorf("hrdlog rejected realtime QSO (HTTP %d)", status)
	}
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id = ? AND logbook_id = ?", q.ID, logbookID).
		Updates(map[string]any{
			"hrdlog_upload_status": radio.QSLSentYes,
			"hrdlog_upload_date":   &now,
			"updated_at":           now,
		}).Error; err != nil {
		return false, false, err
	}
	return true, false, nil
}

func (s *Service) pushRealtimeWebADIF(
	ctx context.Context,
	q model.QSO,
	cred model.StationLocationCredential,
) (bool, bool, error) {
	apiKey := strings.TrimSpace(cred.Secret)
	if apiKey == "" {
		return false, false, nil
	}
	endpoint := strings.TrimRight(strings.TrimSpace(cred.EndpointURL), "/")
	if endpoint == "" {
		endpoint = defaultWebADIFBaseURL
	}
	endpoint += "/qso"

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(formatQSOAsADIF(q)))
	if err != nil {
		return false, false, err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	req.Header.Set("X-API-Key", apiKey)

	status, _, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return false, true, fmt.Errorf("webadif rejected credentials (HTTP %d)", status)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return false, false, fmt.Errorf("webadif rejected realtime QSO (HTTP %d)", status)
	}
	return true, false, nil
}

func (s *Service) pushRealtimeDxQSO(
	ctx context.Context,
	q model.QSO,
	cred model.StationLocationCredential,
) (bool, bool, error) {
	token := strings.TrimSpace(cred.Secret)
	if token == "" {
		return false, false, nil
	}
	endpoint := strings.TrimSpace(cred.EndpointURL)
	if endpoint == "" {
		endpoint = defaultDxQSOEndpoint
	}
	payload, err := json.Marshal(map[string]any{
		"adif": formatQSOAsADIF(q),
	})
	if err != nil {
		return false, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return false, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	status, _, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return false, true, fmt.Errorf("dxqso rejected credentials (HTTP %d)", status)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return false, false, fmt.Errorf("dxqso rejected realtime QSO (HTTP %d)", status)
	}
	return true, false, nil
}
