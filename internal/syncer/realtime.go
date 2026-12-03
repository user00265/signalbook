package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/buildkeys"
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
// enabled on the QSO's station location (QRZ, ClubLog, HRDlog, WebADIF/QO-100, DxQSO, POTACAT, HamQTH).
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
		Where("station_location_id = ? AND realtime_enabled = ? AND disabled = ?", q.StationLocationID, true, false).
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
			pushed, authFail, pushErr = s.pushRealtimeWebADIF(ctx, logbookID, q, cred)
		case locCredDxQSO:
			pushed, authFail, pushErr = s.pushRealtimeDxQSO(ctx, logbookID, q, cred)
		case locCredPOTACAT:
			pushed, authFail, pushErr = s.pushRealtimePOTACAT(ctx, logbookID, q, cred)
		case locCredHamQTH:
			pushed, authFail, pushErr = s.pushRealtimeHamQTH(ctx, logbookID, q, cred)
		default:
			continue
		}

		if authFail {
			reason := "authentication rejected by provider"
			if pushErr != nil {
				reason = pushErr.Error()
			}
			s.disableLocationCredential(ctx, cred.ID, prov, reason)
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
	if q.QRZUploadStatus == adif.QSLSentYes {
		return false, false, nil
	}
	apiKey := strings.TrimSpace(cred.Secret)
	var linkedAccountID string
	if apiKey == "" {
		_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderQRZ)
		if err != nil {
			return false, false, err
		}
		apiKey = strings.TrimSpace(acct.Secret)
		linkedAccountID = acct.ID
	}
	if apiKey == "" {
		return false, false, nil
	}
	uploaded, authFail, _, err := s.insertQRZQSO(ctx, logbookID, apiKey, q, now)
	if authFail && linkedAccountID != "" {
		reason := "QRZ rejected credentials"
		if err != nil {
			reason = err.Error()
		}
		s.disableProviderAccount(ctx, linkedAccountID, ProviderQRZ, reason)
	}
	return uploaded, authFail, err
}

func (s *Service) pushRealtimeClubLog(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	now time.Time,
) (bool, bool, error) {
	if q.ClubLogUploadStatus == adif.QSLSentYes {
		return false, false, nil
	}
	_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderClubLog)
	if err != nil {
		return false, false, err
	}
	token := strings.TrimSpace(acct.Secret)
	operatorCall := strings.ToUpper(strings.TrimSpace(acct.Username))
	if token == "" || operatorCall == "" || strings.Contains(operatorCall, "@") {
		return false, false, ErrNoCredentials
	}
	if !strings.HasPrefix(token, "cl_") {
		return false, true, fmt.Errorf("%w: ClubLog v1 API token must start with cl_", ErrAccountDisabled)
	}
	uploaded, authFail, rateLimited, err := s.uploadClubLogSingleQSO(ctx, logbookID, token, operatorCall, acct.ID, q, now)
	if errors.Is(err, errClubLogForbidden) {
		authFail = true
	}
	if rateLimited && err == nil {
		err = ErrRateLimited
	}
	return uploaded, authFail, err
}

func (s *Service) pushRealtimeHRDLog(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
	now time.Time,
) (bool, bool, error) {
	if strings.TrimSpace(cred.Secret) == "" || q.HRDLogUploadStatus == adif.QSLSentYes {
		return false, false, nil
	}
	uploaded, _, authFail, err := s.uploadHRDLogQSO(ctx, logbookID, q, cred, now)
	return uploaded, authFail, err
}

func (s *Service) pushRealtimeWebADIF(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
) (bool, bool, error) {
	apiKey := strings.TrimSpace(cred.Secret)
	var linkedAccountID string
	if apiKey == "" {
		_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderWebADIF)
		if err != nil {
			return false, false, err
		}
		apiKey = strings.TrimSpace(acct.Secret)
		linkedAccountID = acct.ID
	}
	if apiKey == "" {
		return false, false, nil
	}
	endpoint := strings.TrimRight(strings.TrimSpace(cred.EndpointURL), "/")
	if endpoint == "" {
		endpoint = defaultWebADIFBaseURL
	}
	if !strings.HasSuffix(strings.ToLower(endpoint), "/qso") {
		endpoint += "/qso"
	}
	if isQO100Endpoint(endpoint) && !isQO100QSO(q) {
		return false, false, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(formatQSOAsADIF(q)))
	if err != nil {
		return false, false, err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	req.Header.Set("X-API-Key", apiKey)

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		reason := extractJSONErrorReason(body, fmt.Sprintf("webadif rejected credentials (HTTP %d)", status))
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderWebADIF, reason)
		}
		return false, true, fmt.Errorf("webadif rejected credentials: %s", reason)
	}
	if status == http.StatusTooManyRequests {
		reason := extractJSONErrorReason(body, "webadif rate limited (HTTP 429)")
		return false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
	}
	if status == http.StatusBadRequest || status == http.StatusMethodNotAllowed || status == http.StatusNotAcceptable {
		reason := extractJSONErrorReason(body, fmt.Sprintf("HTTP %d", status))
		return false, false, fmt.Errorf("%w: webadif rejected realtime QSO (HTTP %d): %s", ErrPermanentRejection, status, reason)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		reason := extractJSONErrorReason(body, fmt.Sprintf("HTTP %d", status))
		return false, false, fmt.Errorf("webadif rejected realtime QSO (HTTP %d): %s", status, reason)
	}
	if cred.ID != "" {
		qUpdatedAt := q.UpdatedAt.UTC()
		s.updateLocationCredSyncState(ctx, cred.ID, "pushed realtime QSO", "", &qUpdatedAt)
	}
	return true, false, nil
}

func (s *Service) pushRealtimeDxQSO(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
) (bool, bool, error) {
	vendorToken := buildkeys.Resolve(s.dxQSOVendorToken, buildkeys.DxQSOVendorToken)
	if vendorToken == "" {
		return false, false, ErrMissingDxQSOVendorToken
	}
	stationToken := trimBearerPrefix(cred.Secret)
	var linkedAccountID string
	if stationToken == "" {
		_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderDxQSO)
		if err != nil {
			return false, false, err
		}
		stationToken = trimBearerPrefix(acct.Secret)
		linkedAccountID = acct.ID
	}
	if stationToken == "" {
		return false, false, nil
	}
	endpoint := strings.TrimSpace(cred.EndpointURL)
	if endpoint == "" {
		endpoint = defaultDxQSOEndpoint
	}

	resp, status, body, err := s.postDxQSOUpload(ctx, endpoint, vendorToken, stationToken, []model.QSO{q})
	if err != nil {
		return false, false, err
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		authFail, rateLimited, reason := classifyDxQSOError(status, body)
		if authFail {
			if linkedAccountID != "" {
				s.disableProviderAccount(ctx, linkedAccountID, ProviderDxQSO, reason)
			}
			return false, true, fmt.Errorf("dxqso rejected credentials: %s", reason)
		}
		if rateLimited {
			return false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
		}
		if status == http.StatusBadRequest {
			return false, false, fmt.Errorf("%w: dxqso rejected realtime QSO (HTTP %d): %s", ErrPermanentRejection, status, reason)
		}
		return false, false, fmt.Errorf("dxqso rejected realtime QSO (HTTP %d): %s", status, reason)
	}
	if resp.Rejected > 0 {
		reason := "rejected by DxQSO"
		var itemReason string
		if len(resp.Results) > 0 {
			itemReason = strings.TrimSpace(resp.Results[0].Reason)
		}
		respMsg := strings.TrimSpace(resp.Message)
		switch {
		case itemReason != "" && respMsg != "":
			reason = itemReason + ": " + respMsg
		case itemReason != "":
			reason = itemReason
		case respMsg != "":
			reason = respMsg
		}
		return false, false, fmt.Errorf("dxqso rejected realtime QSO: %s", reason)
	}
	return true, false, nil
}

func (s *Service) pushRealtimePOTACAT(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
) (bool, bool, error) {
	apiKey := trimBearerPrefix(cred.Secret)
	var linkedAccountID string
	if apiKey == "" {
		_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderPOTACAT)
		if err != nil {
			return false, false, err
		}
		apiKey = trimBearerPrefix(acct.Secret)
		linkedAccountID = acct.ID
	}
	if apiKey == "" {
		return false, false, nil
	}
	endpoint := strings.TrimSpace(cred.EndpointURL)
	if endpoint == "" {
		endpoint = defaultPOTACATEndpoint
	}

	rawJSON, err := json.Marshal(qsoToPOTACATContact(q))
	if err != nil {
		return false, false, err
	}

	status, body, err := s.postPOTACAT(ctx, endpoint, apiKey, q.ID, rawJSON)
	if err != nil {
		return false, false, err
	}
	if status == http.StatusOK || status == http.StatusCreated {
		return true, false, nil
	}

	authFail, rateLimited, _, _, _, reason := classifyPOTACATError(status, body)
	if authFail {
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderPOTACAT, reason)
		}
		return false, true, fmt.Errorf("potacat rejected credentials: %s", reason)
	}
	if rateLimited {
		return false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity {
		return false, false, fmt.Errorf("%w: potacat rejected realtime QSO (HTTP %d): %s", ErrPermanentRejection, status, reason)
	}
	return false, false, fmt.Errorf("potacat rejected realtime QSO (HTTP %d): %s", status, reason)
}

func (s *Service) pushRealtimeHamQTH(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
) (bool, bool, error) {
	username := strings.TrimSpace(cred.Username)
	secret := cred.Secret
	var linkedAccountID string
	if strings.TrimSpace(secret) == "" {
		_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderHamQTH)
		if err != nil {
			return false, false, err
		}
		username = strings.TrimSpace(acct.Username)
		secret = acct.Secret
		linkedAccountID = acct.ID
	}
	if strings.TrimSpace(secret) == "" || (!strings.HasPrefix(strings.TrimSpace(secret), "hqk_") && username == "") {
		return false, false, nil
	}

	token, _, authFail, rateLimited, err := s.resolveHamQTHBearerToken(ctx, username, secret, linkedAccountID)
	if err != nil {
		if authFail {
			if linkedAccountID != "" {
				s.disableProviderAccount(ctx, linkedAccountID, ProviderHamQTH, err.Error())
			}
			return false, true, err
		}
		if rateLimited {
			return false, false, err
		}
		return false, false, err
	}

	status, body, headers, err := s.postHamQTHSingleQSO(ctx, token, username, q)
	if err != nil {
		return false, false, err
	}
	switch status {
	case http.StatusCreated, http.StatusOK:
		return true, false, nil
	case http.StatusConflict:
		return false, false, nil
	case http.StatusUnauthorized:
		reason := extractProblemJSONReason(body, "HamQTH rejected credentials (HTTP 401)")
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderHamQTH, reason)
		}
		return false, true, fmt.Errorf("hamqth rejected credentials: %s", reason)
	case http.StatusForbidden:
		reason := extractProblemJSONReason(body, "HamQTH callsign not managed by account (HTTP 403)")
		return false, false, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		reason := extractProblemJSONReason(body, fmt.Sprintf("HamQTH rejected realtime QSO (HTTP %d)", status))
		return false, false, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
	case http.StatusTooManyRequests:
		s.recordHamQTHRateLimit(ctx, linkedAccountID, headers)
		reason := extractProblemJSONReason(body, "HamQTH rate limited (HTTP 429)")
		return false, false, fmt.Errorf("%w: %s", ErrRateLimited, reason)
	default:
		reason := extractProblemJSONReason(body, fmt.Sprintf("HTTP %d", status))
		return false, false, fmt.Errorf("hamqth rejected realtime QSO (HTTP %d): %s", status, reason)
	}
}
