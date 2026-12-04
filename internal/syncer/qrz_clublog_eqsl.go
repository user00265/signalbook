package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/httpx"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	qrzLogbookEndpoint       = "https://logbook.qrz.com/api"
	qrzFetchPageSize         = 250
	qrzMaxConsecutive5xx     = 3
	clubLogAPIBase           = "https://clublog.org/api/v1"
	clubLogBatchMax          = 100
	clubLogPollInterval       = 5 * time.Second
	clubLogPollTimeout        = 30 * time.Minute
	clubLogMaxRetryAfterWait  = 2 * time.Minute
	clubLogBlock444Cooldown   = time.Hour
	clubLogDefault429Cooldown = 15 * time.Minute
	eqslBaseURL               = "https://www.eqsl.cc/qslcard/"
	eqslImportEndpoint       = "https://www.eqsl.cc/qslcard/ImportADIF.cfm"
	eqslInboxEndpoint        = "https://www.eqsl.cc/qslcard/DownloadInBox.cfm"
	eqslGetCardEndpoint      = "https://www.eqsl.cc/qslcard/GeteQSL.cfm"
)

var (
	errClubLogForbidden = errors.New("ClubLog forbidden")

	reQRZKey      = regexp.MustCompile(`(?:^|&)([A-Z][A-Z0-9_]*)=`)
	reEQSLADILink = regexp.MustCompile(`(?i)href\s*=\s*["']?([^"'\s>]+\.adi)["']?`)
	reEQSLImgSrc  = regexp.MustCompile(`(?i)<img[^>]+src\s*=\s*["']([^"']+)["']`)
	reEQSLResult  = regexp.MustCompile(`(?i)Result:\s*(\d+)\s+out\s+of\s+(\d+)\s+records?\s+added`)
	reHTMLTag     = regexp.MustCompile(`<[^>]*>`)
)

// QRZStatus holds logbook summary metadata returned by QRZ Logbook ACTION=STATUS.
type QRZStatus struct {
	BookID    string `json:"book_id"`
	Callsign  string `json:"callsign"`
	Owner     string `json:"owner"`
	Count     int    `json:"count"`
	Confirmed int    `json:"confirmed"`
	DXCCCount int    `json:"dxcc_count"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

// parseQRZResponse parses QRZ Logbook key=value&key2=value2 responses without
// url.QueryUnescape so HTML-escaped ADIF payloads and signed "+09" RST reports
// are preserved intact.
func parseQRZResponse(body []byte) map[string]string {
	raw := strings.TrimSpace(string(body))
	vals := make(map[string]string)
	if raw == "" {
		return vals
	}
	matches := reQRZKey.FindAllStringSubmatchIndex(raw, -1)
	if len(matches) == 0 {
		return vals
	}
	for i, m := range matches {
		key := raw[m[2]:m[3]]
		valStart := m[1]
		valEnd := len(raw)
		if i+1 < len(matches) {
			valEnd = matches[i+1][0]
		}
		vals[key] = html.UnescapeString(strings.TrimSpace(raw[valStart:valEnd]))
	}
	return vals
}

// CheckQRZStatus queries QRZ Logbook ACTION=STATUS to verify an API key and
// return remote logbook counters.
func (s *Service) CheckQRZStatus(ctx context.Context, apiKey string) (QRZStatus, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return QRZStatus{}, fmt.Errorf("%w: api_key is required", ErrInvalidInput)
	}
	if s.httpClient == nil {
		return QRZStatus{}, errors.New("syncer: http client is required")
	}

	form := url.Values{
		"ACTION": {"STATUS"},
		"KEY":    {apiKey},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, qrzLogbookEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return QRZStatus{}, fmt.Errorf("syncer: build QRZ status request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return QRZStatus{}, fmt.Errorf("syncer: QRZ status request failed: %w", err)
	}
	if status == http.StatusTooManyRequests {
		return QRZStatus{}, fmt.Errorf("%w: QRZ returned HTTP 429", ErrRateLimited)
	}

	vals := parseQRZResponse(body)
	result := strings.ToUpper(vals["RESULT"])
	reason := strings.TrimSpace(vals["REASON"])
	if isQRZAuthFailure(status, result, reason) {
		if reason == "" {
			reason = fmt.Sprintf("QRZ rejected credentials (HTTP %d, RESULT=%s)", status, result)
		}
		return QRZStatus{}, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status != http.StatusOK || result != "OK" {
		if reason == "" {
			reason = fmt.Sprintf("HTTP %d, RESULT=%s", status, result)
		}
		return QRZStatus{}, fmt.Errorf("syncer: QRZ status failed: %s", reason)
	}

	out := QRZStatus{
		BookID:    vals["BOOKID"],
		Callsign:  vals["CALLSIGN"],
		Owner:     vals["OWNER"],
		StartDate: vals["START_DATE"],
		EndDate:   vals["END_DATE"],
	}
	if n, convErr := strconv.Atoi(vals["COUNT"]); convErr == nil {
		out.Count = n
	}
	if n, convErr := strconv.Atoi(vals["CONFIRMED"]); convErr == nil {
		out.Confirmed = n
	}
	if n, convErr := strconv.Atoi(vals["DXCC_COUNT"]); convErr == nil {
		out.DXCCCount = n
	}
	return out, nil
}

// insertQRZQSO inserts a single QSO into QRZ Logbook via ACTION=INSERT without
// OPTION=REPLACE and persists qrz_upload_status, qrz_upload_date, and qrz_log_id.
func (s *Service) insertQRZQSO(
	ctx context.Context,
	logbookID, apiKey string,
	q model.QSO,
	now time.Time,
) (uploaded bool, authFail bool, httpStatus int, err error) {
	form := url.Values{
		"ACTION": {"INSERT"},
		"KEY":    {apiKey},
		"ADIF":   {formatQSOAsADIF(q)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, qrzLogbookEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return false, false, 0, fmt.Errorf("syncer: build QRZ insert request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return false, false, status, err
	}

	vals := parseQRZResponse(body)
	result := strings.ToUpper(vals["RESULT"])
	reason := strings.TrimSpace(vals["REASON"])
	if isQRZAuthFailure(status, result, reason) {
		if reason == "" {
			reason = fmt.Sprintf("QRZ rejected credentials (HTTP %d, RESULT=%s)", status, result)
		}
		return false, true, status, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status == http.StatusTooManyRequests {
		return false, false, status, fmt.Errorf("%w: QRZ returned HTTP 429", ErrRateLimited)
	}
	if status != http.StatusOK {
		return false, false, status, fmt.Errorf("syncer: QRZ insert returned HTTP %d (result=%s reason=%s)", status, result, reason)
	}

	isDuplicate := result == "FAIL" && strings.Contains(strings.ToLower(reason), "duplicate")
	if result != "OK" && result != "REPLACE" && !isDuplicate {
		return false, false, status, fmt.Errorf("syncer: QRZ rejected QSO (result=%s reason=%s)", result, reason)
	}

	updates := map[string]any{
		"qrz_upload_status": adif.QSLSentYes,
		"qrz_upload_date":   &now,
		"updated_at":        now,
	}
	if logID := strings.TrimSpace(vals["LOGID"]); logID != "" {
		updates["qrz_log_id"] = logID
	}
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id = ? AND logbook_id = ?", q.ID, logbookID).
		Updates(updates).Error; err != nil {
		return false, false, status, fmt.Errorf("syncer: mark QRZ QSO uploaded: %w", err)
	}
	return true, false, status, nil
}

type qrzSyncTarget struct {
	apiKey            string
	stationLocationID string
	lastSyncAt        *time.Time
	onAuthFail        func(reason string)
	onSyncState       func(result, cursor string, syncAt *time.Time)
}

func (s *Service) resolveQRZSyncTargets(ctx context.Context, logbookID, direction string) ([]qrzSyncTarget, error) {
	creds, locErr := s.loadStationLocationCredentials(ctx, logbookID, locCredQRZ)
	if locErr != nil && !errors.Is(locErr, ErrAccountDisabled) {
		return nil, locErr
	}

	targets := make([]qrzSyncTarget, 0, len(creds))
	for _, cred := range creds {
		apiKey := strings.TrimSpace(cred.Secret)
		if apiKey == "" {
			continue
		}
		credID := cred.ID
		targets = append(targets, qrzSyncTarget{
			apiKey:            apiKey,
			stationLocationID: cred.StationLocationID,
			lastSyncAt:        cred.LastSyncAt,
			onAuthFail: func(reason string) {
				s.disableLocationCredential(ctx, credID, locCredQRZ, reason)
			},
			onSyncState: func(result, cursor string, syncAt *time.Time) {
				s.updateLocationCredSyncState(ctx, credID, result, cursor, syncAt)
			},
		})
	}
	if len(targets) > 0 {
		return targets, nil
	}

	// Fallback to logbook-linked QRZ.com Logbook ProviderAccount when no station-location key exists.
	link, acct, acctErr := s.loadProviderAccount(ctx, logbookID, ProviderQRZ)
	if acctErr == nil {
		if apiKey := strings.TrimSpace(acct.Secret); apiKey != "" {
			var lastSyncAt *time.Time
			if direction == "download" {
				lastSyncAt = link.LastDownloadAt
			} else {
				lastSyncAt = link.LastUploadAt
			}
			if lastSyncAt == nil || lastSyncAt.IsZero() {
				lastSyncAt = link.LastSyncAt
			}
			acctID := acct.ID
			linkID := link.ID
			return []qrzSyncTarget{{
				apiKey:     apiKey,
				lastSyncAt: lastSyncAt,
				onAuthFail: func(reason string) {
					s.disableProviderAccount(ctx, acctID, ProviderQRZ, reason)
				},
				onSyncState: func(result, _ string, syncAt *time.Time) {
					s.updateLinkSyncState(ctx, linkID, direction, result, syncAt != nil, syncAt)
				},
			}}, nil
		}
	} else if !errors.Is(acctErr, ErrNoCredentials) {
		return nil, acctErr
	}

	if locErr != nil {
		return nil, locErr
	}
	return nil, ErrNoCredentials
}

func (s *Service) uploadQRZ(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderQRZ, Direction: "upload"}

	targets, err := s.resolveQRZSyncTargets(ctx, logbookID, "upload")
	if err != nil {
		return report, err
	}

	now := time.Now().UTC()
	for _, target := range targets {
		query := s.db.WithContext(ctx).
			Where("logbook_id = ? AND qrz_upload_status IN ?", logbookID, []string{"", adif.QSLSentNo, adif.QSLSentQueued})
		if target.stationLocationID != "" {
			query = query.Where("station_location_id = ?", target.stationLocationID)
		}

		var qsos []model.QSO
		if err := query.Order("qso_start ASC, id ASC").Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query pending QRZ QSOs: %w", err)
		}

		consecutive5xx := 0
		credUploaded := 0
		credErrors := 0

		for _, q := range qsos {
			if err := ctx.Err(); err != nil {
				return report, err
			}

			uploaded, authFail, status, insertErr := s.insertQRZQSO(ctx, logbookID, target.apiKey, q, now)
			if authFail {
				reason := insertErr.Error()
				target.onAuthFail(reason)
				target.onSyncState(reason, "", nil)
				report.Errors++
				report.Message = reason
				return report, fmt.Errorf("syncer: QRZ upload: %w", insertErr)
			}
			if status == http.StatusTooManyRequests || errors.Is(insertErr, ErrRateLimited) {
				reason := "QRZ rate limited (HTTP 429); stopping upload"
				target.onSyncState(reason, "", nil)
				report.Errors++
				report.Message = reason
				return report, fmt.Errorf("syncer: %w: QRZ returned HTTP 429", ErrRateLimited)
			}
			if status >= http.StatusInternalServerError {
				consecutive5xx++
				report.Errors++
				credErrors++
				s.logger.WarnContext(ctx, "QRZ logbook upload returned server error",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", status,
					"consecutive_5xx", consecutive5xx,
					"error", insertErr,
				)
				if consecutive5xx >= qrzMaxConsecutive5xx {
					reason := fmt.Sprintf("QRZ returned %d consecutive 5xx responses; stopping upload", consecutive5xx)
					target.onSyncState(reason, "", nil)
					report.Message = reason
					return report, errors.New("syncer: " + reason)
				}
				continue
			}
			consecutive5xx = 0

			if insertErr != nil {
				report.Errors++
				credErrors++
				s.logger.WarnContext(ctx, "QRZ logbook upload rejected QSO",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", status,
					"error", insertErr,
				)
				continue
			}
			if uploaded {
				report.Uploaded++
				credUploaded++
			}
		}

		credMsg := fmt.Sprintf("uploaded %d QSOs (%d errors)", credUploaded, credErrors)
		target.onSyncState(credMsg, "", &now)
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to QRZ (%d errors)", report.Uploaded, report.Errors)
	s.logger.InfoContext(ctx, "completed QRZ logbook upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"errors", report.Errors,
	)
	return report, nil
}

func (s *Service) downloadQRZ(ctx context.Context, logbookID string, fullReconcile bool) (SyncReport, error) {
	report := SyncReport{Provider: ProviderQRZ, Direction: "download"}

	targets, err := s.resolveQRZSyncTargets(ctx, logbookID, "download")
	if err != nil {
		return report, err
	}

	now := time.Now().UTC()
	var earliestQSO struct {
		MinStart *time.Time
	}
	if fullReconcile {
		_ = s.db.WithContext(ctx).
			Model(&model.QSO{}).
			Select("MIN(qso_start) AS min_start").
			Where("logbook_id = ?", logbookID).
			Scan(&earliestQSO).Error
	}

	for _, target := range targets {
		baseOpts := make([]string, 0, 2)
		if fullReconcile {
			baseOpts = append(baseOpts, "TYPE:ADIF")
			if earliestQSO.MinStart != nil && !earliestQSO.MinStart.IsZero() {
				startStr := earliestQSO.MinStart.UTC().Add(-24 * time.Hour).Format("2006-01-02")
				endStr := now.Add(24 * time.Hour).Format("2006-01-02")
				baseOpts = append(baseOpts, fmt.Sprintf("BETWEEN:%s+%s", startStr, endStr))
			}
		} else {
			baseOpts = append(baseOpts, "STATUS:CONFIRMED")
			if target.lastSyncAt != nil && !target.lastSyncAt.IsZero() {
				modSince := target.lastSyncAt.UTC().Add(-24 * time.Hour).Format("2006-01-02")
				baseOpts = append(baseOpts, "MODSINCE:"+modSince)
			}
		}

		var afterLogID int64
		consecutive5xx := 0
		credConfirmed := 0
		credReconciled := 0

		for {
			if err := ctx.Err(); err != nil {
				return report, err
			}

			opts := make([]string, 0, len(baseOpts)+2)
			opts = append(opts, baseOpts...)
			opts = append(opts, fmt.Sprintf("MAX:%d", qrzFetchPageSize), fmt.Sprintf("AFTERLOGID:%d", afterLogID))

			form := url.Values{
				"ACTION": {"FETCH"},
				"KEY":    {target.apiKey},
				"OPTION": {strings.Join(opts, ",")},
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, qrzLogbookEndpoint, strings.NewReader(form.Encode()))
			if err != nil {
				return report, fmt.Errorf("syncer: build QRZ fetch request: %w", err)
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
			if err != nil {
				return report, fmt.Errorf("syncer: fetch QRZ confirmations: %w", err)
			}
			if status == http.StatusTooManyRequests {
				reason := "QRZ fetch rate limited (HTTP 429)"
				target.onSyncState(reason, "", nil)
				return report, fmt.Errorf("syncer: %w: %s", ErrRateLimited, reason)
			}
			if status >= http.StatusInternalServerError {
				consecutive5xx++
				if consecutive5xx >= qrzMaxConsecutive5xx {
					reason := fmt.Sprintf("QRZ fetch returned %d consecutive 5xx responses", consecutive5xx)
					target.onSyncState(reason, "", nil)
					return report, errors.New("syncer: " + reason)
				}
				continue
			}
			consecutive5xx = 0

	vals := parseQRZResponse(body)
	if dataRaw := strings.TrimSpace(vals["DATA"]); dataRaw != "" {
		for k, v := range parseQRZResponse([]byte(dataRaw)) {
			if _, exists := vals[k]; !exists {
				vals[k] = v
			}
		}
	}
	result := strings.ToUpper(vals["RESULT"])
			reason := strings.TrimSpace(vals["REASON"])
			if isQRZAuthFailure(status, result, reason) {
				if reason == "" {
					reason = fmt.Sprintf("QRZ rejected credentials (HTTP %d, RESULT=%s)", status, result)
				}
				target.onAuthFail(reason)
				target.onSyncState(reason, "", nil)
				return report, fmt.Errorf("syncer: QRZ fetch: %w: %s", ErrAccountDisabled, reason)
			}
			if status != http.StatusOK {
				return report, fmt.Errorf("syncer: QRZ fetch returned HTTP %d", status)
			}
			if result == "FAIL" && (strings.TrimSpace(vals["COUNT"]) == "0" ||
				strings.Contains(strings.ToLower(reason), "no records") ||
				(reason == "" && strings.TrimSpace(vals["ADIF"]) == "")) {
				break
			}
			if result != "OK" {
				msg := reason
				if msg == "" {
					msg = "RESULT=" + result
					if cnt := strings.TrimSpace(vals["COUNT"]); cnt != "" {
						msg += " COUNT=" + cnt
					}
				}
				s.logger.WarnContext(ctx, "QRZ fetch returned non-OK result",
					"logbook_id", logbookID,
					"result", result,
					"reason", reason,
					"count", strings.TrimSpace(vals["COUNT"]),
				)
				target.onSyncState("QRZ fetch failed: "+msg, "", nil)
				if result == "FAIL" {
					return report, fmt.Errorf("%w: QRZ fetch failed: %s", ErrPermanentRejection, msg)
				}
				return report, fmt.Errorf("syncer: QRZ fetch failed: %s", msg)
			}

			adifPayload := vals["ADIF"]
			if strings.TrimSpace(adifPayload) == "" {
				break
			}

			pageCount := 0
			var maxLogID int64
			reader := adif.NewReader(strings.NewReader(adifPayload))
			for {
				if err := ctx.Err(); err != nil {
					return report, err
				}
				rec, err := reader.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					report.Errors++
					s.logger.WarnContext(ctx, "failed to parse QRZ confirmation ADIF record",
						"logbook_id", logbookID,
						"error", err,
					)
					break
				}
				pageCount++

				logIDStr := strings.TrimSpace(rec.Fields["APP_QRZLOG_LOGID"])
				if parsedID, convErr := strconv.ParseInt(logIDStr, 10, 64); convErr == nil && parsedID > maxLogID {
					maxLogID = parsedID
				}

				isConfirmed := strings.EqualFold(strings.TrimSpace(rec.Fields["APP_QRZLOG_STATUS"]), "C")
				confirmed, reconciled, matchErr := s.reconcileRemoteQSO(ctx, logbookID, rec, reconcileSpec{
					sentStatusCol: "qrz_upload_status",
					sentDateCol:   "qrz_upload_date",
					rcvdStatusCol: "qrz_qsl_rcvd",
					rcvdDateCol:   "qrz_qsl_rcvd_date",
					extIDCol:      "qrz_log_id",
					extIDVal:      logIDStr,
					isConfirmed:   isConfirmed,
				}, now)
				if matchErr != nil {
					return report, matchErr
				}
				if confirmed {
					report.Confirmed++
					credConfirmed++
				}
				if reconciled {
					report.Reconciled++
					credReconciled++
				}
				if !confirmed && !reconciled {
					report.Skipped++
				}
			}

			count := pageCount
			if reportedCount, convErr := strconv.Atoi(strings.TrimSpace(vals["COUNT"])); convErr == nil && reportedCount >= 0 {
				count = reportedCount
			}
			if count < qrzFetchPageSize || maxLogID == 0 || maxLogID < afterLogID {
				if maxLogID > 0 && maxLogID >= afterLogID {
					afterLogID = maxLogID + 1
				}
				break
			}
			afterLogID = maxLogID + 1
		}

		cursor := ""
		if afterLogID > 0 {
			cursor = strconv.FormatInt(afterLogID-1, 10)
		}
		credMsg := fmt.Sprintf("downloaded %d confirmed, %d reconciled", credConfirmed, credReconciled)
		target.onSyncState(credMsg, cursor, &now)
	}

	report.Message = fmt.Sprintf("QRZ download: %d confirmed, %d marked uploaded (%d unmatched)", report.Confirmed, report.Reconciled, report.Skipped)
	s.logger.InfoContext(ctx, "completed QRZ confirmation download",
		"logbook_id", logbookID,
		"confirmed", report.Confirmed,
		"reconciled", report.Reconciled,
		"skipped", report.Skipped,
		"errors", report.Errors,
	)
	return report, nil
}

// --- ClubLog v1 REST API ---

type clubLogQSOInput struct {
	Call        string   `json:"call"`
	DXCall      string   `json:"dxcall"`
	Datetime    string   `json:"datetime"`
	DatetimeOff string   `json:"datetime_off,omitempty"`
	Band        string   `json:"band"`
	Freq        *float64 `json:"freq,omitempty"`
	Mode        string   `json:"mode"`
	Submode     string   `json:"submode,omitempty"`
	RSTSent     string   `json:"rst_sent,omitempty"`
	RSTRcvd     string   `json:"rst_rcvd,omitempty"`
	Grid        string   `json:"grid,omitempty"`
	Operator    string   `json:"operator,omitempty"`
	PropMode    string   `json:"prop_mode,omitempty"`
	SatName     string   `json:"sat_name,omitempty"`
}

func clubLogUserAgent(version, operatorCall string) string {
	ver := strings.TrimLeft(strings.TrimSpace(version), "vV")
	if ver == "" {
		ver = "dev"
	}
	return fmt.Sprintf("SignalBook/%s (%s)", ver, strings.ToUpper(strings.TrimSpace(operatorCall)))
}

// clubLogCallPath escapes each slash-delimited segment of call so portable
// callsigns like W1AW/P retain literal slashes in ClubLog v1 URL paths.
func clubLogCallPath(call string) string {
	parts := strings.Split(strings.ToUpper(strings.TrimSpace(call)), "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func buildClubLogQSOInput(q model.QSO) clubLogQSOInput {
	call := strings.ToUpper(strings.TrimSpace(q.StationCallsign))
	in := clubLogQSOInput{
		Call:     call,
		DXCall:   strings.ToUpper(strings.TrimSpace(q.Call)),
		Datetime: q.QSOStart.UTC().Format(time.RFC3339),
		Band:     strings.ToLower(strings.TrimSpace(q.Band)),
		Mode:     strings.ToUpper(strings.TrimSpace(q.Mode)),
		Submode:  strings.ToUpper(strings.TrimSpace(q.Submode)),
		RSTSent:  strings.TrimSpace(q.RSTSent),
		RSTRcvd:  strings.TrimSpace(q.RSTRcvd),
		Grid:     strings.TrimSpace(q.Grid),
		PropMode: strings.ToUpper(strings.TrimSpace(q.PropMode)),
		SatName:  strings.TrimSpace(q.SatName),
	}
	if q.QSOEnd != nil && !q.QSOEnd.IsZero() {
		in.DatetimeOff = q.QSOEnd.UTC().Format(time.RFC3339)
	}
	if q.FreqHz > 0 {
		if mhz, err := strconv.ParseFloat(adif.FormatHzToMHz(q.FreqHz), 64); err == nil {
			in.Freq = &mhz
		}
	}
	if op := strings.ToUpper(strings.TrimSpace(q.Operator)); op != "" && op != call {
		in.Operator = op
	}
	return in
}

func parseJSONID(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.TrimSpace(s)
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		return strconv.FormatInt(n, 10)
	}
	return strings.Trim(trimmed, "\" ")
}

func jsonTopLevelKeys(body []byte) []string {
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil || len(obj) == 0 {
		return nil
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func isClubLogAcceptedStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "created", "updated", "duplicate", "ok":
		return true
	default:
		return false
	}
}

func parseClubLogBodyRetryAfter(body []byte) (time.Duration, bool) {
	if len(bytes.TrimSpace(body)) == 0 {
		return 0, false
	}
	var payload struct {
		Details struct {
			RetryAfter *float64 `json:"retry_after"`
		} `json:"details"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.Details.RetryAfter == nil {
		return 0, false
	}
	secs := *payload.Details.RetryAfter
	if secs <= 0 {
		return 0, false
	}
	return time.Duration(secs * float64(time.Second)), true
}

func (s *Service) doClubLogRequest(
	ctx context.Context,
	method, endpoint, token, operatorCall, acctID, contentType string,
	bodyBytes []byte,
) (status int, respBody []byte, headers http.Header, rateLimited bool, err error) {
	ua := clubLogUserAgent(s.version, operatorCall)
	reqCtx := httpx.WithoutRetry(ctx)
	for attempt := range 2 {
		var bodyReader io.Reader
		if len(bodyBytes) > 0 {
			bodyReader = bytes.NewReader(bodyBytes)
		}
		req, reqErr := http.NewRequestWithContext(reqCtx, method, endpoint, bodyReader)
		if reqErr != nil {
			return 0, nil, nil, false, reqErr
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("User-Agent", ua)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}

		status, respBody, headers, err = s.doHTTPRequest(reqCtx, req, maxResponseBytes)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				until := time.Now().UTC().Add(clubLogBlock444Cooldown)
				s.setProviderAccountBlockedUntil(ctx, acctID, until)
				return status, respBody, headers, true, fmt.Errorf(
					"%w: ClubLog blocked request (HTTP 444); pausing until %s UTC to avoid prolonging block",
					ErrRateLimited,
					until.Format("2006-01-02 15:04"),
				)
			}
			return status, respBody, headers, false, err
		}
		if status == 444 {
			until := time.Now().UTC().Add(clubLogBlock444Cooldown)
			s.setProviderAccountBlockedUntil(ctx, acctID, until)
			return status, respBody, headers, true, fmt.Errorf(
				"%w: ClubLog blocked request (HTTP 444); pausing until %s UTC to avoid prolonging block",
				ErrRateLimited,
				until.Format("2006-01-02 15:04"),
			)
		}
		if status != http.StatusTooManyRequests {
			return status, respBody, headers, false, nil
		}

		now := time.Now().UTC()
		delay, ok := httpx.ParseRetryAfter(headers.Get("Retry-After"), now)
		if !ok {
			delay, ok = parseClubLogBodyRetryAfter(respBody)
		}
		if attempt == 0 && ok && delay > 0 && delay <= clubLogMaxRetryAfterWait {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return status, respBody, headers, true, ctx.Err()
			case <-timer.C:
			}
			continue
		}
		cooldown := clubLogDefault429Cooldown
		if ok && delay > 0 {
			cooldown = delay
		}
		s.setProviderAccountBlockedUntil(ctx, acctID, now.Add(cooldown))
		reason := extractProblemJSONReason(respBody, "ClubLog rate limited (HTTP 429)")
		return status, respBody, headers, true, fmt.Errorf("%w: %s", ErrRateLimited, reason)
	}
	return status, respBody, headers, true, fmt.Errorf("%w: ClubLog rate limited (HTTP 429)", ErrRateLimited)
}

// uploadClubLogSingleQSO uploads a single QSO via POST /api/v1/qso and persists
// clublog_upload_status, clublog_upload_date, and clublog_qso_id on success.
func (s *Service) uploadClubLogSingleQSO(
	ctx context.Context,
	logbookID, token, operatorCall, acctID string,
	q model.QSO,
	now time.Time,
) (uploaded bool, authFail bool, rateLimited bool, err error) {
	payload, err := json.Marshal(buildClubLogQSOInput(q))
	if err != nil {
		return false, false, false, fmt.Errorf("syncer: encode ClubLog QSO payload: %w", err)
	}

	status, body, _, rateLimited, err := s.doClubLogRequest(
		ctx,
		http.MethodPost,
		clubLogAPIBase+"/qso",
		token,
		operatorCall,
		acctID,
		"application/json",
		payload,
	)
	if rateLimited {
		return false, false, true, err
	}
	if err != nil {
		return false, false, false, err
	}
	if status == http.StatusUnauthorized {
		reason := extractProblemJSONReason(body, "ClubLog rejected token (HTTP 401)")
		s.disableProviderAccount(ctx, acctID, ProviderClubLog, reason)
		return false, true, false, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status == http.StatusForbidden {
		reason := extractProblemJSONReason(body, "ClubLog callsign not on account (HTTP 403)")
		return false, false, false, fmt.Errorf("%w: %w: %s", ErrPermanentRejection, errClubLogForbidden, reason)
	}
	if status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog returned HTTP %d", status))
		return false, false, false, fmt.Errorf("%w: ClubLog rejected QSO (HTTP %d): %s", ErrPermanentRejection, status, reason)
	}
	if status != http.StatusCreated && status != http.StatusOK {
		reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog returned HTTP %d", status))
		return false, false, false, fmt.Errorf("syncer: ClubLog rejected QSO (HTTP %d): %s", status, reason)
	}

	var resp struct {
		Status   string          `json:"status"`
		QSOID    json.RawMessage `json:"qsoid"`
		TestMode bool            `json:"test_mode"`
		Message  string          `json:"message"`
		Reason   string          `json:"reason"`
		Error    string          `json:"error"`
	}
	if len(bytes.TrimSpace(body)) > 0 {
		if unmarshalErr := json.Unmarshal(body, &resp); unmarshalErr == nil {
			if strings.Contains(strings.ToLower(resp.Message), "dropped") {
				return false, false, false, fmt.Errorf("syncer: ClubLog dropped QSO: %s", strings.TrimSpace(resp.Message))
			}
			if resp.TestMode {
				s.logger.InfoContext(ctx, "ClubLog accepted QSO in test mode; not marking uploaded",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", resp.Status,
					"message", strings.TrimSpace(resp.Message),
				)
				return false, false, false, nil
			}
			if !isClubLogAcceptedStatus(resp.Status) {
				reason := strings.TrimSpace(resp.Reason)
				if reason == "" {
					reason = strings.TrimSpace(resp.Error)
				}
				if reason == "" {
					reason = strings.TrimSpace(resp.Message)
				}
				if reason == "" {
					reason = "status=" + resp.Status
				}
				return false, false, false, fmt.Errorf("syncer: ClubLog rejected QSO: %s", reason)
			}
		}
	}

	updates := map[string]any{
		"clublog_upload_status": adif.QSLSentYes,
		"clublog_upload_date":   &now,
		"updated_at":            now,
	}
	if qsoID := parseJSONID(resp.QSOID); qsoID != "" {
		updates["clublog_qso_id"] = qsoID
	}
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id = ? AND logbook_id = ?", q.ID, logbookID).
		Updates(updates).Error; err != nil {
		return false, false, false, fmt.Errorf("syncer: mark ClubLog QSO uploaded: %w", err)
	}
	return true, false, false, nil
}

func (s *Service) markClubLogQSOUploaded(ctx context.Context, logbookID, qsoID, clubLogQSOID string, now time.Time) error {
	updates := map[string]any{
		"clublog_upload_status": adif.QSLSentYes,
		"clublog_upload_date":   &now,
		"updated_at":            now,
	}
	if strings.TrimSpace(clubLogQSOID) != "" {
		updates["clublog_qso_id"] = strings.TrimSpace(clubLogQSOID)
	}
	return s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id = ? AND logbook_id = ?", qsoID, logbookID).
		Updates(updates).Error
}

func (s *Service) uploadClubLogBatch(
	ctx context.Context,
	logbookID, token, operatorCall, acctID string,
	group []model.QSO,
	now time.Time,
) (uploaded int, errCount int, authFail bool, rateLimited bool, err error) {
	items := make([]clubLogQSOInput, 0, len(group))
	for _, q := range group {
		items = append(items, buildClubLogQSOInput(q))
	}
	payload, err := json.Marshal(struct {
		QSOs []clubLogQSOInput `json:"qsos"`
	}{QSOs: items})
	if err != nil {
		return 0, len(group), false, false, fmt.Errorf("syncer: encode ClubLog batch payload: %w", err)
	}

	status, body, _, rateLimited, reqErr := s.doClubLogRequest(
		ctx,
		http.MethodPost,
		clubLogAPIBase+"/qso/batch",
		token,
		operatorCall,
		acctID,
		"application/json",
		payload,
	)
	if rateLimited {
		return 0, len(group), false, true, reqErr
	}
	if reqErr != nil {
		return 0, len(group), false, false, reqErr
	}
	if status == http.StatusUnauthorized {
		reason := extractProblemJSONReason(body, "ClubLog rejected token (HTTP 401)")
		s.disableProviderAccount(ctx, acctID, ProviderClubLog, reason)
		return 0, len(group), true, false, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status == http.StatusForbidden {
		reason := extractProblemJSONReason(body, "ClubLog callsign not on account (HTTP 403)")
		return 0, len(group), false, false, fmt.Errorf("%w: %w: %s", ErrPermanentRejection, errClubLogForbidden, reason)
	}
	if status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog batch returned HTTP %d", status))
		return 0, len(group), false, false, fmt.Errorf("%w: ClubLog batch rejected (HTTP %d): %s", ErrPermanentRejection, status, reason)
	}
	if status != http.StatusOK && status != http.StatusCreated {
		reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog batch returned HTTP %d", status))
		return 0, len(group), false, false, fmt.Errorf("syncer: ClubLog batch rejected (HTTP %d): %s", status, reason)
	}

	var batchResp struct {
		TestMode bool `json:"test_mode"`
		Results  []struct {
			Status   string          `json:"status"`
			QSOID    json.RawMessage `json:"qsoid"`
			TestMode bool            `json:"test_mode"`
			Message  string          `json:"message"`
			Reason   string          `json:"reason"`
			Error    string          `json:"error"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &batchResp); err != nil {
		return 0, len(group), false, false, fmt.Errorf("syncer: parse ClubLog batch response: %w", err)
	}
	if len(batchResp.Results) == 0 {
		return 0, len(group), false, false, errors.New("syncer: ClubLog batch returned empty results")
	}

	for i, q := range group {
		if i >= len(batchResp.Results) {
			errCount++
			continue
		}
		res := batchResp.Results[i]
		if strings.Contains(strings.ToLower(res.Message), "dropped") {
			errCount++
			s.logger.WarnContext(ctx, "ClubLog batch dropped QSO",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"status", res.Status,
				"message", strings.TrimSpace(res.Message),
			)
			continue
		}
		if batchResp.TestMode || res.TestMode {
			s.logger.InfoContext(ctx, "ClubLog batch accepted QSO in test mode; not marking uploaded",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"status", res.Status,
				"message", strings.TrimSpace(res.Message),
			)
			continue
		}
		if !isClubLogAcceptedStatus(res.Status) {
			errCount++
			reason := strings.TrimSpace(res.Reason)
			if reason == "" {
				reason = strings.TrimSpace(res.Error)
			}
			if reason == "" {
				reason = strings.TrimSpace(res.Message)
			}
			s.logger.WarnContext(ctx, "ClubLog batch rejected QSO",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"status", res.Status,
				"reason", reason,
			)
			continue
		}
		if err := s.markClubLogQSOUploaded(ctx, logbookID, q.ID, parseJSONID(res.QSOID), now); err != nil {
			return uploaded, errCount, false, false, fmt.Errorf("syncer: mark ClubLog batch QSO uploaded: %w", err)
		}
		uploaded++
	}
	return uploaded, errCount, false, false, nil
}

type clubLogUploadRecord struct {
	Index    *int            `json:"index"`
	Result   string          `json:"result"`
	Status   string          `json:"status"`
	QSOID    json.RawMessage `json:"qsoid"`
	DXCall   string          `json:"dxcall"`
	Call     string          `json:"call"`
	Datetime string          `json:"datetime"`
	Band     string          `json:"band"`
	Mode     string          `json:"mode"`
	Reason   string          `json:"reason"`
}

func (s *Service) uploadClubLogFile(
	ctx context.Context,
	logbookID, token, operatorCall, acctID, callsign string,
	group []model.QSO,
	now time.Time,
) (uploaded int, errCount int, authFail bool, rateLimited bool, err error) {
	var payload bytes.Buffer
	mw := multipart.NewWriter(&payload)
	part, partErr := mw.CreateFormFile("file", "signalbook.adi")
	if partErr != nil {
		return 0, len(group), false, false, fmt.Errorf("syncer: create ClubLog ADIF form part: %w", partErr)
	}
	if _, writeErr := io.WriteString(part, s.formatQSOsAsADIF(group, nil, nil)); writeErr != nil {
		return 0, len(group), false, false, fmt.Errorf("syncer: write ClubLog ADIF form part: %w", writeErr)
	}
	if closeErr := mw.Close(); closeErr != nil {
		return 0, len(group), false, false, fmt.Errorf("syncer: close ClubLog multipart payload: %w", closeErr)
	}

	callPath := clubLogCallPath(callsign)
	queueEndpoint := fmt.Sprintf("%s/logs/%s/uploads", clubLogAPIBase, callPath)
	status, body, _, rateLimited, reqErr := s.doClubLogRequest(
		ctx,
		http.MethodPost,
		queueEndpoint,
		token,
		operatorCall,
		acctID,
		mw.FormDataContentType(),
		payload.Bytes(),
	)
	if rateLimited {
		return 0, len(group), false, true, reqErr
	}
	if reqErr != nil {
		return 0, len(group), false, false, reqErr
	}
	if status == http.StatusUnauthorized {
		reason := extractProblemJSONReason(body, "ClubLog rejected token (HTTP 401)")
		s.disableProviderAccount(ctx, acctID, ProviderClubLog, reason)
		return 0, len(group), true, false, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
	}
	if status == http.StatusForbidden {
		reason := extractProblemJSONReason(body, "ClubLog callsign not on account (HTTP 403)")
		return 0, len(group), false, false, fmt.Errorf("%w: %w: %s", ErrPermanentRejection, errClubLogForbidden, reason)
	}
	if status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog file upload returned HTTP %d", status))
		return 0, len(group), false, false, fmt.Errorf("%w: ClubLog file upload rejected (HTTP %d): %s", ErrPermanentRejection, status, reason)
	}
	if status != http.StatusAccepted && status != http.StatusOK {
		reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog file upload returned HTTP %d", status))
		return 0, len(group), false, false, fmt.Errorf("syncer: ClubLog file upload rejected (HTTP %d): %s", status, reason)
	}

	var queueResp struct {
		UploadID json.RawMessage `json:"upload_id"`
		Status   string          `json:"status"`
	}
	if err := json.Unmarshal(body, &queueResp); err != nil {
		return 0, len(group), false, false, fmt.Errorf("syncer: parse ClubLog queue response: %w", err)
	}
	uploadID := parseJSONID(queueResp.UploadID)
	if uploadID == "" {
		return 0, len(group), false, false, errors.New("syncer: ClubLog upload queue response missing upload_id")
	}

	type uploadStatusPage struct {
		Status     string                `json:"status"`
		QSOs       []clubLogUploadRecord `json:"qsos"`
		Records    []clubLogUploadRecord `json:"records"`
		Results    []clubLogUploadRecord `json:"results"`
		Items      []clubLogUploadRecord `json:"items"`
		NextCursor json.RawMessage       `json:"next_cursor"`
		Error      string                `json:"error"`
	}

	pollBase := fmt.Sprintf("%s/logs/%s/uploads/%s", clubLogAPIBase, callPath, url.PathEscape(uploadID))
	deadline := time.Now().Add(clubLogPollTimeout)
	var firstPage uploadStatusPage

	for {
		if time.Now().After(deadline) {
			return 0, len(group), false, false, fmt.Errorf("syncer: ClubLog upload %s timed out waiting for completion", uploadID)
		}
		timer := time.NewTimer(clubLogPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return 0, len(group), false, false, ctx.Err()
		case <-timer.C:
		}

		pollStatus, pollBody, _, rl, pollErr := s.doClubLogRequest(
			ctx,
			http.MethodGet,
			pollBase+"?limit=500",
			token,
			operatorCall,
			acctID,
			"",
			nil,
		)
		if rl {
			return 0, len(group), false, true, pollErr
		}
		if pollErr != nil {
			return 0, len(group), false, false, pollErr
		}
		if pollStatus == http.StatusUnauthorized {
			reason := extractProblemJSONReason(pollBody, "ClubLog rejected token (HTTP 401)")
			s.disableProviderAccount(ctx, acctID, ProviderClubLog, reason)
			return 0, len(group), true, false, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
		}
		if pollStatus == http.StatusForbidden {
			reason := extractProblemJSONReason(pollBody, "ClubLog callsign not on account (HTTP 403)")
			return 0, len(group), false, false, fmt.Errorf("%w: %w: %s", ErrPermanentRejection, errClubLogForbidden, reason)
		}
		if pollStatus == http.StatusNotFound || pollStatus == http.StatusConflict || pollStatus == http.StatusUnprocessableEntity {
			reason := extractProblemJSONReason(pollBody, fmt.Sprintf("ClubLog upload poll returned HTTP %d", pollStatus))
			return 0, len(group), false, false, fmt.Errorf("%w: ClubLog upload poll failed (HTTP %d): %s", ErrPermanentRejection, pollStatus, reason)
		}
		if pollStatus != http.StatusOK {
			reason := extractProblemJSONReason(pollBody, fmt.Sprintf("ClubLog upload poll returned HTTP %d", pollStatus))
			return 0, len(group), false, false, fmt.Errorf("syncer: ClubLog upload poll failed (HTTP %d): %s", pollStatus, reason)
		}

		var page uploadStatusPage
		if err := json.Unmarshal(pollBody, &page); err != nil {
			return 0, len(group), false, false, fmt.Errorf("syncer: parse ClubLog upload status: %w", err)
		}
		st := strings.ToLower(strings.TrimSpace(page.Status))
		if st == "finished" {
			firstPage = page
			break
		}
		if st == "failed" || st == "error" {
			reason := strings.TrimSpace(page.Error)
			if reason == "" {
				reason = "upload status=" + page.Status
			}
			return 0, len(group), false, false, fmt.Errorf("syncer: ClubLog upload %s failed: %s", uploadID, reason)
		}
	}

	collectRecords := func(p uploadStatusPage) []clubLogUploadRecord {
		if len(p.QSOs) > 0 {
			return p.QSOs
		}
		if len(p.Records) > 0 {
			return p.Records
		}
		if len(p.Results) > 0 {
			return p.Results
		}
		return p.Items
	}

	allRecords := append([]clubLogUploadRecord(nil), collectRecords(firstPage)...)
	cursor := parseJSONID(firstPage.NextCursor)
	for cursor != "" {
		if err := ctx.Err(); err != nil {
			return 0, len(group), false, false, err
		}
		pageURL := fmt.Sprintf("%s?limit=500&cursor=%s", pollBase, url.QueryEscape(cursor))
		pStatus, pBody, _, rl, pErr := s.doClubLogRequest(
			ctx,
			http.MethodGet,
			pageURL,
			token,
			operatorCall,
			acctID,
			"",
			nil,
		)
		if rl {
			return 0, len(group), false, true, pErr
		}
		if pErr != nil {
			return 0, len(group), false, false, pErr
		}
		if pStatus == http.StatusUnauthorized {
			reason := extractProblemJSONReason(pBody, "ClubLog rejected token (HTTP 401)")
			s.disableProviderAccount(ctx, acctID, ProviderClubLog, reason)
			return 0, len(group), true, false, fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
		}
		if pStatus == http.StatusForbidden {
			reason := extractProblemJSONReason(pBody, "ClubLog callsign not on account (HTTP 403)")
			return 0, len(group), false, false, fmt.Errorf("%w: %w: %s", ErrPermanentRejection, errClubLogForbidden, reason)
		}
		if pStatus == http.StatusNotFound || pStatus == http.StatusConflict || pStatus == http.StatusUnprocessableEntity {
			reason := extractProblemJSONReason(pBody, fmt.Sprintf("ClubLog upload page returned HTTP %d", pStatus))
			return 0, len(group), false, false, fmt.Errorf("%w: ClubLog upload pagination failed (HTTP %d): %s", ErrPermanentRejection, pStatus, reason)
		}
		if pStatus != http.StatusOK {
			reason := extractProblemJSONReason(pBody, fmt.Sprintf("ClubLog upload page returned HTTP %d", pStatus))
			return 0, len(group), false, false, fmt.Errorf("syncer: ClubLog upload pagination failed (HTTP %d): %s", pStatus, reason)
		}
		var page uploadStatusPage
		if err := json.Unmarshal(pBody, &page); err != nil {
			return 0, len(group), false, false, fmt.Errorf("syncer: parse ClubLog upload page: %w", err)
		}
		allRecords = append(allRecords, collectRecords(page)...)
		nextCursor := parseJSONID(page.NextCursor)
		if nextCursor == cursor {
			break
		}
		cursor = nextCursor
	}

	matchedIdx := make([]bool, len(group))
	for i, rec := range allRecords {
		recStatus := strings.TrimSpace(rec.Result)
		if recStatus == "" {
			recStatus = strings.TrimSpace(rec.Status)
		}
		if !isClubLogAcceptedStatus(recStatus) {
			errCount++
			continue
		}
		idx := matchClubLogUploadRecord(group, matchedIdx, i, rec)
		if idx < 0 {
			continue
		}
		matchedIdx[idx] = true
		if err := s.markClubLogQSOUploaded(ctx, logbookID, group[idx].ID, parseJSONID(rec.QSOID), now); err != nil {
			return uploaded, errCount, false, false, fmt.Errorf("syncer: mark ClubLog file QSO uploaded: %w", err)
		}
		uploaded++
	}
	return uploaded, errCount, false, false, nil
}

func matchClubLogUploadRecord(group []model.QSO, matched []bool, pos int, rec clubLogUploadRecord) int {
	recCall := callsign.ParseCallsign(rec.DXCall).Normalized
	if recCall == "" {
		recCall = callsign.ParseCallsign(rec.Call).Normalized
	}

	if rec.Index != nil && *rec.Index >= 0 && *rec.Index < len(group) && !matched[*rec.Index] {
		return *rec.Index
	}
	if pos >= 0 && pos < len(group) && !matched[pos] {
		if recCall == "" || callsign.ParseCallsign(group[pos].Call).Normalized == recCall {
			return pos
		}
	}
	if recCall == "" {
		return -1
	}

	recBand := normalizeClubLogBand(rec.Band)
	recTime, hasTime := parseClubLogTimestamp(rec.Datetime)
	for idx, q := range group {
		if matched[idx] {
			continue
		}
		if callsign.ParseCallsign(q.Call).Normalized != recCall {
			continue
		}
		if recBand != "" && adif.NormalizeBand(q.Band) != recBand {
			continue
		}
		if hasTime {
			diff := q.QSOStart.UTC().Sub(recTime)
			if diff < 0 {
				diff = -diff
			}
			if diff > dedupeWindow {
				continue
			}
		}
		return idx
	}
	return -1
}

func (s *Service) uploadClubLog(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderClubLog, Direction: "upload"}

	link, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderClubLog)
	if err != nil {
		return report, err
	}
	operatorCall := strings.ToUpper(strings.TrimSpace(acct.Username))
	token := strings.TrimSpace(acct.Secret)
	if token == "" || operatorCall == "" || strings.Contains(operatorCall, "@") {
		return report, ErrNoCredentials
	}
	if !strings.HasPrefix(token, "cl_") {
		return report, fmt.Errorf("%w: ClubLog v1 API token must start with cl_", ErrAccountDisabled)
	}

	var qsos []model.QSO
	if err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND clublog_upload_status IN ?", logbookID, []string{"", adif.QSLSentNo, adif.QSLSentQueued}).
		Order("qso_start ASC, id ASC").
		Find(&qsos).Error; err != nil {
		return report, fmt.Errorf("syncer: query pending ClubLog QSOs: %w", err)
	}
	if len(qsos) == 0 {
		report.Message = "no pending QSOs for ClubLog"
		return report, nil
	}

	callOrder := make([]string, 0)
	byCall := make(map[string][]model.QSO)
	for _, q := range qsos {
		callsign := strings.ToUpper(strings.TrimSpace(q.StationCallsign))
		if callsign == "" {
			report.Skipped++
			continue
		}
		if _, seen := byCall[callsign]; !seen {
			callOrder = append(callOrder, callsign)
		}
		byCall[callsign] = append(byCall[callsign], q)
	}

	now := time.Now().UTC()
	for _, callsign := range callOrder {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		group := byCall[callsign]
		switch {
		case len(group) == 1:
			uploaded, authFail, rateLimited, upErr := s.uploadClubLogSingleQSO(ctx, logbookID, token, operatorCall, acct.ID, group[0], now)
			if errors.Is(upErr, errClubLogForbidden) {
				report.Errors++
				report.Message = upErr.Error()
				s.disableLogbookProviderLink(ctx, link.ID, "", report.Message)
				return report, upErr
			}
			if authFail || rateLimited || errors.Is(upErr, ErrPermanentRejection) {
				report.Errors++
				report.Message = upErr.Error()
				s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, false, nil)
				return report, upErr
			}
			if upErr != nil {
				report.Errors++
				s.logger.WarnContext(ctx, "ClubLog single QSO upload failed",
					"logbook_id", logbookID,
					"qso_id", group[0].ID,
					"error", upErr,
				)
				continue
			}
			if uploaded {
				report.Uploaded++
			}

		case len(group) <= clubLogBatchMax:
			uploaded, errCount, authFail, rateLimited, upErr := s.uploadClubLogBatch(ctx, logbookID, token, operatorCall, acct.ID, group, now)
			report.Uploaded += uploaded
			report.Errors += errCount
			if errors.Is(upErr, errClubLogForbidden) {
				report.Message = upErr.Error()
				s.disableLogbookProviderLink(ctx, link.ID, "", report.Message)
				return report, upErr
			}
			if authFail || rateLimited || errors.Is(upErr, ErrPermanentRejection) {
				report.Message = upErr.Error()
				s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, false, nil)
				return report, upErr
			}
			if upErr != nil {
				s.logger.WarnContext(ctx, "ClubLog batch upload failed",
					"logbook_id", logbookID,
					"callsign", callsign,
					"batch_size", len(group),
					"error", upErr,
				)
			}

		default:
			uploaded, errCount, authFail, rateLimited, upErr := s.uploadClubLogFile(ctx, logbookID, token, operatorCall, acct.ID, callsign, group, now)
			report.Uploaded += uploaded
			report.Errors += errCount
			if errors.Is(upErr, errClubLogForbidden) {
				report.Message = upErr.Error()
				s.disableLogbookProviderLink(ctx, link.ID, "", report.Message)
				return report, upErr
			}
			if authFail || rateLimited || errors.Is(upErr, ErrPermanentRejection) {
				report.Message = upErr.Error()
				s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, false, nil)
				return report, upErr
			}
			if upErr != nil {
				s.logger.WarnContext(ctx, "ClubLog file upload failed",
					"logbook_id", logbookID,
					"callsign", callsign,
					"count", len(group),
					"error", upErr,
				)
			}
		}
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to ClubLog (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
	s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, report.Errors == 0, &now)
	s.logger.InfoContext(ctx, "completed ClubLog upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"skipped", report.Skipped,
		"errors", report.Errors,
	)
	return report, nil
}

func (s *Service) downloadClubLog(ctx context.Context, logbookID string, fullReconcile bool) (SyncReport, error) {
	report := SyncReport{Provider: ProviderClubLog, Direction: "download"}

	link, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderClubLog)
	if err != nil {
		return report, err
	}
	operatorCall := strings.ToUpper(strings.TrimSpace(acct.Username))
	token := strings.TrimSpace(acct.Secret)
	if token == "" || operatorCall == "" || strings.Contains(operatorCall, "@") {
		return report, ErrNoCredentials
	}
	if !strings.HasPrefix(token, "cl_") {
		return report, fmt.Errorf("%w: ClubLog v1 API token must start with cl_", ErrAccountDisabled)
	}

	var callsigns []string
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Distinct("station_callsign").
		Where("logbook_id = ? AND station_callsign <> ''", logbookID).
		Pluck("station_callsign", &callsigns).Error; err != nil {
		return report, fmt.Errorf("syncer: query logbook station callsigns for ClubLog: %w", err)
	}
	if len(callsigns) == 0 {
		var lb model.Logbook
		if err := s.db.WithContext(ctx).Select("callsign").Where("id = ?", logbookID).First(&lb).Error; err == nil && strings.TrimSpace(lb.Callsign) != "" {
			callsigns = []string{strings.ToUpper(strings.TrimSpace(lb.Callsign))}
		} else {
			callsigns = []string{operatorCall}
		}
	}

	since := ""
	if !fullReconcile && link.LastDownloadAt != nil && !link.LastDownloadAt.IsZero() {
		since = link.LastDownloadAt.UTC().Format(time.RFC3339)
	}

	now := time.Now().UTC()
	for _, rawCall := range callsigns {
		callsign := strings.ToUpper(strings.TrimSpace(rawCall))
		if callsign == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return report, err
		}

		if err := s.downloadClubLogMatches(ctx, logbookID, token, operatorCall, acct.ID, callsign, since, now, &report); err != nil {
			if errors.Is(err, errClubLogForbidden) {
				s.disableLogbookProviderLink(ctx, link.ID, "download", err.Error())
			} else {
				s.updateLinkSyncState(ctx, link.ID, "download", err.Error(), false, nil)
			}
			return report, err
		}
		if err := s.downloadClubLogLoTWState(ctx, logbookID, token, operatorCall, acct.ID, callsign, since, now, &report); err != nil {
			if errors.Is(err, errClubLogForbidden) {
				s.disableLogbookProviderLink(ctx, link.ID, "", err.Error())
			} else {
				s.updateLinkSyncState(ctx, link.ID, "download", err.Error(), false, nil)
			}
			return report, err
		}
		if fullReconcile {
			if err := s.downloadClubLogQSOs(ctx, logbookID, token, operatorCall, acct.ID, callsign, now, &report); err != nil {
				if errors.Is(err, errClubLogForbidden) {
					s.disableLogbookProviderLink(ctx, link.ID, "", err.Error())
				} else {
					s.updateLinkSyncState(ctx, link.ID, "download", err.Error(), false, nil)
				}
				return report, err
			}
		}
	}

	report.Message = fmt.Sprintf("ClubLog download: %d confirmed, %d marked uploaded (%d unmatched)", report.Confirmed, report.Reconciled, report.Skipped)
	s.updateLinkSyncState(ctx, link.ID, "download", report.Message, true, &now)
	s.logger.InfoContext(ctx, "completed ClubLog confirmation download",
		"logbook_id", logbookID,
		"confirmed", report.Confirmed,
		"reconciled", report.Reconciled,
		"skipped", report.Skipped,
		"errors", report.Errors,
	)
	return report, nil
}

func (s *Service) downloadClubLogMatches(
	ctx context.Context,
	logbookID, token, operatorCall, acctID, callsign, since string,
	now time.Time,
	report *SyncReport,
) error {
	baseURL := fmt.Sprintf("%s/logs/%s/matches", clubLogAPIBase, clubLogCallPath(callsign))
	cursor := ""

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		params := url.Values{"limit": {"500"}}
		if since != "" {
			params.Set("since", since)
		}
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		status, body, _, rateLimited, err := s.doClubLogRequest(
			ctx,
			http.MethodGet,
			baseURL+"?"+params.Encode(),
			token,
			operatorCall,
			acctID,
			"",
			nil,
		)
		if rateLimited {
			return err
		}
		if err != nil {
			return fmt.Errorf("syncer: fetch ClubLog matches: %w", err)
		}
		if status == http.StatusUnauthorized {
			reason := extractProblemJSONReason(body, "ClubLog rejected token (HTTP 401)")
			s.disableProviderAccount(ctx, acctID, ProviderClubLog, reason)
			return fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
		}
		if status == http.StatusForbidden {
			reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog callsign %s not on account (HTTP 403)", callsign))
			return fmt.Errorf("%w: %w: %s", ErrPermanentRejection, errClubLogForbidden, reason)
		}
		if status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
			reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog matches returned HTTP %d", status))
			return fmt.Errorf("%w: ClubLog matches failed (HTTP %d): %s", ErrPermanentRejection, status, reason)
		}
		if status != http.StatusOK {
			reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog matches returned HTTP %d", status))
			return fmt.Errorf("syncer: ClubLog matches failed (HTTP %d): %s", status, reason)
		}

		type matchItem struct {
			QSOID     json.RawMessage `json:"qsoid"`
			DXCall    string          `json:"dxcall"`
			Call      string          `json:"call"`
			Datetime  string          `json:"datetime"`
			Time      string          `json:"time"`
			Band      json.RawMessage `json:"band"`
			Mode      string          `json:"mode"`
			Submode   string          `json:"submode"`
			MatchedAt string          `json:"matched_at"`
		}
		var page struct {
			Matches    []matchItem     `json:"matches"`
			QSOs       []matchItem     `json:"qsos"`
			Rows       []matchItem     `json:"rows"`
			Items      []matchItem     `json:"items"`
			Data       []matchItem     `json:"data"`
			NextCursor json.RawMessage `json:"next_cursor"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return fmt.Errorf("syncer: parse ClubLog matches response: %w", err)
		}

		items := page.Matches
		if len(items) == 0 {
			items = page.QSOs
		}
		if len(items) == 0 {
			items = page.Rows
		}
		if len(items) == 0 {
			items = page.Items
		}
		if len(items) == 0 {
			items = page.Data
		}
		if len(items) == 0 && len(bytes.TrimSpace(body)) > 2 {
			keys := jsonTopLevelKeys(body)
			s.logger.DebugContext(ctx, "ClubLog matches page decoded zero items",
				"logbook_id", logbookID,
				"callsign", callsign,
				"keys", keys,
			)
		}

		for _, item := range items {
			dxCall := strings.TrimSpace(item.DXCall)
			if dxCall == "" {
				dxCall = strings.TrimSpace(item.Call)
			}
			rawTime := strings.TrimSpace(item.Datetime)
			if rawTime == "" {
				rawTime = strings.TrimSpace(item.Time)
			}
			qsoTime, ok := parseClubLogTimestamp(rawTime)
			if dxCall == "" || !ok {
				report.Skipped++
				continue
			}

			qsoDate, timeOn := adif.FormatDateTime(qsoTime)
			fields := map[string]string{
				"CALL":             dxCall,
				"STATION_CALLSIGN": callsign,
				"BAND":             normalizeClubLogBand(parseJSONID(item.Band)),
				"MODE":             strings.ToUpper(strings.TrimSpace(item.Mode)),
				"SUBMODE":          strings.ToUpper(strings.TrimSpace(item.Submode)),
				"QSO_DATE":         qsoDate,
				"TIME_ON":          timeOn,
			}
			if matchedAt, hasMatchDate := parseClubLogTimestamp(item.MatchedAt); hasMatchDate {
				fields["QSLRDATE"] = matchedAt.UTC().Format("20060102")
			}

			confirmed, reconciled, matchErr := s.reconcileRemoteQSO(ctx, logbookID, adif.Record{Fields: fields}, reconcileSpec{
				sentStatusCol: "clublog_upload_status",
				sentDateCol:   "clublog_upload_date",
				rcvdStatusCol: "clublog_qsl_rcvd",
				rcvdDateCol:   "clublog_qsl_rcvd_date",
				extIDCol:      "clublog_qso_id",
				extIDVal:      parseJSONID(item.QSOID),
				isConfirmed:   true,
			}, now)
			if matchErr != nil {
				return matchErr
			}
			if confirmed {
				report.Confirmed++
			}
			if reconciled {
				report.Reconciled++
			}
			if !confirmed && !reconciled {
				report.Skipped++
			}
		}

		nextCursor := parseJSONID(page.NextCursor)
		if nextCursor == "" || nextCursor == cursor {
			break
		}
		cursor = nextCursor
	}
	return nil
}

func (s *Service) downloadClubLogLoTWState(
	ctx context.Context,
	logbookID, token, operatorCall, acctID, callsign, since string,
	now time.Time,
	report *SyncReport,
) error {
	baseURL := fmt.Sprintf("%s/logs/%s/lotw-state", clubLogAPIBase, clubLogCallPath(callsign))
	cursor := ""

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		params := url.Values{"limit": {"500"}}
		if since != "" {
			params.Set("since", since)
		}
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		status, body, _, rateLimited, err := s.doClubLogRequest(
			ctx,
			http.MethodGet,
			baseURL+"?"+params.Encode(),
			token,
			operatorCall,
			acctID,
			"",
			nil,
		)
		if rateLimited {
			return err
		}
		if err != nil {
			return fmt.Errorf("syncer: fetch ClubLog LoTW state: %w", err)
		}
		if status == http.StatusUnauthorized {
			reason := extractProblemJSONReason(body, "ClubLog rejected token (HTTP 401)")
			s.disableProviderAccount(ctx, acctID, ProviderClubLog, reason)
			return fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
		}
		if status == http.StatusForbidden {
			reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog callsign %s not on account (HTTP 403)", callsign))
			return fmt.Errorf("%w: %w: %s", ErrPermanentRejection, errClubLogForbidden, reason)
		}
		if status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
			reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog lotw-state returned HTTP %d", status))
			return fmt.Errorf("%w: ClubLog lotw-state failed (HTTP %d): %s", ErrPermanentRejection, status, reason)
		}
		if status != http.StatusOK {
			reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog lotw-state returned HTTP %d", status))
			return fmt.Errorf("syncer: ClubLog lotw-state failed (HTTP %d): %s", status, reason)
		}

		type lotwItem struct {
			QSOID     json.RawMessage `json:"qsoid"`
			LoTW      string          `json:"lotw"`
			State     string          `json:"state"`
			LoTWState string          `json:"lotw_state"`
			DXCall    string          `json:"dxcall"`
			Call      string          `json:"call"`
			Datetime  string          `json:"datetime"`
			Time      string          `json:"time"`
			Band      json.RawMessage `json:"band"`
			Mode      string          `json:"mode"`
			Submode   string          `json:"submode"`
		}
		var page struct {
			QSOs       []lotwItem      `json:"qsos"`
			Rows       []lotwItem      `json:"rows"`
			Matches    []lotwItem      `json:"matches"`
			Items      []lotwItem      `json:"items"`
			Data       []lotwItem      `json:"data"`
			NextCursor json.RawMessage `json:"next_cursor"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return fmt.Errorf("syncer: parse ClubLog lotw-state response: %w", err)
		}

		items := page.QSOs
		if len(items) == 0 {
			items = page.Rows
		}
		if len(items) == 0 {
			items = page.Matches
		}
		if len(items) == 0 {
			items = page.Items
		}
		if len(items) == 0 {
			items = page.Data
		}
		if len(items) == 0 && len(bytes.TrimSpace(body)) > 2 {
			keys := jsonTopLevelKeys(body)
			s.logger.DebugContext(ctx, "ClubLog lotw-state page decoded zero items",
				"logbook_id", logbookID,
				"callsign", callsign,
				"keys", keys,
			)
		}

		for _, item := range items {
			st := strings.ToUpper(strings.TrimSpace(item.LoTW))
			if st == "" {
				st = strings.ToUpper(strings.TrimSpace(item.State))
			}
			if st == "" {
				st = strings.ToUpper(strings.TrimSpace(item.LoTWState))
			}
			// ClubLog LoTW state: S = uploaded, C = matched, G = verified match.
			if st != "C" && st != "G" {
				continue
			}

			qsoID := parseJSONID(item.QSOID)
			if qsoID != "" {
				res := s.db.WithContext(ctx).
					Model(&model.QSO{}).
					Where("logbook_id = ? AND clublog_qso_id = ? AND lotw_qsl_rcvd <> ?", logbookID, qsoID, adif.QSLRcvdYes).
					Updates(map[string]any{
						"lotw_qsl_rcvd":      adif.QSLRcvdYes,
						"lotw_qsl_rcvd_date": &now,
						"updated_at":         now,
					})
				if res.Error != nil {
					return fmt.Errorf("syncer: update LoTW state from ClubLog qsoid: %w", res.Error)
				}
				if res.RowsAffected > 0 {
					report.Confirmed += int(res.RowsAffected)
					continue
				}
			}

			dxCall := strings.TrimSpace(item.DXCall)
			if dxCall == "" {
				dxCall = strings.TrimSpace(item.Call)
			}
			rawTime := strings.TrimSpace(item.Datetime)
			if rawTime == "" {
				rawTime = strings.TrimSpace(item.Time)
			}
			qsoTime, ok := parseClubLogTimestamp(rawTime)
			if dxCall == "" || !ok {
				continue
			}
			qsoDate, timeOn := adif.FormatDateTime(qsoTime)
			fields := map[string]string{
				"CALL":             dxCall,
				"STATION_CALLSIGN": callsign,
				"BAND":             normalizeClubLogBand(parseJSONID(item.Band)),
				"MODE":             strings.ToUpper(strings.TrimSpace(item.Mode)),
				"SUBMODE":          strings.ToUpper(strings.TrimSpace(item.Submode)),
				"QSO_DATE":         qsoDate,
				"TIME_ON":          timeOn,
			}
			confirmed, _, matchErr := s.reconcileRemoteQSO(ctx, logbookID, adif.Record{Fields: fields}, reconcileSpec{
				rcvdStatusCol: "lotw_qsl_rcvd",
				rcvdDateCol:   "lotw_qsl_rcvd_date",
				extIDCol:      "clublog_qso_id",
				extIDVal:      qsoID,
				isConfirmed:   true,
			}, now)
			if matchErr != nil {
				return matchErr
			}
			if confirmed {
				report.Confirmed++
			}
		}

		nextCursor := parseJSONID(page.NextCursor)
		if nextCursor == "" || nextCursor == cursor {
			break
		}
		cursor = nextCursor
	}
	return nil
}

func (s *Service) downloadClubLogQSOs(
	ctx context.Context,
	logbookID, token, operatorCall, acctID, callsign string,
	now time.Time,
	report *SyncReport,
) error {
	baseURL := fmt.Sprintf("%s/logs/%s/qsos", clubLogAPIBase, clubLogCallPath(callsign))
	cursor := ""

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		params := url.Values{"limit": {"500"}}
		if cursor != "" {
			params.Set("cursor", cursor)
		}

		status, body, _, rateLimited, err := s.doClubLogRequest(
			ctx,
			http.MethodGet,
			baseURL+"?"+params.Encode(),
			token,
			operatorCall,
			acctID,
			"",
			nil,
		)
		if rateLimited {
			return err
		}
		if err != nil {
			return fmt.Errorf("syncer: fetch ClubLog QSOs: %w", err)
		}
		if status == http.StatusUnauthorized {
			reason := extractProblemJSONReason(body, "ClubLog rejected token (HTTP 401)")
			s.disableProviderAccount(ctx, acctID, ProviderClubLog, reason)
			return fmt.Errorf("%w: %s", ErrAccountDisabled, reason)
		}
		if status == http.StatusForbidden {
			reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog callsign %s not on account (HTTP 403)", callsign))
			return fmt.Errorf("%w: %w: %s", ErrPermanentRejection, errClubLogForbidden, reason)
		}
		if status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
			reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog QSOs returned HTTP %d", status))
			return fmt.Errorf("%w: ClubLog QSOs failed (HTTP %d): %s", ErrPermanentRejection, status, reason)
		}
		if status != http.StatusOK {
			reason := extractProblemJSONReason(body, fmt.Sprintf("ClubLog QSOs returned HTTP %d", status))
			return fmt.Errorf("syncer: ClubLog QSOs failed (HTTP %d): %s", status, reason)
		}

		type qsoItem struct {
			QSOID    json.RawMessage `json:"qsoid"`
			DXCall   string          `json:"dxcall"`
			Call     string          `json:"call"`
			Time     string          `json:"time"`
			Datetime string          `json:"datetime"`
			Band     string          `json:"band"`
			Mode     string          `json:"mode"`
			Submode  string          `json:"submode"`
		}
		var page struct {
			QSOs       []qsoItem       `json:"qsos"`
			Items      []qsoItem       `json:"items"`
			Data       []qsoItem       `json:"data"`
			NextCursor json.RawMessage `json:"next_cursor"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return fmt.Errorf("syncer: parse ClubLog QSOs response: %w", err)
		}

		items := page.QSOs
		if len(items) == 0 {
			items = page.Items
		}
		if len(items) == 0 {
			items = page.Data
		}

		for _, item := range items {
			dxCall := strings.TrimSpace(item.DXCall)
			if dxCall == "" {
				dxCall = strings.TrimSpace(item.Call)
			}
			rawTime := strings.TrimSpace(item.Time)
			if rawTime == "" {
				rawTime = strings.TrimSpace(item.Datetime)
			}
			qsoTime, ok := parseClubLogTimestamp(rawTime)
			if dxCall == "" || !ok {
				report.Skipped++
				continue
			}

			qsoDate, timeOn := adif.FormatDateTime(qsoTime)
			fields := map[string]string{
				"CALL":             dxCall,
				"STATION_CALLSIGN": callsign,
				"BAND":             normalizeClubLogBand(item.Band),
				"MODE":             strings.ToUpper(strings.TrimSpace(item.Mode)),
				"SUBMODE":          strings.ToUpper(strings.TrimSpace(item.Submode)),
				"QSO_DATE":         qsoDate,
				"TIME_ON":          timeOn,
			}

			_, reconciled, matchErr := s.reconcileRemoteQSO(ctx, logbookID, adif.Record{Fields: fields}, reconcileSpec{
				sentStatusCol: "clublog_upload_status",
				sentDateCol:   "clublog_upload_date",
				extIDCol:      "clublog_qso_id",
				extIDVal:      parseJSONID(item.QSOID),
				isConfirmed:   false,
			}, now)
			if matchErr != nil {
				return matchErr
			}
			if reconciled {
				report.Reconciled++
			} else {
				report.Skipped++
			}
		}

		nextCursor := parseJSONID(page.NextCursor)
		if nextCursor == "" || nextCursor == cursor {
			break
		}
		cursor = nextCursor
	}
	return nil
}

func parseClubLogTimestamp(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func normalizeClubLogBand(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if b := adif.NormalizeBand(s); b != "" {
		return b
	}
	switch s {
	case "70", "23", "13":
		return adif.NormalizeBand(s + "cm")
	default:
		if _, err := strconv.Atoi(s); err == nil {
			return adif.NormalizeBand(s + "m")
		}
	}
	return ""
}

// --- eQSL.cc ---

type eqslUploadResult struct {
	added     int
	total     int
	hasResult bool
	errors    []string
	warnings  []string
	cautions  []string
}

func stripHTMLToLines(raw string) []string {
	cleaned := strings.ReplaceAll(raw, "<br>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "<BR>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "<br/>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "<br />", "\n")
	cleaned = strings.ReplaceAll(cleaned, "</p>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "</div>", "\n")
	cleaned = reHTMLTag.ReplaceAllString(cleaned, " ")
	cleaned = html.UnescapeString(cleaned)

	rawLines := strings.Split(cleaned, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		trimmed := strings.TrimSpace(strings.Join(strings.Fields(l), " "))
		if trimmed != "" {
			lines = append(lines, trimmed)
		}
	}
	return lines
}

func parseEQSLUploadResponse(body string) eqslUploadResult {
	var res eqslUploadResult
	for _, line := range stripHTMLToLines(body) {
		lower := strings.ToLower(line)
		switch {
		case strings.HasPrefix(lower, "error:") || strings.Contains(lower, " error:"):
			res.errors = append(res.errors, line)
		case strings.HasPrefix(lower, "caution:") || strings.Contains(lower, " caution:"):
			res.cautions = append(res.cautions, line)
		case strings.HasPrefix(lower, "warning:") || strings.Contains(lower, " warning:"):
			res.warnings = append(res.warnings, line)
		}
		if m := reEQSLResult.FindStringSubmatch(line); len(m) == 3 {
			if added, err := strconv.Atoi(m[1]); err == nil {
				if total, err2 := strconv.Atoi(m[2]); err2 == nil {
					res.added = added
					res.total = total
					res.hasResult = true
				}
			}
		}
	}
	return res
}

func isEQSLRateLimited(body string) (string, bool) {
	lower := strings.ToLower(body)
	if strings.Contains(lower, "processor overload") {
		return "eQSL processor overload; throttling requested", true
	}
	if strings.Contains(lower, "throttling invoked") {
		return "eQSL throttling invoked", true
	}
	return "", false
}

func eqslExplicitError(body string) (string, bool) {
	for _, line := range stripHTMLToLines(body) {
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "error:") || strings.Contains(lower, " error:") {
			return line, true
		}
	}
	return "", false
}

var errEQSLDBUpdate = errors.New("syncer: mark eQSL QSOs uploaded")

func (s *Service) postEQSLBatch(
	ctx context.Context,
	logbookID, locID, username, password, qthNickname string,
	group []model.QSO,
	now time.Time,
) (added int, skipped int, notes []string, authFail bool, rateLimited bool, err error) {
	headerFields := map[string]string{
		"EQSL_USER": username,
		"EQSL_PSWD": password,
	}
	var recordFields map[string]string
	if nick := strings.TrimSpace(qthNickname); nick != "" {
		recordFields = map[string]string{"APP_EQSL_QTH_NICKNAME": nick}
	}

	adifPayload := s.formatQSOsAsADIF(group, headerFields, recordFields)

	var payload bytes.Buffer
	mw := multipart.NewWriter(&payload)
	part, partErr := mw.CreateFormFile("Filename", "signalbook.adi")
	if partErr != nil {
		return 0, 0, nil, false, false, fmt.Errorf("syncer: create eQSL ADIF form part: %w", partErr)
	}
	if _, writeErr := io.WriteString(part, adifPayload); writeErr != nil {
		return 0, 0, nil, false, false, fmt.Errorf("syncer: write eQSL ADIF form part: %w", writeErr)
	}
	if closeErr := mw.Close(); closeErr != nil {
		return 0, 0, nil, false, false, fmt.Errorf("syncer: close eQSL multipart payload: %w", closeErr)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, eqslImportEndpoint, &payload)
	if err != nil {
		return 0, 0, nil, false, false, fmt.Errorf("syncer: build eQSL upload request: %w", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		s.logger.WarnContext(ctx, "eQSL upload request failed",
			"logbook_id", logbookID,
			"station_location_id", locID,
			"error", err,
		)
		return 0, 0, nil, false, false, err
	}

	bodyStr := string(body)
	if authReason, isAuth := eqslAuthError(status, bodyStr); isAuth {
		return 0, 0, nil, true, false, fmt.Errorf("%w: %s", ErrAccountDisabled, authReason)
	}
	if rlReason, isRL := isEQSLRateLimited(bodyStr); isRL {
		return 0, 0, nil, false, true, fmt.Errorf("%w: %s", ErrRateLimited, rlReason)
	}

	parsed := parseEQSLUploadResponse(bodyStr)
	if len(parsed.warnings) > 0 {
		notes = append(notes, parsed.warnings...)
	}
	if len(parsed.cautions) > 0 {
		notes = append(notes, parsed.cautions...)
		s.logger.WarnContext(ctx, "eQSL upload returned cautions",
			"logbook_id", logbookID,
			"station_location_id", locID,
			"cautions", strings.Join(parsed.cautions, "; "),
		)
	}

	rejected := status != http.StatusOK ||
		len(parsed.errors) > 0 ||
		!parsed.hasResult
	if rejected {
		errNotes := parsed.errors
		if len(errNotes) == 0 {
			errNotes = []string{fmt.Sprintf("eQSL rejected upload (HTTP %d)", status)}
		}
		notes = append(notes, errNotes...)
		s.logger.WarnContext(ctx, "eQSL rejected ADIF upload",
			"logbook_id", logbookID,
			"station_location_id", locID,
			"status", status,
			"added", parsed.added,
			"total", parsed.total,
		)
		return 0, 0, notes, false, false, fmt.Errorf("%w: %s", ErrEQSLRejected, strings.Join(errNotes, "; "))
	}

	ids := make([]string, 0, len(group))
	for _, q := range group {
		ids = append(ids, q.ID)
	}
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id IN ? AND logbook_id = ?", ids, logbookID).
		Updates(map[string]any{
			"eqsl_qsl_sent":      adif.QSLSentYes,
			"eqsl_qsl_sent_date": &now,
			"updated_at":         now,
		}).Error; err != nil {
		return 0, 0, notes, false, false, fmt.Errorf("%w: %w", errEQSLDBUpdate, err)
	}
	if s := parsed.total - parsed.added; s > 0 {
		skipped = s
	}
	return parsed.added, skipped, notes, false, false, nil
}

func (s *Service) loadLogbookEQSLNicknames(ctx context.Context, logbookID string) (map[string]string, error) {
	type locNick struct {
		ID              string `gorm:"column:id"`
		EQSLQTHNickname string `gorm:"column:eqsl_qth_nickname"`
	}
	var rows []locNick
	if err := s.db.WithContext(ctx).
		Table("station_locations").
		Select("station_locations.id, station_locations.eqsl_qth_nickname").
		Joins("JOIN logbook_station_locations ON logbook_station_locations.station_location_id = station_locations.id").
		Where("logbook_station_locations.logbook_id = ? AND station_locations.eqsl_qth_nickname <> ''", logbookID).
		Order("station_locations.id ASC").
		Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("syncer: load station location eQSL nicknames: %w", err)
	}
	nicknames := make(map[string]string, len(rows))
	for _, r := range rows {
		if nick := strings.TrimSpace(r.EQSLQTHNickname); nick != "" {
			nicknames[r.ID] = nick
		}
	}
	return nicknames, nil
}

func (s *Service) uploadEQSL(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderEQSL, Direction: "upload"}

	link, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderEQSL)
	if err != nil {
		return report, err
	}
	username := strings.TrimSpace(acct.Username)
	password := acct.Secret
	if username == "" || password == "" {
		return report, ErrNoCredentials
	}

	locNicknames, err := s.loadLogbookEQSLNicknames(ctx, logbookID)
	if err != nil {
		return report, err
	}

	var qsos []model.QSO
	if err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND eqsl_qsl_sent IN ?", logbookID, []string{"", adif.QSLSentNo, adif.QSLSentQueued}).
		Order("qso_start ASC, id ASC").
		Find(&qsos).Error; err != nil {
		return report, fmt.Errorf("syncer: query pending eQSL QSOs: %w", err)
	}
	if len(qsos) == 0 {
		report.Message = "no pending QSOs for eQSL"
		return report, nil
	}

	nickOrder := make([]string, 0)
	byNick := make(map[string][]model.QSO)
	for _, q := range qsos {
		nick := strings.TrimSpace(q.EQSLQTHNickname)
		if nick == "" {
			nick = locNicknames[q.StationLocationID]
		}
		if _, seen := byNick[nick]; !seen {
			nickOrder = append(nickOrder, nick)
		}
		byNick[nick] = append(byNick[nick], q)
	}

	now := time.Now().UTC()
	var notes []string

	for _, nick := range nickOrder {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		group := byNick[nick]
		locID := ""
		if len(group) > 0 {
			locID = group[0].StationLocationID
		}
		added, skipped, batchNotes, authFail, rateLimited, batchErr := s.postEQSLBatch(
			ctx, logbookID, locID, username, password, nick, group, now,
		)
		if len(batchNotes) > 0 {
			notes = append(notes, batchNotes...)
		}
		if authFail {
			reason := batchErr.Error()
			s.disableProviderAccount(ctx, acct.ID, ProviderEQSL, reason)
			report.Errors += len(group)
			report.Message = reason
			s.updateLinkSyncState(ctx, link.ID, "upload", reason, false, nil)
			return report, batchErr
		}
		if rateLimited {
			reason := batchErr.Error()
			report.Errors += len(group)
			report.Message = reason
			s.updateLinkSyncState(ctx, link.ID, "upload", reason, false, nil)
			return report, batchErr
		}
		if batchErr != nil {
			if errors.Is(batchErr, errEQSLDBUpdate) {
				return report, batchErr
			}
			report.Errors += len(group)
			continue
		}

		report.Uploaded += added
		report.Skipped += skipped
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to eQSL (%d errors)", report.Uploaded, report.Errors)
	if len(notes) > 0 {
		report.Message += ": " + strings.Join(notes, "; ")
	}
	s.updateLinkSyncState(ctx, link.ID, "upload", report.Message, report.Errors == 0, &now)
	s.logger.InfoContext(ctx, "completed eQSL upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"errors", report.Errors,
	)
	if report.Errors > 0 && report.Uploaded == 0 {
		return report, fmt.Errorf("%w: %s", ErrEQSLRejected, report.Message)
	}
	return report, nil
}

func (s *Service) downloadEQSL(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderEQSL, Direction: "download"}

	link, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderEQSL)
	if err != nil {
		return report, err
	}
	username := strings.TrimSpace(acct.Username)
	password := acct.Secret
	if username == "" || password == "" {
		return report, ErrNoCredentials
	}

	locNicknames, err := s.loadLogbookEQSLNicknames(ctx, logbookID)
	if err != nil {
		return report, err
	}

	var qsoNicknames []string
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Distinct("eqsl_qth_nickname").
		Where("logbook_id = ? AND eqsl_qth_nickname <> ''", logbookID).
		Pluck("eqsl_qth_nickname", &qsoNicknames).Error; err != nil {
		return report, fmt.Errorf("syncer: query QSO eQSL nicknames: %w", err)
	}

	seenNick := make(map[string]struct{}, len(locNicknames)+len(qsoNicknames))
	nicknames := make([]string, 0, len(locNicknames)+len(qsoNicknames))
	addNick := func(raw string) {
		nick := strings.TrimSpace(raw)
		if nick == "" {
			return
		}
		if _, dup := seenNick[nick]; dup {
			return
		}
		seenNick[nick] = struct{}{}
		nicknames = append(nicknames, nick)
	}
	for _, nick := range locNicknames {
		addNick(nick)
	}
	for _, nick := range qsoNicknames {
		addNick(nick)
	}
	slices.Sort(nicknames)
	if len(nicknames) == 0 {
		nicknames = []string{""}
	}

	rcvdSince := ""
	if link.LastDownloadAt != nil && !link.LastDownloadAt.IsZero() {
		rcvdSince = link.LastDownloadAt.UTC().Format("200601021504")
	}

	now := time.Now().UTC()
	for _, nick := range nicknames {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		params := url.Values{
			"UserName":      {username},
			"Password":      {password},
			"ConfirmedOnly": {"1"},
		}
		if rcvdSince != "" {
			params.Set("RcvdSince", rcvdSince)
		}
		if nick != "" {
			params.Set("QTHNickname", nick)
		}

		reqURL := eqslInboxEndpoint + "?" + params.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return report, fmt.Errorf("syncer: build eQSL inbox request: %w", err)
		}

		status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
		if err != nil {
			return report, fmt.Errorf("syncer: download eQSL inbox: %w", err)
		}

		bodyStr := string(body)
		if authReason, isAuth := eqslAuthError(status, bodyStr); isAuth {
			s.disableProviderAccount(ctx, acct.ID, ProviderEQSL, authReason)
			s.updateLinkSyncState(ctx, link.ID, "download", authReason, false, nil)
			return report, fmt.Errorf("%w: %s", ErrAccountDisabled, authReason)
		}
		if rlReason, isRL := isEQSLRateLimited(bodyStr); isRL {
			s.updateLinkSyncState(ctx, link.ID, "download", rlReason, false, nil)
			return report, fmt.Errorf("%w: %s", ErrRateLimited, rlReason)
		}
		if status != http.StatusOK {
			msg := fmt.Sprintf("eQSL inbox returned HTTP %d", status)
			s.updateLinkSyncState(ctx, link.ID, "download", msg, false, nil)
			return report, fmt.Errorf("syncer: %s", msg)
		}
		if errLine, hasErr := eqslExplicitError(bodyStr); hasErr {
			s.updateLinkSyncState(ctx, link.ID, "download", errLine, false, nil)
			return report, fmt.Errorf("%w: %s", ErrEQSLRejected, errLine)
		}

		adifBytes := body
		upperBody := strings.ToUpper(bodyStr)
		lowerBody := strings.ToLower(bodyStr)
		if !strings.Contains(upperBody, "<EOH>") && !strings.Contains(upperBody, "<EOR>") {
			if strings.Contains(lowerBody, "you have no log entries") {
				continue
			}
			if !strings.Contains(lowerBody, "your adif log file has been built") {
				msg := "unrecognized eQSL inbox response (missing ADIF confirmation marker)"
				s.updateLinkSyncState(ctx, link.ID, "download", msg, false, nil)
				return report, fmt.Errorf("%w: %s", ErrEQSLRejected, msg)
			}
			match := reEQSLADILink.FindSubmatch(body)
			if len(match) < 2 {
				msg := "eQSL inbox response missing ADIF download link"
				s.updateLinkSyncState(ctx, link.ID, "download", msg, false, nil)
				return report, fmt.Errorf("%w: %s", ErrEQSLRejected, msg)
			}

			adiURL, err := resolveURL(eqslBaseURL, html.UnescapeString(string(match[1])))
			if err != nil {
				return report, fmt.Errorf("syncer: resolve eQSL ADIF URL: %w", err)
			}
			adiReq, err := http.NewRequestWithContext(ctx, http.MethodGet, adiURL, nil)
			if err != nil {
				return report, fmt.Errorf("syncer: build eQSL ADIF request: %w", err)
			}
			adiStatus, adiBody, _, err := s.doHTTPRequest(ctx, adiReq, maxResponseBytes)
			if err != nil {
				return report, fmt.Errorf("syncer: download eQSL ADIF file: %w", err)
			}
			if adiStatus != http.StatusOK {
				return report, fmt.Errorf("syncer: eQSL ADIF file returned HTTP %d", adiStatus)
			}
			adifBytes = adiBody
		}

		reader := adif.NewReader(bytes.NewReader(adifBytes))
		for {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			rec, err := reader.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				report.Errors++
				s.logger.WarnContext(ctx, "failed to parse eQSL confirmation ADIF record",
					"logbook_id", logbookID,
					"error", err,
				)
				break
			}

			if qslStatus := strings.TrimSpace(rec.Fields["EQSL_QSL_RCVD"]); qslStatus != "" && !adif.IsQSLConfirmed(qslStatus) {
				report.Skipped++
				continue
			}

			confirmed, _, matchErr := s.reconcileRemoteQSO(ctx, logbookID, rec, reconcileSpec{
				rcvdStatusCol:     "eqsl_qsl_rcvd",
				rcvdDateCol:       "eqsl_qsl_rcvd_date",
				isConfirmed:       true,
				storeEQSLMetadata: true,
			}, now)
			if matchErr != nil {
				return report, matchErr
			}
			if confirmed {
				report.Confirmed++
			} else {
				report.Skipped++
			}
		}
	}

	report.Message = fmt.Sprintf("confirmed %d QSOs from eQSL (%d unmatched)", report.Confirmed, report.Skipped)
	s.updateLinkSyncState(ctx, link.ID, "download", report.Message, true, &now)
	s.logger.InfoContext(ctx, "completed eQSL confirmation download",
		"logbook_id", logbookID,
		"confirmed", report.Confirmed,
		"skipped", report.Skipped,
		"errors", report.Errors,
	)
	return report, nil
}

// FetchEQSLCardImage retrieves the eQSL card image for qsoID via GeteQSL.cfm,
// stores it in the configured blobstore under NamespaceUploads, and persists a
// model.QSLImage record with source = "eqsl". If an eQSL image already exists
// for the QSO, it is returned without calling eQSL.
func (s *Service) FetchEQSLCardImage(ctx context.Context, logbookID, qsoID string) (model.QSLImage, error) {
	logbookID = strings.TrimSpace(logbookID)
	qsoID = strings.TrimSpace(qsoID)
	if logbookID == "" || qsoID == "" {
		return model.QSLImage{}, fmt.Errorf("%w: logbook_id and qso_id are required", ErrInvalidInput)
	}
	if s.httpClient == nil {
		return model.QSLImage{}, errors.New("syncer: http client is required")
	}
	if s.blobs == nil {
		return model.QSLImage{}, errors.New("syncer: blobstore is required")
	}

	var existing model.QSLImage
	if err := s.db.WithContext(ctx).
		Where("qso_id = ? AND logbook_id = ? AND source = ?", qsoID, logbookID, "eqsl").
		First(&existing).Error; err == nil {
		return existing, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return model.QSLImage{}, fmt.Errorf("syncer: check existing eQSL image: %w", err)
	}

	var q model.QSO
	if err := s.db.WithContext(ctx).
		Where("id = ? AND logbook_id = ?", qsoID, logbookID).
		First(&q).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.QSLImage{}, ErrQSONotFound
		}
		return model.QSLImage{}, fmt.Errorf("syncer: load QSO for eQSL image: %w", err)
	}

	_, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderEQSL)
	if err != nil {
		return model.QSLImage{}, err
	}
	username := strings.TrimSpace(acct.Username)
	password := acct.Secret
	if username == "" || password == "" {
		return model.QSLImage{}, ErrNoCredentials
	}

	qsoMode := strings.ToUpper(strings.TrimSpace(q.Submode))
	if qsoMode == "" {
		qsoMode = strings.ToUpper(strings.TrimSpace(q.Mode))
	}

	ts := q.QSOStart.UTC()
	params := url.Values{
		"Username":     {username},
		"Password":     {password},
		"CallsignFrom": {strings.ToUpper(strings.TrimSpace(q.Call))},
		"QSOBand":      {strings.ToUpper(strings.TrimSpace(q.Band))},
		"QSOMode":      {qsoMode},
		"QSOYear":      {ts.Format("2006")},
		"QSOMonth":     {ts.Format("01")},
		"QSODay":       {ts.Format("02")},
		"QSOHour":      {ts.Format("15")},
		"QSOMinute":    {ts.Format("04")},
	}
	reqURL := eqslGetCardEndpoint + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: build GeteQSL request: %w", err)
	}

	status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: call GeteQSL: %w", err)
	}
	bodyStr := string(body)
	if authReason, isAuth := eqslAuthError(status, bodyStr); isAuth {
		return model.QSLImage{}, fmt.Errorf("%w: %s", ErrAccountDisabled, authReason)
	}
	imgMatch := reEQSLImgSrc.FindStringSubmatch(bodyStr)
	if rlReason, isRL := isEQSLRateLimited(bodyStr); isRL && len(imgMatch) < 2 {
		return model.QSLImage{}, fmt.Errorf("%w: %s", ErrRateLimited, rlReason)
	}
	if status != http.StatusOK {
		return model.QSLImage{}, fmt.Errorf("syncer: GeteQSL returned HTTP %d", status)
	}
	if errLine, hasErr := eqslExplicitError(bodyStr); hasErr {
		return model.QSLImage{}, fmt.Errorf("%w: %s", ErrEQSLRejected, errLine)
	}
	if len(imgMatch) < 2 {
		return model.QSLImage{}, errors.New("syncer: no eQSL card image URL found in response")
	}

	imgURL, err := resolveURL(eqslBaseURL, html.UnescapeString(imgMatch[1]))
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: resolve eQSL image URL: %w", err)
	}

	imgReq, err := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: build eQSL image request: %w", err)
	}
	imgStatus, imgBytes, imgHeaders, err := s.doHTTPRequest(ctx, imgReq, maxImageBytes)
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: download eQSL card image: %w", err)
	}
	if imgStatus != http.StatusOK {
		return model.QSLImage{}, fmt.Errorf("syncer: eQSL image download returned HTTP %d", imgStatus)
	}
	if len(imgBytes) == 0 {
		return model.QSLImage{}, errors.New("syncer: downloaded eQSL card image is empty")
	}

	contentType := imgHeaders.Get("Content-Type")
	if contentType == "" || strings.HasPrefix(contentType, "text/") {
		contentType = http.DetectContentType(imgBytes)
	}
	if idx := strings.IndexByte(contentType, ';'); idx > 0 {
		contentType = strings.TrimSpace(contentType[:idx])
	}

	ext := extensionForContentType(contentType)
	imgID, err := id.New()
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: generate QSL image ID: %w", err)
	}

	blobKey := fmt.Sprintf("qsl/%s/%s%s", logbookID, imgID, ext)
	meta, err := s.blobs.Put(ctx, blobstore.NamespaceUploads, blobKey, bytes.NewReader(imgBytes), blobstore.PutOptions{
		ContentType: contentType,
	})
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: store eQSL card image: %w", err)
	}

	safeCall := strings.NewReplacer("/", "-", " ", "_").Replace(strings.ToUpper(strings.TrimSpace(q.Call)))
	filename := fmt.Sprintf("eqsl-%s-%s%s", safeCall, ts.Format("20060102"), ext)
	now := time.Now().UTC()

	record := model.QSLImage{
		ID:          imgID,
		QSOID:       q.ID,
		LogbookID:   logbookID,
		Source:      "eqsl",
		Side:        "front",
		BlobKey:     blobKey,
		Filename:    filename,
		ContentType: meta.ContentType,
		Size:        meta.Size,
		CreatedAt:   now,
	}
	if err := s.db.WithContext(ctx).Create(&record).Error; err != nil {
		_ = s.blobs.Delete(ctx, blobstore.NamespaceUploads, blobKey)
		return model.QSLImage{}, fmt.Errorf("syncer: save eQSL image record: %w", err)
	}

	s.logger.InfoContext(ctx, "fetched and stored eQSL card image",
		"logbook_id", logbookID,
		"qso_id", q.ID,
		"image_id", record.ID,
		"size", record.Size,
	)
	return record, nil
}

func resolveURL(baseRaw, refRaw string) (string, error) {
	base, err := url.Parse(baseRaw)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(strings.TrimSpace(refRaw))
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}

func extensionForContentType(ct string) string {
	switch strings.ToLower(strings.TrimSpace(ct)) {
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	default:
		return ".jpg"
	}
}
