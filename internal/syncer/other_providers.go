package syncer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/buildkeys"
	"github.com/user00265/signalbook/internal/httpx"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	hrdLogEndpoint         = "https://robot.hrdlog.net/NewEntry.aspx"
	hamQTHLoginEndpoint    = "https://www.hamqth.com/api/v2/login"
	hamQTHQSOEndpoint      = "https://www.hamqth.com/api/v2/log/qso"
	hamQTHUploadsEndpoint         = "https://www.hamqth.com/api/v2/log/uploads"
	hamQTHReauthInterval          = 50 * time.Minute
	hamQTHDefaultRateLimitCooldown = 10 * time.Minute
	defaultDxQSOEndpoint          = "https://api.dxqso.net/upload"
	dxqsoMaxBatchSize      = 2000
	defaultPOTACATEndpoint = "https://api.potacat.com/v1/contacts"
	potacatProgramID       = "SignalBook"
	potacatMaxBatchCount   = 200
	potacatMaxPayloadBytes = 1_900_000
	defaultDCLEndpoint     = "https://api.dcl.darc.de/api/v1/adif-import"
	defaultWebADIFBaseURL  = "https://qo100dx.club/api"
)

type hrdLogNewEntryResponse struct {
	XMLName  xml.Name `xml:"HrdLog"`
	NewEntry *struct {
		Insert *int   `xml:"insert"`
		Update *int   `xml:"update"`
		Delete *int   `xml:"delete"`
		ID     string `xml:"id"`
		Error  string `xml:"error"`
	} `xml:"NewEntry"`
}

func isHRDLogAuthError(errMsg string) bool {
	lower := strings.ToLower(errMsg)
	return strings.Contains(lower, "unknown user") ||
		strings.Contains(lower, "invalid code") ||
		strings.Contains(lower, "wrong code") ||
		strings.Contains(lower, "wrong callsign") ||
		strings.Contains(lower, "unauthorized")
}

func parseHRDLogNewEntryResponse(status int, body []byte) (inserted bool, duplicate bool, authFail bool, err error) {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return false, false, true, fmt.Errorf("HRDlog rejected credentials (HTTP %d)", status)
	}
	if status == http.StatusTooManyRequests {
		return false, false, false, fmt.Errorf("%w: HRDlog rate limited (HTTP 429)", ErrRateLimited)
	}
	if status != http.StatusOK {
		return false, false, false, fmt.Errorf("HRDlog returned HTTP %d", status)
	}

	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF}))
	var resp hrdLogNewEntryResponse
	if err := xml.Unmarshal(trimmed, &resp); err != nil || resp.NewEntry == nil {
		return false, false, false, errors.New("HRDlog returned unexpected non-XML response")
	}

	if errMsg := strings.TrimSpace(resp.NewEntry.Error); errMsg != "" {
		return false, false, isHRDLogAuthError(errMsg), fmt.Errorf("HRDlog rejected QSO: %s", errMsg)
	}

	if resp.NewEntry.Insert == nil {
		return false, false, false, errors.New("HRDlog response missing insert count")
	}
	if *resp.NewEntry.Insert == 0 {
		return false, true, false, nil
	}
	if *resp.NewEntry.Insert > 0 {
		return true, false, false, nil
	}
	return false, false, false, fmt.Errorf("HRDlog returned unexpected insert count %d", *resp.NewEntry.Insert)
}

func parseHRDLogMutationResponse(op string, status int, body []byte) (affected bool, notFound bool, authFail bool, err error) {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return false, false, true, fmt.Errorf("HRDlog rejected credentials (HTTP %d)", status)
	}
	if status == http.StatusTooManyRequests {
		return false, false, false, fmt.Errorf("%w: HRDlog rate limited (HTTP 429)", ErrRateLimited)
	}
	if status != http.StatusOK {
		return false, false, false, fmt.Errorf("HRDlog %s returned HTTP %d", op, status)
	}

	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte{0xEF, 0xBB, 0xBF}))
	var resp hrdLogNewEntryResponse
	if err := xml.Unmarshal(trimmed, &resp); err != nil || resp.NewEntry == nil {
		return false, false, false, fmt.Errorf("HRDlog %s returned unexpected non-XML response", op)
	}

	if errMsg := strings.TrimSpace(resp.NewEntry.Error); errMsg != "" {
		if strings.Contains(strings.ToLower(errMsg), "unable to find qso") {
			return false, true, false, nil
		}
		return false, false, isHRDLogAuthError(errMsg), fmt.Errorf("HRDlog rejected %s: %s", op, errMsg)
	}

	var count *int
	switch op {
	case "update":
		count = resp.NewEntry.Update
	case "delete":
		count = resp.NewEntry.Delete
	default:
		return false, false, false, fmt.Errorf("HRDlog unsupported mutation op %q", op)
	}
	if count == nil {
		return false, false, false, fmt.Errorf("HRDlog response missing %s count", op)
	}
	if *count == 0 {
		return false, true, false, nil
	}
	if *count > 0 {
		return true, false, false, nil
	}
	return false, false, false, fmt.Errorf("HRDlog returned unexpected %s count %d", op, *count)
}

func hrdLogExtraADIFFields(q model.QSO) map[string]string {
	extra := make(map[string]string, 7)
	if v := strings.TrimSpace(q.QSLSent); v != "" {
		extra["QSL_SENT"] = v
	}
	if v := strings.TrimSpace(q.QSLSentVia); v != "" {
		extra["QSL_SENT_VIA"] = v
	}
	if v := strings.TrimSpace(q.QSLRcvd); v != "" {
		extra["QSL_RCVD"] = v
	}
	if v := strings.TrimSpace(q.EQSLQSLRcvd); v != "" {
		extra["EQSL_QSL_RCVD"] = v
	}
	if v := strings.TrimSpace(q.LoTWQSLRcvd); v != "" {
		extra["LOTW_QSL_RCVD"] = v
	}
	if v := strings.TrimSpace(q.LoTWQSLSent); v != "" {
		extra["LOTW_QSL_SENT"] = v
	}
	if q.DistanceKm > 0 {
		extra["DISTANCE"] = strconv.Itoa(q.DistanceKm)
	}
	return extra
}

func (s *Service) uploadHRDLogQSO(
	ctx context.Context,
	logbookID string,
	q model.QSO,
	cred model.StationLocationCredential,
	now time.Time,
) (uploaded bool, duplicate bool, authFail bool, err error) {
	uploadCode := strings.TrimSpace(cred.Secret)
	if uploadCode == "" {
		return false, false, false, nil
	}

	callsign := strings.ToUpper(strings.TrimSpace(cred.Username))
	if callsign == "" {
		callsign = strings.ToUpper(strings.TrimSpace(q.StationCallsign))
	}

	form := url.Values{
		"Callsign": {callsign},
		"Code":     {uploadCode},
		"App":      {"SignalBook"},
		"ADIFData": {formatQSOAsADIF(q, hrdLogExtraADIFFields(q))},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hrdLogEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: build HRDlog upload request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, false, err
	}

	inserted, dup, isAuthFail, err := parseHRDLogNewEntryResponse(status, body)
	if err != nil {
		return false, false, isAuthFail, err
	}

	if inserted || dup {
		if err := s.db.WithContext(ctx).
			Model(&model.QSO{}).
			Where("id = ? AND logbook_id = ?", q.ID, logbookID).
			Updates(map[string]any{
				"hrdlog_upload_status": adif.QSLSentYes,
				"hrdlog_upload_date":   &now,
				"updated_at":           now,
			}).Error; err != nil {
			return false, false, false, fmt.Errorf("syncer: mark HRDlog QSO uploaded: %w", err)
		}
	}

	return inserted, dup, false, nil
}

func (s *Service) uploadHRDLog(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderHRDLog, Direction: "upload"}

	type hrdLogTarget struct {
		cred        model.StationLocationCredential
		onAuthFail  func(reason string)
		onSyncState func(result string, syncAt *time.Time)
	}

	creds, locErr := s.loadStationLocationCredentials(ctx, logbookID, locCredHRDLog)
	if locErr != nil && !errors.Is(locErr, ErrAccountDisabled) {
		return report, locErr
	}

	targets := make([]hrdLogTarget, 0, len(creds))
	for _, c := range creds {
		if strings.TrimSpace(c.Secret) == "" {
			continue
		}
		credID := c.ID
		targets = append(targets, hrdLogTarget{
			cred: c,
			onAuthFail: func(reason string) {
				s.disableLocationCredential(ctx, credID, locCredHRDLog, reason)
			},
			onSyncState: func(result string, syncAt *time.Time) {
				s.updateLocationCredSyncState(ctx, credID, result, "", syncAt)
			},
		})
	}

	if len(targets) == 0 {
		// Fallback to logbook-linked HRDlog ProviderAccount when no station-location credential exists.
		link, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderHRDLog)
		if acctErr == nil && strings.TrimSpace(acct.Secret) != "" {
			acctID := acct.ID
			linkID := link.ID
			targets = append(targets, hrdLogTarget{
				cred: model.StationLocationCredential{
					Provider: locCredHRDLog,
					Username: acct.Username,
					Secret:   acct.Secret,
				},
				onAuthFail: func(reason string) {
					s.disableProviderAccount(ctx, acctID, ProviderHRDLog, reason)
				},
				onSyncState: func(result string, syncAt *time.Time) {
					s.updateLinkSyncState(ctx, linkID, "upload", result, syncAt != nil, syncAt)
				},
			})
		} else if acctErr != nil && !errors.Is(acctErr, ErrNoCredentials) {
			return report, acctErr
		}
	}

	if len(targets) == 0 {
		if locErr != nil {
			return report, locErr
		}
		return report, ErrNoCredentials
	}

	now := time.Now().UTC()
	for _, target := range targets {
		query := s.db.WithContext(ctx).
			Where("logbook_id = ? AND hrdlog_upload_status IN ?", logbookID, []string{"", adif.QSLSentNo, adif.QSLSentQueued})
		if target.cred.StationLocationID != "" {
			query = query.Where("station_location_id = ?", target.cred.StationLocationID)
		}

		var qsos []model.QSO
		if err := query.Order("qso_start ASC, id ASC").Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query pending HRDlog QSOs: %w", err)
		}

		var lastAcceptedAt *time.Time
		for _, q := range qsos {
			if err := ctx.Err(); err != nil {
				target.onSyncState(err.Error(), lastAcceptedAt)
				return report, err
			}

			uploaded, duplicate, authFail, reqErr := s.uploadHRDLogQSO(ctx, logbookID, q, target.cred, now)
			if authFail {
				report.Errors++
				reason := reqErr.Error()
				target.onAuthFail(reason)
				target.onSyncState(reason, lastAcceptedAt)
				report.Message = reason
				return report, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
			}
			if errors.Is(reqErr, ErrRateLimited) {
				report.Errors++
				reason := reqErr.Error()
				target.onSyncState(reason, lastAcceptedAt)
				report.Message = reason
				return report, reqErr
			}
			if reqErr != nil {
				report.Errors++
				s.logger.WarnContext(ctx, "HRDlog QSO upload failed",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"error", reqErr,
				)
				continue
			}
			if duplicate {
				report.Skipped++
				ts := now
				lastAcceptedAt = &ts
			}
			if uploaded {
				report.Uploaded++
				ts := now
				lastAcceptedAt = &ts
			}
		}

		credMsg := fmt.Sprintf("uploaded %d QSOs to HRDlog (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
		target.onSyncState(credMsg, lastAcceptedAt)
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to HRDlog (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
	s.logger.InfoContext(ctx, "completed HRDlog upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"skipped", report.Skipped,
		"errors", report.Errors,
	)
	return report, nil
}

func trimBearerPrefix(token string) string {
	token = strings.TrimSpace(token)
	if len(token) >= 7 && strings.EqualFold(token[:7], "Bearer ") {
		token = strings.TrimSpace(token[7:])
	}
	return token
}

func (s *Service) recordHamQTHRateLimit(ctx context.Context, acctID string, headers http.Header) {
	if strings.TrimSpace(acctID) == "" {
		return
	}
	now := time.Now().UTC()
	delay, ok := httpx.ParseRetryAfter(headers.Get("Retry-After"), now)
	if !ok || delay <= 0 {
		delay = hamQTHDefaultRateLimitCooldown
	}
	s.setProviderAccountBlockedUntil(ctx, acctID, now.Add(delay))
}

func (s *Service) resolveHamQTHBearerToken(
	ctx context.Context,
	username, secret, acctID string,
) (token string, isAPIKey bool, authFail bool, rateLimited bool, err error) {
	trimmedSecret := strings.TrimSpace(secret)
	if trimmedSecret == "" {
		return "", false, false, false, ErrNoCredentials
	}
	if strings.HasPrefix(trimmedSecret, "hqk_") {
		return trimmedSecret, true, false, false, nil
	}

	callsign := strings.TrimSpace(username)
	if callsign == "" {
		return "", false, false, false, ErrNoCredentials
	}

	raw, err := json.Marshal(struct {
		Callsign string `json:"callsign"`
		Password string `json:"password"`
	}{
		Callsign: callsign,
		Password: secret,
	})
	if err != nil {
		return "", false, false, false, fmt.Errorf("syncer: marshal HamQTH login: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hamQTHLoginEndpoint, bytes.NewReader(raw))
	if err != nil {
		return "", false, false, false, fmt.Errorf("syncer: build HamQTH login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	status, body, headers, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return "", false, false, false, fmt.Errorf("syncer: HamQTH login request failed: %w", err)
	}
	if status == http.StatusUnauthorized {
		reason := extractProblemJSONReason(body, "HamQTH rejected credentials (HTTP 401)")
		return "", false, true, false, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status == http.StatusForbidden {
		reason := extractProblemJSONReason(body, "HamQTH login forbidden (HTTP 403)")
		return "", false, false, false, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
	}
	if status == http.StatusTooManyRequests {
		s.recordHamQTHRateLimit(ctx, acctID, headers)
		reason := extractProblemJSONReason(body, "HamQTH rate limited login (HTTP 429)")
		return "", false, false, true, fmt.Errorf("%w: %s", ErrRateLimited, reason)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		reason := extractProblemJSONReason(body, fmt.Sprintf("HamQTH login failed (HTTP %d)", status))
		return "", false, false, false, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		reason := extractProblemJSONReason(body, fmt.Sprintf("HamQTH login failed (HTTP %d)", status))
		return "", false, false, false, fmt.Errorf("syncer: %s", reason)
	}

	var resp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", false, false, false, fmt.Errorf("syncer: decode HamQTH login response: %w", err)
	}
	tok := strings.TrimSpace(resp.Token)
	if tok == "" {
		return "", false, false, false, errors.New("syncer: HamQTH login returned empty token")
	}
	return tok, false, false, false, nil
}

func qsoToHamQTHFields(q model.QSO) map[string]string {
	adifFields := qsoToADIFFields(q)
	out := make(map[string]string, len(adifFields)+1)
	for k, v := range adifFields {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			out[strings.ToLower(k)] = trimmed
		}
	}
	if q.TXPwr > 0 {
		out["tx_pwr"] = strconv.FormatFloat(q.TXPwr, 'f', -1, 64)
	}
	return out
}

func (s *Service) postHamQTHSingleQSO(
	ctx context.Context,
	token, fallbackCallsign string,
	q model.QSO,
) (int, []byte, http.Header, error) {
	callsign := strings.ToUpper(strings.TrimSpace(q.StationCallsign))
	if callsign == "" {
		callsign = strings.ToUpper(strings.TrimSpace(fallbackCallsign))
	}

	payload := struct {
		QSO      map[string]string `json:"qso"`
		Callsign string            `json:"callsign,omitempty"`
	}{
		QSO:      qsoToHamQTHFields(q),
		Callsign: callsign,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("syncer: marshal HamQTH QSO: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hamQTHQSOEndpoint, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("syncer: build HamQTH QSO request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+trimBearerPrefix(token))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	status, body, headers, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	return status, body, headers, err
}

func (s *Service) postHamQTHFullUpload(
	ctx context.Context,
	token, callsign string,
	qsos []model.QSO,
) (int, []byte, http.Header, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if cs := strings.ToUpper(strings.TrimSpace(callsign)); cs != "" {
		if err := mw.WriteField("callsign", cs); err != nil {
			return 0, nil, nil, fmt.Errorf("syncer: write HamQTH callsign field: %w", err)
		}
	}
	part, err := mw.CreateFormFile("file", "signalbook.adi")
	if err != nil {
		return 0, nil, nil, fmt.Errorf("syncer: create HamQTH upload file part: %w", err)
	}
	if _, err := io.WriteString(part, s.formatQSOsAsADIF(qsos, nil, nil)); err != nil {
		return 0, nil, nil, fmt.Errorf("syncer: write HamQTH upload ADIF: %w", err)
	}
	if err := mw.Close(); err != nil {
		return 0, nil, nil, fmt.Errorf("syncer: close HamQTH multipart writer: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hamQTHUploadsEndpoint, &buf)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("syncer: build HamQTH upload request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+trimBearerPrefix(token))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")

	status, body, headers, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	return status, body, headers, err
}

func (s *Service) uploadHamQTH(ctx context.Context, logbookID string, fullReplace bool) (SyncReport, error) {
	report := SyncReport{Provider: ProviderHamQTH, Direction: "upload"}

	link, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderHamQTH)
	if err == nil && strings.TrimSpace(acct.Secret) != "" &&
		(strings.HasPrefix(strings.TrimSpace(acct.Secret), "hqk_") || strings.TrimSpace(acct.Username) != "") {
		username := strings.TrimSpace(acct.Username)
		lastSyncAt := link.LastUploadAt
		if lastSyncAt == nil || lastSyncAt.IsZero() {
			lastSyncAt = link.LastSyncAt
		}
		lastAccepted, runErr := s.runHamQTHUpload(
			ctx, logbookID, "", acct.ID, username, acct.Secret, lastSyncAt, fullReplace, &report,
			func(reason string) {
				s.disableProviderAccount(ctx, acct.ID, ProviderHamQTH, reason)
			},
		)
		if runErr != nil {
			report.Message = runErr.Error()
			s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, lastAccepted != nil, lastAccepted)
			return report, runErr
		}
		report.Message = fmt.Sprintf("uploaded %d QSOs to HamQTH (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
		s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, lastAccepted != nil, lastAccepted)
		s.logger.InfoContext(ctx, "completed HamQTH upload",
			"logbook_id", logbookID,
			"uploaded", report.Uploaded,
			"skipped", report.Skipped,
			"errors", report.Errors,
		)
		return report, nil
	}
	if err != nil && !errors.Is(err, ErrNoCredentials) {
		return report, err
	}

	// Fallback to station-location-scoped HamQTH credentials when no account link exists.
	creds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredHamQTH)
	if err != nil {
		return report, err
	}
	if len(creds) == 0 {
		return report, ErrNoCredentials
	}

	for _, cred := range creds {
		username := strings.TrimSpace(cred.Username)
		secret := cred.Secret
		if strings.TrimSpace(secret) == "" || (!strings.HasPrefix(strings.TrimSpace(secret), "hqk_") && username == "") {
			continue
		}
		lastAccepted, runErr := s.runHamQTHUpload(
			ctx, logbookID, cred.StationLocationID, "", username, secret, cred.LastSyncAt, fullReplace, &report,
			func(reason string) {
				s.disableLocationCredential(ctx, cred.ID, locCredHamQTH, reason)
			},
		)
		if runErr != nil {
			report.Message = runErr.Error()
			s.updateLocationCredSyncState(ctx, cred.ID, report.Message, "", lastAccepted)
			return report, runErr
		}
		credMsg := fmt.Sprintf("uploaded %d QSOs to HamQTH (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
		s.updateLocationCredSyncState(ctx, cred.ID, credMsg, "", lastAccepted)
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to HamQTH (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
	s.logger.InfoContext(ctx, "completed HamQTH upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"skipped", report.Skipped,
		"errors", report.Errors,
	)
	return report, nil
}

func (s *Service) runHamQTHUpload(
	ctx context.Context,
	logbookID, stationLocationID, acctID, username, secret string,
	lastSyncAt *time.Time,
	fullReplace bool,
	report *SyncReport,
	onAuthFail func(reason string),
) (*time.Time, error) {
	query := s.db.WithContext(ctx).Where("logbook_id = ?", logbookID)
	if stationLocationID != "" {
		query = query.Where("station_location_id = ?", stationLocationID)
	}
	if !fullReplace && lastSyncAt != nil && !lastSyncAt.IsZero() {
		query = query.Where("updated_at > ?", lastSyncAt.UTC())
	}

	var qsos []model.QSO
	orderClause := "updated_at ASC, id ASC"
	if fullReplace {
		orderClause = "qso_start ASC, id ASC"
	}
	if err := query.Order(orderClause).Find(&qsos).Error; err != nil {
		return nil, fmt.Errorf("syncer: query HamQTH QSOs: %w", err)
	}
	if len(qsos) == 0 {
		return nil, nil
	}

	token, isAPIKey, authFail, rateLimited, err := s.resolveHamQTHBearerToken(ctx, username, secret, acctID)
	if err != nil {
		if authFail && onAuthFail != nil {
			onAuthFail(err.Error())
		}
		if rateLimited || authFail {
			return nil, err
		}
		return nil, err
	}
	tokenObtainedAt := time.Now()

	if fullReplace {
		callsign := strings.ToUpper(strings.TrimSpace(username))
		if callsign == "" {
			callsign = strings.ToUpper(strings.TrimSpace(qsos[0].StationCallsign))
		}
		status, body, headers, reqErr := s.postHamQTHFullUpload(ctx, token, callsign, qsos)
		if reqErr == nil && status == http.StatusUnauthorized && !isAPIKey {
			newTok, _, reAuthFail, _, reErr := s.resolveHamQTHBearerToken(ctx, username, secret, acctID)
			if reErr != nil {
				report.Errors += len(qsos)
				if reAuthFail && onAuthFail != nil {
					onAuthFail(reErr.Error())
				}
				return nil, reErr
			}
			token = newTok
			status, body, headers, reqErr = s.postHamQTHFullUpload(ctx, token, callsign, qsos)
		}
		if reqErr != nil {
			report.Errors += len(qsos)
			return nil, fmt.Errorf("syncer: HamQTH full upload failed: %w", reqErr)
		}
		if status == http.StatusUnauthorized {
			reason := extractProblemJSONReason(body, "HamQTH rejected credentials (HTTP 401)")
			report.Errors += len(qsos)
			if onAuthFail != nil {
				onAuthFail(reason)
			}
			return nil, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
		}
		if status == http.StatusForbidden {
			reason := extractProblemJSONReason(body, "HamQTH callsign not managed by account (HTTP 403)")
			report.Errors += len(qsos)
			return nil, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
		}
		if status == http.StatusTooManyRequests {
			s.recordHamQTHRateLimit(ctx, acctID, headers)
			reason := extractProblemJSONReason(body, "HamQTH rate limited upload (HTTP 429)")
			report.Errors += len(qsos)
			return nil, fmt.Errorf("%w: %s", ErrRateLimited, reason)
		}
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			reason := extractProblemJSONReason(body, fmt.Sprintf("HamQTH full upload rejected (HTTP %d)", status))
			report.Errors += len(qsos)
			return nil, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
		}
		if status != http.StatusAccepted && (status < http.StatusOK || status >= http.StatusMultipleChoices) {
			reason := extractProblemJSONReason(body, fmt.Sprintf("HamQTH full upload rejected (HTTP %d)", status))
			report.Errors += len(qsos)
			return nil, fmt.Errorf("syncer: %s", reason)
		}
		report.Uploaded += len(qsos)
		now := time.Now().UTC()
		return &now, nil
	}

	var lastAcceptedAt *time.Time
	for _, q := range qsos {
		if err := ctx.Err(); err != nil {
			return lastAcceptedAt, err
		}
		if !isAPIKey && time.Since(tokenObtainedAt) >= hamQTHReauthInterval {
			newTok, _, reAuthFail, _, reErr := s.resolveHamQTHBearerToken(ctx, username, secret, acctID)
			if reErr != nil {
				if reAuthFail && onAuthFail != nil {
					onAuthFail(reErr.Error())
				}
				return lastAcceptedAt, reErr
			}
			token = newTok
			tokenObtainedAt = time.Now()
		}

		status, body, headers, reqErr := s.postHamQTHSingleQSO(ctx, token, username, q)
		if reqErr == nil && status == http.StatusUnauthorized && !isAPIKey {
			newTok, _, reAuthFail, _, reErr := s.resolveHamQTHBearerToken(ctx, username, secret, acctID)
			if reErr != nil {
				report.Errors++
				if reAuthFail && onAuthFail != nil {
					onAuthFail(reErr.Error())
				}
				return lastAcceptedAt, reErr
			}
			token = newTok
			tokenObtainedAt = time.Now()
			status, body, headers, reqErr = s.postHamQTHSingleQSO(ctx, token, username, q)
		}
		if reqErr != nil {
			report.Errors++
			s.logger.WarnContext(ctx, "HamQTH QSO upload request failed",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"error", reqErr,
			)
			return lastAcceptedAt, reqErr
		}

		switch status {
		case http.StatusCreated, http.StatusOK:
			report.Uploaded++
			ts := q.UpdatedAt.UTC()
			lastAcceptedAt = &ts
		case http.StatusConflict:
			report.Skipped++
			ts := q.UpdatedAt.UTC()
			lastAcceptedAt = &ts
		case http.StatusUnprocessableEntity:
			reason := extractProblemJSONReason(body, "HamQTH validation failed (HTTP 422)")
			report.Errors++
			s.logger.WarnContext(ctx, "HamQTH rejected QSO with validation error",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"reason", reason,
			)
		case http.StatusUnauthorized:
			reason := extractProblemJSONReason(body, "HamQTH rejected credentials (HTTP 401)")
			report.Errors++
			if onAuthFail != nil {
				onAuthFail(reason)
			}
			return lastAcceptedAt, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
		case http.StatusForbidden:
			reason := extractProblemJSONReason(body, "HamQTH callsign not managed by account (HTTP 403)")
			report.Errors++
			return lastAcceptedAt, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
		case http.StatusBadRequest, http.StatusNotFound:
			reason := extractProblemJSONReason(body, fmt.Sprintf("HamQTH QSO upload rejected (HTTP %d)", status))
			report.Errors++
			return lastAcceptedAt, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
		case http.StatusTooManyRequests:
			s.recordHamQTHRateLimit(ctx, acctID, headers)
			reason := extractProblemJSONReason(body, "HamQTH rate limited QSO upload (HTTP 429)")
			report.Errors++
			s.logger.WarnContext(ctx, "HamQTH rate limited; stopping QSO upload batch",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"reason", reason,
			)
			return lastAcceptedAt, fmt.Errorf("%w: %s", ErrRateLimited, reason)
		default:
			reason := extractProblemJSONReason(body, fmt.Sprintf("HamQTH QSO upload failed (HTTP %d)", status))
			report.Errors++
			s.logger.WarnContext(ctx, "HamQTH QSO upload failed",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"status", status,
				"reason", reason,
			)
			return lastAcceptedAt, fmt.Errorf("syncer: %s", reason)
		}
	}

	return lastAcceptedAt, nil
}

type dxqsoQSOInput struct {
	QSOID           string `json:"qso_id,omitempty"`
	Call            string `json:"call"`
	QSODate         string `json:"qso_date"`
	TimeOn          string `json:"time_on"`
	QSODateOff      string `json:"qso_date_off,omitempty"`
	TimeOff         string `json:"time_off,omitempty"`
	Band            string `json:"band,omitempty"`
	BandRX          string `json:"band_rx,omitempty"`
	Mode            string `json:"mode,omitempty"`
	Submode         string `json:"submode,omitempty"`
	Freq            string `json:"freq,omitempty"`
	FreqRX          string `json:"freq_rx,omitempty"`
	RSTSent         string `json:"rst_sent,omitempty"`
	RSTRcvd         string `json:"rst_rcvd,omitempty"`
	StationCallsign string `json:"station_callsign,omitempty"`
	Operator        string `json:"operator,omitempty"`
	Gridsquare      string `json:"gridsquare,omitempty"`
	MyGridsquare    string `json:"my_gridsquare,omitempty"`
	Name            string `json:"name,omitempty"`
	QTH             string `json:"qth,omitempty"`
	State           string `json:"state,omitempty"`
	Cnty            string `json:"cnty,omitempty"`
	IOTA            string `json:"iota,omitempty"`
	SOTARef         string `json:"sota_ref,omitempty"`
	POTARef         string `json:"pota_ref,omitempty"`
	WWFFRef         string `json:"wwff_ref,omitempty"`
	PropMode        string `json:"prop_mode,omitempty"`
	SatName         string `json:"sat_name,omitempty"`
	SatMode         string `json:"sat_mode,omitempty"`
	Comment         string `json:"comment,omitempty"`
	TXPwr           string `json:"tx_pwr,omitempty"`
	DXCC            string `json:"dxcc,omitempty"`
	CQZ             string `json:"cqz,omitempty"`
	ITUZ            string `json:"ituz,omitempty"`
	MyState         string `json:"my_state,omitempty"`
	MyCnty          string `json:"my_cnty,omitempty"`
	MyIOTA          string `json:"my_iota,omitempty"`
	MySOTARef       string `json:"my_sota_ref,omitempty"`
	MyPOTARef       string `json:"my_pota_ref,omitempty"`
	MyWWFFRef       string `json:"my_wwff_ref,omitempty"`
	MyDXCC          string `json:"my_dxcc,omitempty"`
}

type dxqsoUploadRequest struct {
	QSOs []dxqsoQSOInput `json:"qsos"`
}

type dxqsoUploadResult struct {
	Index   int    `json:"index"`
	Action  string `json:"action"`
	QSOID   any    `json:"qso_id"`
	Reason  string `json:"reason"`
	Station string `json:"station"`
}

type dxqsoUploadResponse struct {
	Message     string              `json:"message"`
	Inserted    int                 `json:"inserted"`
	Updated     int                 `json:"updated"`
	Unchanged   int                 `json:"unchanged"`
	Restored    int                 `json:"restored"`
	Rejected    int                 `json:"rejected"`
	Created     map[string]string   `json:"created"`
	NotLoaded   map[string]int      `json:"not_loaded"`
	OwnCallsign map[string]int      `json:"own_callsign"`
	Results     []dxqsoUploadResult `json:"results"`
}

func qsoToDxQSOInput(q model.QSO) dxqsoQSOInput {
	qsoDate, timeOn := adif.FormatDateTime(q.QSOStart)
	in := dxqsoQSOInput{
		QSOID:           strings.TrimSpace(q.DxQSOQSOID),
		Call:            strings.ToUpper(strings.TrimSpace(q.Call)),
		QSODate:         qsoDate,
		TimeOn:          timeOn,
		Band:            strings.ToLower(strings.TrimSpace(q.Band)),
		BandRX:          strings.ToLower(strings.TrimSpace(q.RXBand)),
		Mode:            strings.ToUpper(strings.TrimSpace(q.Mode)),
		Submode:         strings.ToUpper(strings.TrimSpace(q.Submode)),
		RSTSent:         strings.TrimSpace(q.RSTSent),
		RSTRcvd:         strings.TrimSpace(q.RSTRcvd),
		StationCallsign: strings.ToUpper(strings.TrimSpace(q.StationCallsign)),
		Operator:        strings.ToUpper(strings.TrimSpace(q.Operator)),
		Gridsquare:      strings.TrimSpace(q.Grid),
		MyGridsquare:    strings.TrimSpace(q.MyGridsquare),
		Name:            strings.TrimSpace(q.Name),
		QTH:             strings.TrimSpace(q.QTH),
		State:           strings.TrimSpace(q.State),
		Cnty:            strings.TrimSpace(q.County),
		IOTA:            strings.TrimSpace(q.IOTA),
		SOTARef:         strings.TrimSpace(q.SOTARef),
		POTARef:         strings.TrimSpace(q.POTARef),
		WWFFRef:         strings.TrimSpace(q.WWFFRef),
		PropMode:        strings.ToUpper(strings.TrimSpace(q.PropMode)),
		SatName:         strings.TrimSpace(q.SatName),
		SatMode:         strings.TrimSpace(q.SatMode),
		Comment:         strings.TrimSpace(q.Comment),
		MyState:         strings.TrimSpace(q.MyState),
		MyCnty:          strings.TrimSpace(q.MyCounty),
		MyIOTA:          strings.TrimSpace(q.MyIOTA),
		MySOTARef:       strings.TrimSpace(q.MySOTARef),
		MyPOTARef:       strings.TrimSpace(q.MyPOTARef),
		MyWWFFRef:       strings.TrimSpace(q.MyWWFFRef),
	}
	if q.QSOEnd != nil && !q.QSOEnd.IsZero() {
		in.QSODateOff, in.TimeOff = adif.FormatDateTime(*q.QSOEnd)
	}
	if q.FreqHz > 0 {
		in.Freq = adif.FormatHzToMHz(q.FreqHz)
	}
	if q.RXFreqHz > 0 {
		in.FreqRX = adif.FormatHzToMHz(q.RXFreqHz)
	}
	if q.TXPwr > 0 {
		in.TXPwr = strconv.FormatFloat(q.TXPwr, 'f', -1, 64)
	}
	if q.DXCC > 0 {
		in.DXCC = strconv.Itoa(q.DXCC)
	}
	if q.CQZone > 0 {
		in.CQZ = strconv.Itoa(q.CQZone)
	}
	if q.ITUZone > 0 {
		in.ITUZ = strconv.Itoa(q.ITUZone)
	}
	if q.MyDXCC > 0 {
		in.MyDXCC = strconv.Itoa(q.MyDXCC)
	}
	return in
}

func (s *Service) postDxQSOUpload(
	ctx context.Context,
	endpoint, vendorToken, stationToken string,
	batch []model.QSO,
) (dxqsoUploadResponse, int, []byte, error) {
	items := make([]dxqsoQSOInput, 0, len(batch))
	for _, q := range batch {
		items = append(items, qsoToDxQSOInput(q))
	}

	raw, err := json.Marshal(dxqsoUploadRequest{QSOs: items})
	if err != nil {
		return dxqsoUploadResponse{}, 0, nil, fmt.Errorf("syncer: marshal DxQSO upload payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return dxqsoUploadResponse{}, 0, nil, fmt.Errorf("syncer: build DxQSO upload request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+trimBearerPrefix(vendorToken))
	req.Header.Set("dxqso-station-token", "Bearer "+trimBearerPrefix(stationToken))

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return dxqsoUploadResponse{}, status, body, err
	}

	var parsed dxqsoUploadResponse
	if status >= http.StatusOK && status < http.StatusMultipleChoices && len(bytes.TrimSpace(body)) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}
	return parsed, status, body, nil
}

func classifyDxQSOError(status int, body []byte) (authFail bool, rateLimited bool, reason string) {
	fallback := fmt.Sprintf("DxQSO rejected request (HTTP %d)", status)
	reason = extractJSONErrorReason(body, fallback)

	var errDoc struct {
		Code    string `json:"code"`
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &errDoc) == nil {
		code := strings.TrimSpace(errDoc.Code)
		if code != "" && !strings.Contains(reason, code) {
			if msg := strings.TrimSpace(errDoc.Message); msg != "" {
				reason = code + ": " + msg
			} else {
				reason = code + ": " + reason
			}
		}
	}

	upper := strings.ToUpper(string(body))
	if status == http.StatusUnauthorized || status == http.StatusForbidden ||
		strings.Contains(upper, "READ_ONLY_KEY") || strings.Contains(upper, "ACCOUNT_KEY_REVOKED") {
		return true, false, reason
	}
	if status == http.StatusTooManyRequests {
		return false, true, reason
	}
	return false, false, reason
}

func (s *Service) uploadDxQSO(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderDxQSO, Direction: "upload"}

	vendorToken := buildkeys.Resolve(s.dxQSOVendorToken, buildkeys.DxQSOVendorToken)
	if vendorToken == "" {
		return report, ErrMissingDxQSOVendorToken
	}

	creds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredDxQSO)
	if err != nil {
		return report, err
	}

	if len(creds) > 0 {
		for _, cred := range creds {
			stationToken := trimBearerPrefix(cred.Secret)
			if stationToken == "" {
				continue
			}
			endpoint := strings.TrimSpace(cred.EndpointURL)
			if endpoint == "" {
				endpoint = defaultDxQSOEndpoint
			}

			query := s.db.WithContext(ctx).
				Where("logbook_id = ? AND station_location_id = ?", logbookID, cred.StationLocationID)
			if cred.LastSyncAt != nil && !cred.LastSyncAt.IsZero() {
				query = query.Where("updated_at > ?", cred.LastSyncAt.UTC())
			}
			var qsos []model.QSO
			if err := query.Order("updated_at ASC, id ASC").Find(&qsos).Error; err != nil {
				return report, fmt.Errorf("syncer: query DxQSO QSOs: %w", err)
			}
			if len(qsos) == 0 {
				continue
			}

			lastAccepted, runErr := s.uploadDxQSOBatches(
				ctx, logbookID, cred.StationLocationID, endpoint, vendorToken, stationToken, qsos, &report,
				func(reason string) {
					s.disableLocationCredential(ctx, cred.ID, locCredDxQSO, reason)
				},
			)
			if runErr != nil {
				report.Message = runErr.Error()
				s.updateLocationCredSyncState(ctx, cred.ID, report.Message, "", lastAccepted)
				return report, runErr
			}
			credMsg := fmt.Sprintf("uploaded %d QSOs to DxQSO (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
			s.updateLocationCredSyncState(ctx, cred.ID, credMsg, "", lastAccepted)
		}

		report.Message = fmt.Sprintf("uploaded %d QSOs to DxQSO (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
		s.logger.InfoContext(ctx, "completed DxQSO upload",
			"logbook_id", logbookID,
			"uploaded", report.Uploaded,
			"skipped", report.Skipped,
			"errors", report.Errors,
		)
		return report, nil
	}

	// Fallback to linked ProviderAccount when no station-location credentials exist.
	link, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderDxQSO)
	if err != nil {
		return report, err
	}
	stationToken := trimBearerPrefix(acct.Secret)
	if stationToken == "" {
		return report, ErrNoCredentials
	}

	lastSyncAt := link.LastUploadAt
	if lastSyncAt == nil || lastSyncAt.IsZero() {
		lastSyncAt = link.LastSyncAt
	}
	query := s.db.WithContext(ctx).Where("logbook_id = ?", logbookID)
	if lastSyncAt != nil && !lastSyncAt.IsZero() {
		query = query.Where("updated_at > ?", lastSyncAt.UTC())
	}
	var qsos []model.QSO
	if err := query.Order("updated_at ASC, id ASC").Find(&qsos).Error; err != nil {
		return report, fmt.Errorf("syncer: query DxQSO QSOs: %w", err)
	}

	lastAccepted, runErr := s.uploadDxQSOBatches(
		ctx, logbookID, "", defaultDxQSOEndpoint, vendorToken, stationToken, qsos, &report,
		func(reason string) {
			s.disableProviderAccount(ctx, acct.ID, ProviderDxQSO, reason)
		},
	)
	if runErr != nil {
		report.Message = runErr.Error()
		s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, lastAccepted != nil, lastAccepted)
		return report, runErr
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to DxQSO (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
	s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, lastAccepted != nil, lastAccepted)
	s.logger.InfoContext(ctx, "completed DxQSO upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"skipped", report.Skipped,
		"errors", report.Errors,
	)
	return report, nil
}

func extractDxQSOID(v any) string {
	switch id := v.(type) {
	case string:
		return strings.TrimSpace(id)
	case float64:
		if id > 0 && id == float64(int64(id)) {
			return strconv.FormatInt(int64(id), 10)
		}
		return ""
	case json.Number:
		return strings.TrimSpace(id.String())
	default:
		return ""
	}
}

func (s *Service) uploadDxQSOBatches(
	ctx context.Context,
	logbookID, stationLocationID, endpoint, vendorToken, stationToken string,
	qsos []model.QSO,
	report *SyncReport,
	onAuthFail func(reason string),
) (*time.Time, error) {
	var lastAcceptedAt *time.Time
	for start := 0; start < len(qsos); start += dxqsoMaxBatchSize {
		if err := ctx.Err(); err != nil {
			return lastAcceptedAt, err
		}
		end := min(start+dxqsoMaxBatchSize, len(qsos))
		batch := qsos[start:end]

		resp, status, body, err := s.postDxQSOUpload(ctx, endpoint, vendorToken, stationToken, batch)
		if err != nil {
			report.Errors += len(batch)
			s.logger.WarnContext(ctx, "DxQSO upload request failed",
				"logbook_id", logbookID,
				"station_location_id", stationLocationID,
				"batch_size", len(batch),
				"error", err,
			)
			return lastAcceptedAt, err
		}
		if status < http.StatusOK || status >= http.StatusMultipleChoices {
			authFail, rateLimited, reason := classifyDxQSOError(status, body)
			report.Errors += len(batch)
			if authFail {
				if onAuthFail != nil {
					onAuthFail(reason)
				}
				return lastAcceptedAt, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
			}
			if rateLimited {
				s.logger.WarnContext(ctx, "DxQSO rate limited; stopping upload batch",
					"logbook_id", logbookID,
					"station_location_id", stationLocationID,
					"reason", reason,
				)
				return lastAcceptedAt, fmt.Errorf("%w: %s", ErrRateLimited, reason)
			}
			if status == http.StatusBadRequest {
				s.logger.WarnContext(ctx, "DxQSO upload permanently rejected",
					"logbook_id", logbookID,
					"station_location_id", stationLocationID,
					"status", status,
					"reason", reason,
				)
				return lastAcceptedAt, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
			}
			s.logger.WarnContext(ctx, "DxQSO upload rejected",
				"logbook_id", logbookID,
				"station_location_id", stationLocationID,
				"status", status,
				"reason", reason,
			)
			return lastAcceptedAt, fmt.Errorf("syncer: %s", reason)
		}

		if len(resp.NotLoaded) > 0 || len(resp.OwnCallsign) > 0 {
			s.logger.WarnContext(ctx, "DxQSO upload response warning",
				"logbook_id", logbookID,
				"station_location_id", stationLocationID,
				"message", resp.Message,
				"not_loaded", resp.NotLoaded,
				"own_callsign", resp.OwnCallsign,
			)
		}

		accepted := resp.Inserted + resp.Updated + resp.Restored
		unchanged := resp.Unchanged
		rejected := resp.Rejected
		if accepted == 0 && unchanged == 0 && rejected == 0 && len(resp.Results) == 0 {
			accepted = len(batch)
		}
		for _, item := range resp.Results {
			if strings.EqualFold(item.Action, "rejected") || strings.TrimSpace(item.Reason) != "" {
				qsoID := ""
				if item.Index >= 0 && item.Index < len(batch) {
					qsoID = batch[item.Index].ID
				}
				s.logger.WarnContext(ctx, "DxQSO item result warning",
					"logbook_id", logbookID,
					"qso_id", qsoID,
					"index", item.Index,
					"action", item.Action,
					"station", item.Station,
					"reason", item.Reason,
				)
			}
			if !strings.EqualFold(item.Action, "rejected") && item.Index >= 0 && item.Index < len(batch) {
				if extID := extractDxQSOID(item.QSOID); extID != "" {
					if err := s.db.WithContext(ctx).
						Model(&model.QSO{}).
						Where("id = ? AND logbook_id = ?", batch[item.Index].ID, logbookID).
						UpdateColumn("dxqso_qso_id", extID).Error; err != nil {
						s.logger.WarnContext(ctx, "failed to persist DxQSO external QSO ID",
							"logbook_id", logbookID,
							"qso_id", batch[item.Index].ID,
							"dxqso_qso_id", extID,
							"error", err,
						)
					}
				}
			}
		}

		report.Uploaded += accepted
		report.Skipped += unchanged
		report.Errors += rejected

		ts := batch[len(batch)-1].UpdatedAt.UTC()
		lastAcceptedAt = &ts
	}
	return lastAcceptedAt, nil
}

type potacatContactInput struct {
	ID              string            `json:"id,omitempty"`
	ProgramID       string            `json:"programId,omitempty"`
	Call            string            `json:"call"`
	StationCallsign string            `json:"stationCallsign,omitempty"`
	Operator        string            `json:"operator,omitempty"`
	QSODate         string            `json:"qsoDate"`
	TimeOn          string            `json:"timeOn"`
	QSODateOff      string            `json:"qsoDateOff,omitempty"`
	TimeOff         string            `json:"timeOff,omitempty"`
	Band            string            `json:"band,omitempty"`
	Freq            string            `json:"freq,omitempty"`
	Mode            string            `json:"mode,omitempty"`
	Submode         string            `json:"submode,omitempty"`
	RSTSent         string            `json:"rstSent,omitempty"`
	RSTRcvd         string            `json:"rstRcvd,omitempty"`
	Gridsquare      string            `json:"gridsquare,omitempty"`
	MyGridsquare    string            `json:"myGridsquare,omitempty"`
	Name            string            `json:"name,omitempty"`
	QTH             string            `json:"qth,omitempty"`
	State           string            `json:"state,omitempty"`
	County          string            `json:"county,omitempty"`
	MyCounty        string            `json:"myCounty,omitempty"`
	POTARef         string            `json:"potaRef,omitempty"`
	MyPOTARef       string            `json:"myPotaRef,omitempty"`
	SOTARef         string            `json:"sotaRef,omitempty"`
	MySOTARef       string            `json:"mySotaRef,omitempty"`
	WWFFRef         string            `json:"wwffRef,omitempty"`
	MyWWFFRef       string            `json:"myWwffRef,omitempty"`
	IOTA            string            `json:"iota,omitempty"`
	MyIOTA          string            `json:"myIota,omitempty"`
	TXPwr           string            `json:"txPwr,omitempty"`
	Comment         string            `json:"comment,omitempty"`
	Fields          map[string]string `json:"fields,omitempty"`
}

type potacatContactResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type potacatBatchSummary struct {
	Created    int `json:"created"`
	Exists     int `json:"exists"`
	Duplicates int `json:"duplicates"`
	Duplicate  int `json:"duplicate"`
	Skipped    int `json:"skipped"`
	Errors     int `json:"errors"`
}

type potacatUploadResponse struct {
	Status  string               `json:"status"`
	Data    json.RawMessage      `json:"data"`
	Summary *potacatBatchSummary `json:"summary"`
}

type potacatErrorBody struct {
	Error     string `json:"error"`
	Message   string `json:"message"`
	Field     string `json:"field"`
	Hint      string `json:"hint"`
	RequestID string `json:"requestId"`
}

func qsoToPOTACATContact(q model.QSO) potacatContactInput {
	qsoDate, timeOn := adif.FormatDateTime(q.QSOStart)
	c := potacatContactInput{
		ID:              q.ID,
		ProgramID:       potacatProgramID,
		Call:            strings.ToUpper(strings.TrimSpace(q.Call)),
		StationCallsign: strings.ToUpper(strings.TrimSpace(q.StationCallsign)),
		Operator:        strings.ToUpper(strings.TrimSpace(q.Operator)),
		QSODate:         qsoDate,
		TimeOn:          timeOn,
		Band:            strings.ToLower(strings.TrimSpace(q.Band)),
		Mode:            strings.ToUpper(strings.TrimSpace(q.Mode)),
		Submode:         strings.ToUpper(strings.TrimSpace(q.Submode)),
		RSTSent:         strings.TrimSpace(q.RSTSent),
		RSTRcvd:         strings.TrimSpace(q.RSTRcvd),
		Gridsquare:      strings.TrimSpace(q.Grid),
		MyGridsquare:    strings.TrimSpace(q.MyGridsquare),
		Name:            strings.TrimSpace(q.Name),
		QTH:             strings.TrimSpace(q.QTH),
		State:           strings.TrimSpace(q.State),
		County:          strings.TrimSpace(q.County),
		MyCounty:        strings.TrimSpace(q.MyCounty),
		POTARef:         strings.TrimSpace(q.POTARef),
		MyPOTARef:       strings.TrimSpace(q.MyPOTARef),
		SOTARef:         strings.TrimSpace(q.SOTARef),
		MySOTARef:       strings.TrimSpace(q.MySOTARef),
		WWFFRef:         strings.TrimSpace(q.WWFFRef),
		MyWWFFRef:       strings.TrimSpace(q.MyWWFFRef),
		IOTA:            strings.TrimSpace(q.IOTA),
		MyIOTA:          strings.TrimSpace(q.MyIOTA),
		Comment:         strings.TrimSpace(q.Comment),
	}
	if q.QSOEnd != nil && !q.QSOEnd.IsZero() {
		c.QSODateOff, c.TimeOff = adif.FormatDateTime(*q.QSOEnd)
	}
	if q.FreqHz > 0 {
		c.Freq = adif.FormatHzToMHz(q.FreqHz)
	}
	if q.TXPwr > 0 {
		c.TXPwr = strconv.FormatFloat(q.TXPwr, 'f', -1, 64)
	}
	propMode := strings.ToUpper(strings.TrimSpace(q.PropMode))
	satName := strings.TrimSpace(q.SatName)
	satMode := strings.TrimSpace(q.SatMode)
	if propMode != "" || satName != "" || satMode != "" {
		c.Fields = make(map[string]string, 3)
		if propMode != "" {
			c.Fields["PROP_MODE"] = propMode
		}
		if satName != "" {
			c.Fields["SAT_NAME"] = satName
		}
		if satMode != "" {
			c.Fields["SAT_MODE"] = satMode
		}
	}
	return c
}

func potacatBatchIdempotencyKey(qsos []model.QSO) string {
	h := sha256.New()
	for i, q := range qsos {
		if i > 0 {
			_, _ = h.Write([]byte(","))
		}
		_, _ = h.Write([]byte(q.ID))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Service) postPOTACAT(
	ctx context.Context,
	endpoint, apiKey, idempotencyKey string,
	payload []byte,
) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, fmt.Errorf("syncer: build POTACAT request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+trimBearerPrefix(apiKey))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Program-Id", potacatProgramID)
	if trimmedKey := strings.TrimSpace(idempotencyKey); trimmedKey != "" {
		req.Header.Set("Idempotency-Key", trimmedKey)
	}

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	return status, body, err
}

func classifyPOTACATError(status int, body []byte) (authFail, rateLimited, payloadTooLarge, validationErr bool, parsed potacatErrorBody, reason string) {
	_ = json.Unmarshal(body, &parsed)

	code := strings.TrimSpace(parsed.Error)
	msg := strings.TrimSpace(parsed.Message)
	hint := strings.TrimSpace(parsed.Hint)
	field := strings.TrimSpace(parsed.Field)

	var parts []string
	switch {
	case code != "" && msg != "":
		parts = append(parts, code+": "+msg)
	case msg != "":
		parts = append(parts, msg)
	case code != "":
		parts = append(parts, code)
	}
	if field != "" {
		parts = append(parts, "field="+field)
	}
	if hint != "" {
		parts = append(parts, "hint: "+hint)
	}
	if len(parts) > 0 {
		reason = strings.Join(parts, " — ")
	} else {
		reason = extractJSONErrorReason(body, fmt.Sprintf("POTACAT rejected request (HTTP %d)", status))
	}

	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		authFail = true
	case http.StatusTooManyRequests:
		rateLimited = true
	case http.StatusRequestEntityTooLarge:
		payloadTooLarge = true
	case http.StatusUnprocessableEntity:
		validationErr = true
	}
	return authFail, rateLimited, payloadTooLarge, validationErr, parsed, reason
}

func (s *Service) uploadPOTACAT(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderPOTACAT, Direction: "upload"}

	creds, locErr := s.loadStationLocationCredentials(ctx, logbookID, locCredPOTACAT)
	if locErr != nil && !errors.Is(locErr, ErrAccountDisabled) {
		return report, locErr
	}

	activeCreds := make([]model.StationLocationCredential, 0, len(creds))
	for _, cred := range creds {
		if trimBearerPrefix(cred.Secret) != "" {
			activeCreds = append(activeCreds, cred)
		}
	}

	if len(activeCreds) > 0 {
		for _, cred := range activeCreds {
			apiKey := trimBearerPrefix(cred.Secret)
			endpoint := strings.TrimSpace(cred.EndpointURL)
			if endpoint == "" {
				endpoint = defaultPOTACATEndpoint
			}

			query := s.db.WithContext(ctx).
				Where("logbook_id = ? AND station_location_id = ?", logbookID, cred.StationLocationID)
			if cred.LastSyncAt != nil && !cred.LastSyncAt.IsZero() {
				query = query.Where("updated_at > ?", cred.LastSyncAt.UTC())
			}
			var qsos []model.QSO
			if err := query.Order("updated_at ASC, id ASC").Find(&qsos).Error; err != nil {
				return report, fmt.Errorf("syncer: query POTACAT QSOs: %w", err)
			}
			if len(qsos) == 0 {
				continue
			}

			credID := cred.ID
			lastAccepted, runErr := s.uploadPOTACATBatches(
				ctx, logbookID, cred.StationLocationID, endpoint, apiKey, qsos, &report,
				func(reason string) {
					s.disableLocationCredential(ctx, credID, locCredPOTACAT, reason)
				},
			)
			if runErr != nil {
				report.Message = runErr.Error()
				s.updateLocationCredSyncState(ctx, cred.ID, report.Message, "", lastAccepted)
				return report, runErr
			}

			credMsg := fmt.Sprintf("uploaded %d QSOs to POTACAT (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
			s.updateLocationCredSyncState(ctx, cred.ID, credMsg, "", lastAccepted)
		}

		report.Message = fmt.Sprintf("uploaded %d QSOs to POTACAT (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
		s.logger.InfoContext(ctx, "completed POTACAT upload",
			"logbook_id", logbookID,
			"uploaded", report.Uploaded,
			"skipped", report.Skipped,
			"errors", report.Errors,
		)
		return report, nil
	}

	// Fallback to linked ProviderAccount when no active station-location credentials exist.
	link, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderPOTACAT)
	if acctErr != nil {
		if errors.Is(acctErr, ErrNoCredentials) && locErr != nil {
			return report, locErr
		}
		return report, acctErr
	}
	apiKey := trimBearerPrefix(acct.Secret)
	if apiKey == "" {
		if locErr != nil {
			return report, locErr
		}
		return report, ErrNoCredentials
	}

	lastSyncAt := link.LastUploadAt
	if lastSyncAt == nil || lastSyncAt.IsZero() {
		lastSyncAt = link.LastSyncAt
	}
	query := s.db.WithContext(ctx).Where("logbook_id = ?", logbookID)
	if lastSyncAt != nil && !lastSyncAt.IsZero() {
		query = query.Where("updated_at > ?", lastSyncAt.UTC())
	}
	var qsos []model.QSO
	if err := query.Order("updated_at ASC, id ASC").Find(&qsos).Error; err != nil {
		return report, fmt.Errorf("syncer: query POTACAT QSOs: %w", err)
	}

	lastAccepted, runErr := s.uploadPOTACATBatches(
		ctx, logbookID, "", defaultPOTACATEndpoint, apiKey, qsos, &report,
		func(reason string) {
			s.disableProviderAccount(ctx, acct.ID, ProviderPOTACAT, reason)
		},
	)
	if runErr != nil {
		report.Message = runErr.Error()
		s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, lastAccepted != nil, lastAccepted)
		return report, runErr
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to POTACAT (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
	s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, lastAccepted != nil, lastAccepted)
	s.logger.InfoContext(ctx, "completed POTACAT upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"skipped", report.Skipped,
		"errors", report.Errors,
	)
	return report, nil
}

func (s *Service) uploadPOTACATBatches(
	ctx context.Context,
	logbookID, stationLocationID, endpoint, apiKey string,
	qsos []model.QSO,
	report *SyncReport,
	onAuthFail func(reason string),
) (*time.Time, error) {
	var lastAcceptedAt *time.Time
	idx := 0
	for idx < len(qsos) {
		if err := ctx.Err(); err != nil {
			return lastAcceptedAt, err
		}

		// Pack a batch respecting both potacatMaxBatchCount (200) and potacatMaxPayloadBytes (1.9 MB).
		var payloadBuf bytes.Buffer
		payloadBuf.WriteString(`{"contacts":[`)
		batchStart := idx
		batchCount := 0

		for idx < len(qsos) && batchCount < potacatMaxBatchCount {
			itemBytes, marshalErr := json.Marshal(qsoToPOTACATContact(qsos[idx]))
			if marshalErr != nil {
				report.Errors++
				idx++
				continue
			}
			extra := len(itemBytes) + 2 // item + closing "]}"
			if batchCount > 0 {
				extra++ // leading comma
			}
			if batchCount > 0 && payloadBuf.Len()+extra > potacatMaxPayloadBytes {
				break
			}
			if batchCount > 0 {
				payloadBuf.WriteByte(',')
			}
			payloadBuf.Write(itemBytes)
			batchCount++
			idx++
		}
		if batchCount == 0 {
			continue
		}
		payloadBuf.WriteString(`]}`)
		batch := qsos[batchStart:idx]

		status, body, reqErr := s.postPOTACAT(ctx, endpoint, apiKey, potacatBatchIdempotencyKey(batch), payloadBuf.Bytes())
		if reqErr != nil {
			report.Errors += len(batch)
			s.logger.WarnContext(ctx, "POTACAT upload request failed",
				"logbook_id", logbookID,
				"station_location_id", stationLocationID,
				"batch_size", len(batch),
				"error", reqErr,
			)
			return lastAcceptedAt, nil
		}

		if status == http.StatusOK || status == http.StatusCreated {
			tallyPOTACATResponse(body, len(batch), report)
			ts := batch[len(batch)-1].UpdatedAt.UTC()
			lastAcceptedAt = &ts
			continue
		}

		authFail, rateLimited, payloadTooLarge, validationErr, parsedErr, reason := classifyPOTACATError(status, body)
		report.Errors += len(batch)
		if authFail {
			if onAuthFail != nil {
				onAuthFail(reason)
			}
			return lastAcceptedAt, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
		}
		if rateLimited {
			s.logger.WarnContext(ctx, "POTACAT rate limited; stopping upload batch",
				"logbook_id", logbookID,
				"station_location_id", stationLocationID,
				"request_id", parsedErr.RequestID,
				"reason", reason,
			)
			return lastAcceptedAt, fmt.Errorf("%w: %s", ErrRateLimited, reason)
		}
		if payloadTooLarge {
			s.logger.WarnContext(ctx, "POTACAT payload too large; stopping upload batch",
				"logbook_id", logbookID,
				"station_location_id", stationLocationID,
				"batch_size", len(batch),
				"request_id", parsedErr.RequestID,
				"reason", reason,
			)
			return lastAcceptedAt, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
		}
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict {
			s.logger.WarnContext(ctx, "POTACAT upload permanently rejected",
				"logbook_id", logbookID,
				"station_location_id", stationLocationID,
				"status", status,
				"request_id", parsedErr.RequestID,
				"reason", reason,
			)
			return lastAcceptedAt, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
		}
		if validationErr {
			s.logger.WarnContext(ctx, "POTACAT batch validation failed; continuing",
				"logbook_id", logbookID,
				"station_location_id", stationLocationID,
				"batch_size", len(batch),
				"field", parsedErr.Field,
				"hint", parsedErr.Hint,
				"request_id", parsedErr.RequestID,
				"reason", reason,
			)
			continue
		}

		s.logger.WarnContext(ctx, "POTACAT upload failed",
			"logbook_id", logbookID,
			"station_location_id", stationLocationID,
			"status", status,
			"request_id", parsedErr.RequestID,
			"reason", reason,
		)
		return lastAcceptedAt, nil
	}
	return lastAcceptedAt, nil
}

func tallyPOTACATResponse(body []byte, batchSize int, report *SyncReport) {
	var resp potacatUploadResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		report.Uploaded += batchSize
		return
	}
	if resp.Summary != nil {
		report.Uploaded += resp.Summary.Created
		report.Skipped += resp.Summary.Exists + resp.Summary.Duplicates + resp.Summary.Duplicate + resp.Summary.Skipped
		report.Errors += resp.Summary.Errors
		return
	}
	trimmedData := bytes.TrimSpace(resp.Data)
	if len(trimmedData) > 0 && trimmedData[0] == '[' {
		var items []potacatContactResult
		if err := json.Unmarshal(trimmedData, &items); err == nil && len(items) > 0 {
			for _, item := range items {
				switch strings.ToLower(strings.TrimSpace(item.Status)) {
				case "exists", "duplicate", "skipped":
					report.Skipped++
				case "error", "failed", "rejected":
					report.Errors++
				default:
					report.Uploaded++
				}
			}
			return
		}
	}
	switch strings.ToLower(strings.TrimSpace(resp.Status)) {
	case "exists", "duplicate":
		report.Skipped += batchSize
	default:
		report.Uploaded += batchSize
	}
}

func (s *Service) uploadDCL(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderDCL, Direction: "upload"}

	now := time.Now().UTC()
	creds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredDCL)
	if err != nil {
		return report, err
	}

	if len(creds) > 0 {
		for _, cred := range creds {
			token := strings.TrimSpace(cred.Secret)
			if token == "" {
				continue
			}
			endpoint := strings.TrimSpace(cred.EndpointURL)
			if endpoint == "" {
				endpoint = defaultDCLEndpoint
			}

			var qsos []model.QSO
			if err := s.db.WithContext(ctx).
				Where(
					"logbook_id = ? AND station_location_id = ? AND dcl_qsl_sent IN ?",
					logbookID, cred.StationLocationID, []string{"", adif.QSLSentNo, adif.QSLSentQueued},
				).
				Order("qso_start ASC, id ASC").
				Find(&qsos).Error; err != nil {
				return report, fmt.Errorf("syncer: query pending DCL QSOs: %w", err)
			}
			if len(qsos) == 0 {
				continue
			}

			credID := cred.ID
			if err := s.postDCLBatch(ctx, logbookID, endpoint, token, qsos, now, &report, func(reason string) {
				s.disableLocationCredential(ctx, credID, locCredDCL, reason)
			}); err != nil {
				report.Message = err.Error()
				s.updateLocationCredSyncState(ctx, cred.ID, report.Message, "", nil)
				return report, err
			}
			credMsg := fmt.Sprintf("uploaded %d QSOs to DCL (%d errors)", report.Uploaded, report.Errors)
			s.updateLocationCredSyncState(ctx, cred.ID, credMsg, "", &now)
		}

		report.Message = fmt.Sprintf("uploaded %d QSOs to DCL (%d errors)", report.Uploaded, report.Errors)
		s.logger.InfoContext(ctx, "completed DCL upload",
			"logbook_id", logbookID,
			"uploaded", report.Uploaded,
			"errors", report.Errors,
		)
		return report, nil
	}

	// Fallback to account-scoped DCL credential.
	link, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderDCL)
	if err != nil {
		return report, err
	}
	token := strings.TrimSpace(acct.Secret)
	if token == "" {
		return report, ErrNoCredentials
	}

	var qsos []model.QSO
	if err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND dcl_qsl_sent IN ?", logbookID, []string{"", adif.QSLSentNo, adif.QSLSentQueued}).
		Order("qso_start ASC, id ASC").
		Find(&qsos).Error; err != nil {
		return report, fmt.Errorf("syncer: query pending DCL QSOs: %w", err)
	}
	if len(qsos) > 0 {
		if err := s.postDCLBatch(ctx, logbookID, defaultDCLEndpoint, token, qsos, now, &report, func(reason string) {
			s.disableProviderAccount(ctx, acct.ID, ProviderDCL, reason)
		}); err != nil {
			report.Message = err.Error()
			s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, false, nil)
			return report, err
		}
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to DCL (%d errors)", report.Uploaded, report.Errors)
	s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, true, &now)
	s.logger.InfoContext(ctx, "completed DCL upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"errors", report.Errors,
	)
	return report, nil
}

func (s *Service) postDCLBatch(
	ctx context.Context,
	logbookID, endpoint, token string,
	qsos []model.QSO,
	now time.Time,
	report *SyncReport,
	onAuthFail func(reason string),
) error {
	payload := s.formatQSOsAsADIF(qsos, nil, nil)
	bodyBytes, err := json.Marshal(struct {
		Key  string `json:"key"`
		ADIF string `json:"adif"`
	}{
		Key:  token,
		ADIF: payload,
	})
	if err != nil {
		report.Errors += len(qsos)
		return fmt.Errorf("syncer: marshal DCL ADIF payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		report.Errors += len(qsos)
		return fmt.Errorf("syncer: build DCL upload request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		report.Errors += len(qsos)
		s.logger.WarnContext(ctx, "DCL ADIF upload request failed",
			"logbook_id", logbookID,
			"error", err,
		)
		return fmt.Errorf("syncer: DCL ADIF upload failed: %w", err)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		reason := extractJSONErrorReason(body, fmt.Sprintf("DCL rejected credentials (HTTP %d)", status))
		report.Errors += len(qsos)
		if onAuthFail != nil {
			onAuthFail(reason)
		}
		return fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status == http.StatusTooManyRequests {
		reason := extractJSONErrorReason(body, "DCL rate limited ADIF upload (HTTP 429)")
		report.Errors += len(qsos)
		s.logger.WarnContext(ctx, "DCL rate limited ADIF upload",
			"logbook_id", logbookID,
			"reason", reason,
		)
		return fmt.Errorf("%w: %s", ErrRateLimited, reason)
	}
	if status >= http.StatusBadRequest && status < http.StatusInternalServerError {
		reason := extractJSONErrorReason(body, fmt.Sprintf("DCL rejected ADIF upload (HTTP %d)", status))
		report.Errors += len(qsos)
		s.logger.WarnContext(ctx, "DCL ADIF upload permanently rejected",
			"logbook_id", logbookID,
			"status", status,
			"reason", reason,
		)
		return fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		reason := extractJSONErrorReason(body, fmt.Sprintf("DCL ADIF upload failed (HTTP %d)", status))
		report.Errors += len(qsos)
		s.logger.WarnContext(ctx, "DCL ADIF upload failed",
			"logbook_id", logbookID,
			"status", status,
			"reason", reason,
		)
		return fmt.Errorf("syncer: %s", reason)
	}

	ids := make([]string, 0, len(qsos))
	for _, q := range qsos {
		ids = append(ids, q.ID)
	}
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id IN ? AND logbook_id = ?", ids, logbookID).
		Updates(map[string]any{
			"dcl_qsl_sent":      adif.QSLSentYes,
			"dcl_qsl_sent_date": &now,
			"updated_at":        now,
		}).Error; err != nil {
		return fmt.Errorf("syncer: mark DCL QSOs uploaded: %w", err)
	}
	report.Uploaded += len(qsos)
	return nil
}

func isQO100Endpoint(endpoint string) bool {
	if u, err := url.Parse(strings.TrimSpace(endpoint)); err == nil && u.Hostname() != "" {
		return strings.Contains(strings.ToLower(u.Hostname()), "qo100dx.club")
	}
	return strings.Contains(strings.ToLower(endpoint), "qo100dx.club")
}

func isQO100QSO(q model.QSO) bool {
	return strings.EqualFold(strings.TrimSpace(q.SatName), "QO-100")
}

func (s *Service) uploadWebADIF(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderWebADIF, Direction: "upload"}

	type webADIFTarget struct {
		stationLocationID string
		endpoint          string
		apiKey            string
		lastSyncAt        *time.Time
		onAuthFail        func(reason string)
		onSyncState       func(result string, syncAt *time.Time)
	}

	creds, locErr := s.loadStationLocationCredentials(ctx, logbookID, locCredWebADIF)
	if locErr != nil && !errors.Is(locErr, ErrAccountDisabled) {
		return report, locErr
	}

	targets := make([]webADIFTarget, 0, len(creds))
	for _, cred := range creds {
		apiKey := strings.TrimSpace(cred.Secret)
		if apiKey == "" {
			continue
		}
		base := strings.TrimRight(strings.TrimSpace(cred.EndpointURL), "/")
		if base == "" {
			base = defaultWebADIFBaseURL
		}
		endpoint := base
		if !strings.HasSuffix(strings.ToLower(endpoint), "/qso") {
			endpoint += "/qso"
		}
		credID := cred.ID
		targets = append(targets, webADIFTarget{
			stationLocationID: cred.StationLocationID,
			endpoint:          endpoint,
			apiKey:            apiKey,
			lastSyncAt:        cred.LastSyncAt,
			onAuthFail: func(reason string) {
				s.disableLocationCredential(ctx, credID, locCredWebADIF, reason)
			},
			onSyncState: func(result string, syncAt *time.Time) {
				s.updateLocationCredSyncState(ctx, credID, result, "", syncAt)
			},
		})
	}

	if len(targets) == 0 {
		// Fallback to logbook-linked WebADIF ProviderAccount when no active station-location credentials exist.
		link, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderWebADIF)
		if acctErr == nil && strings.TrimSpace(acct.Secret) != "" {
			acctID := acct.ID
			linkID := link.ID
			lastSyncAt := link.LastUploadAt
			if lastSyncAt == nil || lastSyncAt.IsZero() {
				lastSyncAt = link.LastSyncAt
			}
			targets = append(targets, webADIFTarget{
				endpoint:   defaultWebADIFBaseURL + "/qso",
				apiKey:     strings.TrimSpace(acct.Secret),
				lastSyncAt: lastSyncAt,
				onAuthFail: func(reason string) {
					s.disableProviderAccount(ctx, acctID, ProviderWebADIF, reason)
				},
				onSyncState: func(result string, syncAt *time.Time) {
					s.updateLinkSyncState(ctx, linkID, "upload", result, syncAt != nil, syncAt)
				},
			})
		} else if acctErr != nil && !errors.Is(acctErr, ErrNoCredentials) {
			return report, acctErr
		}
	}

	if len(targets) == 0 {
		if locErr != nil {
			return report, locErr
		}
		return report, ErrNoCredentials
	}

	for _, target := range targets {
		query := s.db.WithContext(ctx).Where("logbook_id = ?", logbookID)
		if target.stationLocationID != "" {
			query = query.Where("station_location_id = ?", target.stationLocationID)
		}
		if target.lastSyncAt != nil && !target.lastSyncAt.IsZero() {
			query = query.Where("updated_at > ?", target.lastSyncAt.UTC())
		}
		if isQO100Endpoint(target.endpoint) {
			query = query.Where("UPPER(sat_name) = ?", "QO-100")
		}

		var qsos []model.QSO
		if err := query.Order("updated_at ASC, id ASC").Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query WebADIF QSOs: %w", err)
		}
		if len(qsos) == 0 {
			continue
		}

		var (
			lastAcceptedAt *time.Time
			credUploaded   int
			credErrors     int
		)
		for _, q := range qsos {
			if err := ctx.Err(); err != nil {
				target.onSyncState(err.Error(), lastAcceptedAt)
				return report, err
			}

			req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.endpoint, strings.NewReader(formatQSOAsADIF(q)))
			if err != nil {
				credErrors++
				report.Errors++
				break
			}
			req.Header.Set("X-API-Key", target.apiKey)
			req.Header.Set("Content-Type", "text/plain; charset=utf-8")

			status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
			if err != nil {
				credErrors++
				report.Errors++
				s.logger.WarnContext(ctx, "WebADIF QSO upload request failed",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"error", err,
				)
				break
			}
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				reason := extractJSONErrorReason(body, fmt.Sprintf("WebADIF rejected credentials (HTTP %d)", status))
				target.onAuthFail(reason)
				target.onSyncState(reason, lastAcceptedAt)
				report.Errors++
				report.Message = reason
				return report, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
			}
			if status == http.StatusTooManyRequests {
				reason := extractJSONErrorReason(body, "WebADIF rate limited QSO upload (HTTP 429)")
				target.onSyncState(reason, lastAcceptedAt)
				report.Errors++
				report.Message = reason
				s.logger.WarnContext(ctx, "WebADIF rate limited; stopping upload batch",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"reason", reason,
				)
				return report, fmt.Errorf("%w: %s", ErrRateLimited, reason)
			}
			if status == http.StatusBadRequest || status == http.StatusMethodNotAllowed || status == http.StatusNotAcceptable {
				reason := extractJSONErrorReason(body, fmt.Sprintf("WebADIF rejected QSO (HTTP %d)", status))
				target.onSyncState(reason, lastAcceptedAt)
				report.Errors++
				report.Message = reason
				s.logger.WarnContext(ctx, "WebADIF QSO upload permanently rejected",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", status,
					"reason", reason,
				)
				return report, fmt.Errorf("%w: %s", ErrPermanentRejection, reason)
			}
			if status < http.StatusOK || status >= http.StatusMultipleChoices {
				reason := extractJSONErrorReason(body, fmt.Sprintf("WebADIF rejected QSO (HTTP %d)", status))
				credErrors++
				report.Errors++
				s.logger.WarnContext(ctx, "WebADIF QSO upload failed",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", status,
					"reason", reason,
				)
				break
			}

			credUploaded++
			report.Uploaded++
			ts := q.UpdatedAt.UTC()
			lastAcceptedAt = &ts
		}

		credMsg := fmt.Sprintf("uploaded %d QSOs to WebADIF (%d errors)", credUploaded, credErrors)
		target.onSyncState(credMsg, lastAcceptedAt)
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to WebADIF (%d errors)", report.Uploaded, report.Errors)
	s.logger.InfoContext(ctx, "completed WebADIF upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"errors", report.Errors,
	)
	return report, nil
}
