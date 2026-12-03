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
// on the QSO's station location and logbook provider links.
type RealtimeReport struct {
	QSOID    string   `json:"qso_id"`
	Pushed   []string `json:"pushed"`
	Disabled []string `json:"disabled,omitempty"`
	Errors   int      `json:"errors"`
}

type realtimeTarget struct {
	provider string
	cred     model.StationLocationCredential
	link     model.LogbookProviderLink
}

func normalizeRealtimeProvider(raw string) string {
	switch p := strings.ToLower(strings.TrimSpace(raw)); p {
	case locCredQRZ:
		return ProviderQRZ
	case locCredEQSLQTH:
		return ProviderEQSL
	default:
		return p
	}
}

func (s *Service) loadRealtimeTargets(ctx context.Context, logbookID, stationLocationID string) ([]realtimeTarget, error) {
	var creds []model.StationLocationCredential
	if locID := strings.TrimSpace(stationLocationID); locID != "" {
		if err := s.db.WithContext(ctx).
			Where("station_location_id = ? AND realtime_enabled = ? AND disabled = ?", locID, true, false).
			Find(&creds).Error; err != nil {
			return nil, fmt.Errorf("syncer: load realtime station credentials: %w", err)
		}
	}

	var links []model.LogbookProviderLink
	if err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND realtime_enabled = ?", logbookID, true).
		Find(&links).Error; err != nil {
		return nil, fmt.Errorf("syncer: load realtime provider links: %w", err)
	}

	targets := make([]realtimeTarget, 0, len(creds)+len(links))
	indexByProvider := make(map[string]int, len(creds)+len(links))
	for _, cred := range creds {
		prov := normalizeRealtimeProvider(cred.Provider)
		if prov == "" || prov == "lotw" {
			continue
		}
		if _, exists := indexByProvider[prov]; exists {
			continue
		}
		indexByProvider[prov] = len(targets)
		targets = append(targets, realtimeTarget{
			provider: prov,
			cred:     cred,
		})
	}
	for _, link := range links {
		prov := normalizeRealtimeProvider(link.Provider)
		if prov == "" || prov == "lotw" {
			continue
		}
		if idx, exists := indexByProvider[prov]; exists {
			targets[idx].link = link
			continue
		}
		indexByProvider[prov] = len(targets)
		targets = append(targets, realtimeTarget{
			provider: prov,
			cred:     model.StationLocationCredential{Provider: prov},
			link:     link,
		})
	}
	return targets, nil
}

func (s *Service) disableRealtimeTarget(ctx context.Context, target realtimeTarget, reason string) {
	if target.cred.ID != "" {
		s.disableLocationCredential(ctx, target.cred.ID, target.provider, reason)
	}
	if target.link.ID != "" {
		s.disableLogbookProviderLink(ctx, target.link.ID, "realtime", reason)
	}
}

// PushRealtimeQSO pushes a single newly logged QSO to every realtime-capable provider
// enabled on the QSO's station location or logbook provider link
// (QRZ, ClubLog, eQSL, HRDlog, HamQTH, DxQSO, POTACAT, DCL, WebADIF/QO-100).
// LoTW is ignored here and handled separately by the worker via lotw.Service.
// Bulk imports (ADIF, SimpleFLE, CLI) must not invoke this; they rely on batch uploaders.
// On an explicit authentication rejection, realtime_enabled is automatically turned off
// on the credential or link to prevent repeated failed requests.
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
			pushed   bool
			authFail bool
			pushErr  error
		)
		switch prov {
		case ProviderQRZ:
			pushed, authFail, pushErr = s.pushRealtimeQRZ(ctx, logbookID, q, target.cred, now)
		case ProviderClubLog:
			pushed, authFail, pushErr = s.pushRealtimeClubLog(ctx, logbookID, q, now)
		case ProviderEQSL:
			pushed, authFail, pushErr = s.pushRealtimeEQSL(ctx, logbookID, q, now)
		case ProviderHRDLog:
			pushed, authFail, pushErr = s.pushRealtimeHRDLog(ctx, logbookID, q, target.cred, now)
		case ProviderWebADIF:
			pushed, authFail, pushErr = s.pushRealtimeWebADIF(ctx, logbookID, q, target.cred)
		case ProviderDxQSO:
			pushed, authFail, pushErr = s.pushRealtimeDxQSO(ctx, logbookID, q, target.cred)
		case ProviderPOTACAT:
			pushed, authFail, pushErr = s.pushRealtimePOTACAT(ctx, logbookID, q, target.cred)
		case ProviderHamQTH:
			pushed, authFail, pushErr = s.pushRealtimeHamQTH(ctx, logbookID, q, target.cred)
		case ProviderDCL:
			pushed, authFail, pushErr = s.pushRealtimeDCL(ctx, logbookID, q, target.cred, now)
		default:
			continue
		}

		if authFail {
			reason := "authentication rejected by provider"
			if pushErr != nil {
				reason = pushErr.Error()
			}
			s.disableRealtimeTarget(ctx, target, reason)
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
			switch prov {
			case ProviderHamQTH, ProviderDxQSO, ProviderPOTACAT, ProviderWebADIF:
				qUpdatedAt := q.UpdatedAt.UTC()
				if target.cred.ID != "" {
					s.updateLocationCredSyncState(ctx, target.cred.ID, "pushed realtime QSO", "", &qUpdatedAt)
				} else if target.link.ID != "" {
					s.updateLinkSyncState(ctx, target.link.ID, "upload", "pushed realtime QSO", true, &qUpdatedAt)
				}
			}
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
	if q.HRDLogUploadStatus == adif.QSLSentYes {
		return false, false, nil
	}
	var linkedAccountID string
	if strings.TrimSpace(cred.Secret) == "" {
		_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderHRDLog)
		if err != nil {
			return false, false, err
		}
		cred.Username = acct.Username
		cred.Secret = acct.Secret
		linkedAccountID = acct.ID
	}
	if strings.TrimSpace(cred.Secret) == "" {
		return false, false, nil
	}
	uploaded, _, authFail, err := s.uploadHRDLogQSO(ctx, logbookID, q, cred, now)
	if authFail && linkedAccountID != "" {
		reason := "HRDlog rejected credentials"
		if err != nil {
			reason = err.Error()
		}
		s.disableProviderAccount(ctx, linkedAccountID, ProviderHRDLog, reason)
	}
	return uploaded, authFail, err
}

func (s *Service) pushRealtimeEQSL(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	now time.Time,
) (bool, bool, error) {
	if q.EQSLQSLSent == adif.QSLSentYes {
		return false, false, nil
	}
	_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderEQSL)
	if err != nil {
		return false, false, err
	}
	username := strings.TrimSpace(acct.Username)
	password := acct.Secret
	if username == "" || password == "" {
		return false, false, ErrNoCredentials
	}

	qthNickname := ""
	if locID := strings.TrimSpace(q.StationLocationID); locID != "" {
		var qthCred model.StationLocationCredential
		if err := s.db.WithContext(ctx).
			Where("station_location_id = ? AND provider = ? AND disabled = ?", locID, locCredEQSLQTH, false).
			First(&qthCred).Error; err == nil {
			qthNickname = strings.TrimSpace(qthCred.Username)
			if qthNickname == "" {
				qthNickname = strings.TrimSpace(qthCred.Secret)
			}
		}
	}

	added, _, _, authFail, _, err := s.postEQSLBatch(ctx, logbookID, q.StationLocationID, username, password, qthNickname, []model.QSO{q}, now)
	if authFail {
		reason := "eQSL rejected credentials"
		if err != nil {
			reason = err.Error()
		}
		s.disableProviderAccount(ctx, acct.ID, ProviderEQSL, reason)
		return false, true, err
	}
	if err != nil {
		return false, false, err
	}
	return added > 0, false, nil
}

func (s *Service) pushRealtimeDCL(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
	now time.Time,
) (bool, bool, error) {
	if q.DCLQSLSent == adif.QSLSentYes {
		return false, false, nil
	}
	token := strings.TrimSpace(cred.Secret)
	var linkedAccountID string
	if token == "" {
		_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderDCL)
		if err != nil {
			return false, false, err
		}
		token = strings.TrimSpace(acct.Secret)
		linkedAccountID = acct.ID
	}
	if token == "" {
		return false, false, nil
	}
	endpoint := strings.TrimSpace(cred.EndpointURL)
	if endpoint == "" {
		endpoint = defaultDCLEndpoint
	}

	var (
		syncReport SyncReport
		authFail   bool
	)
	err := s.postDCLBatch(ctx, logbookID, endpoint, token, []model.QSO{q}, now, &syncReport, func(reason string) {
		authFail = true
		if linkedAccountID != "" {
			s.disableProviderAccount(ctx, linkedAccountID, ProviderDCL, reason)
		}
	})
	if err != nil {
		return false, authFail, err
	}
	return syncReport.Uploaded > 0, false, nil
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
	if len(resp.Results) > 0 {
		if extID := extractDxQSOID(resp.Results[0].QSOID); extID != "" {
			if err := s.db.WithContext(ctx).
				Model(&model.QSO{}).
				Where("id = ? AND logbook_id = ?", q.ID, logbookID).
				UpdateColumn("dxqso_qso_id", extID).Error; err != nil {
				s.logger.WarnContext(ctx, "failed to persist DxQSO external QSO ID",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"dxqso_qso_id", extID,
					"error", err,
				)
			}
		}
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
