package syncer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/blobstore"
	"github.com/user00265/signalbook/internal/buildkeys"
	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	qrzLogbookEndpoint   = "https://logbook.qrz.com/api"
	clubLogEndpoint      = "https://clublog.org/realtime.php"
	clubLogBulkEndpoint  = "https://clublog.org/putlogs.php"
	clubLogBulkBatchSize = 1000
	eqslBaseURL          = "https://www.eqsl.cc/qslcard/"
	eqslImportEndpoint   = "https://www.eqsl.cc/qslcard/ImportADIF.cfm"
	eqslInboxEndpoint    = "https://www.eqsl.cc/qslcard/DownloadInBox.cfm"
	eqslGetCardEndpoint  = "https://www.eqsl.cc/qslcard/GeteQSL.cfm"
)

var (
	reEQSLADILink = regexp.MustCompile(`(?i)href\s*=\s*["']?([^"'\s>]+\.adi)["']?`)
	reEQSLImgSrc  = regexp.MustCompile(`(?i)<img[^>]+src\s*=\s*["']([^"']+)["']`)
)

func (s *Service) uploadQRZ(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderQRZ, Direction: "upload"}

	creds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredQRZ)
	if err != nil {
		return report, err
	}
	if len(creds) == 0 {
		return report, ErrNoCredentials
	}

	now := time.Now().UTC()
	for _, cred := range creds {
		apiKey := strings.TrimSpace(cred.Secret)
		if apiKey == "" {
			continue
		}

		var qsos []model.QSO
		if err := s.db.WithContext(ctx).
			Where(
				"logbook_id = ? AND station_location_id = ? AND qrz_upload_status IN ?",
				logbookID, cred.StationLocationID, []string{"", radio.QSLSentNo, radio.QSLSentQueued},
			).
			Order("qso_start ASC, id ASC").
			Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query pending QRZ QSOs: %w", err)
		}

		for _, q := range qsos {
			if err := ctx.Err(); err != nil {
				return report, err
			}

			form := url.Values{
				"ACTION": {"INSERT"},
				"KEY":    {apiKey},
				"OPTION": {"REPLACE"},
				"ADIF":   {formatQSOAsADIF(q)},
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, qrzLogbookEndpoint, strings.NewReader(form.Encode()))
			if err != nil {
				report.Errors++
				continue
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
			if err != nil {
				report.Errors++
				s.logger.WarnContext(ctx, "QRZ logbook upload request failed",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"error", err,
				)
				continue
			}

			vals, _ := url.ParseQuery(strings.TrimSpace(string(body)))
			result := strings.ToUpper(vals.Get("RESULT"))
			reason := strings.TrimSpace(vals.Get("REASON"))
			if isQRZAuthFailure(status, result, reason) {
				if reason == "" {
					reason = fmt.Sprintf("QRZ rejected credentials (HTTP %d, RESULT=%s)", status, result)
				}
				s.disableLocationCredential(ctx, cred.ID, locCredQRZ, reason)
				report.Errors++
				break
			}
			if status != http.StatusOK || (result != "OK" && result != "PARTIAL" && result != "REPLACE") {
				report.Errors++
				s.logger.WarnContext(ctx, "QRZ logbook upload rejected QSO",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", status,
					"result", result,
					"reason", reason,
				)
				continue
			}

			if err := s.db.WithContext(ctx).
				Model(&model.QSO{}).
				Where("id = ? AND logbook_id = ?", q.ID, logbookID).
				Updates(map[string]any{
					"qrz_upload_status": radio.QSLSentYes,
					"qrz_upload_date":   &now,
					"updated_at":        now,
				}).Error; err != nil {
				return report, fmt.Errorf("syncer: mark QRZ QSO uploaded: %w", err)
			}
			report.Uploaded++
		}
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

	creds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredQRZ)
	if err != nil {
		return report, err
	}
	if len(creds) == 0 {
		return report, ErrNoCredentials
	}

	now := time.Now().UTC()
	var earliestQSO struct {
		MinStart *time.Time
	}
	_ = s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Select("MIN(qso_start) AS min_start").
		Where("logbook_id = ?", logbookID).
		Scan(&earliestQSO).Error

	// Bound the QRZ query to the logbook's QSO date span when local QSOs exist.
	// Routine downloads request only confirmed QSOs (STATUS:CONFIRMED); explicit
	// full_reconcile fetches TYPE:ADIF over the bounded span to mark uploaded QSOs sent.
	optionParts := make([]string, 0, 2)
	if fullReconcile {
		optionParts = append(optionParts, "TYPE:ADIF")
	} else {
		optionParts = append(optionParts, "STATUS:CONFIRMED")
	}
	if earliestQSO.MinStart != nil && !earliestQSO.MinStart.IsZero() {
		startStr := earliestQSO.MinStart.UTC().Add(-24 * time.Hour).Format("2006-01-02")
		endStr := now.Add(24 * time.Hour).Format("2006-01-02")
		optionParts = append(optionParts, fmt.Sprintf("BETWEEN:%s+%s", startStr, endStr))
	}
	optionStr := strings.Join(optionParts, ",")

	for _, cred := range creds {
		apiKey := strings.TrimSpace(cred.Secret)
		if apiKey == "" {
			continue
		}

		form := url.Values{
			"ACTION": {"FETCH"},
			"KEY":    {apiKey},
			"OPTION": {optionStr},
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
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			reason := fmt.Sprintf("QRZ rejected credentials (HTTP %d)", status)
			s.disableLocationCredential(ctx, cred.ID, locCredQRZ, reason)
			return report, fmt.Errorf("syncer: %s", reason)
		}
		if status != http.StatusOK {
			return report, fmt.Errorf("syncer: QRZ fetch returned HTTP %d", status)
		}

		vals, err := url.ParseQuery(strings.TrimSpace(string(body)))
		if err != nil {
			return report, fmt.Errorf("syncer: parse QRZ fetch response: %w", err)
		}
		result := strings.ToUpper(vals.Get("RESULT"))
		reason := strings.TrimSpace(vals.Get("REASON"))
		if isQRZAuthFailure(status, result, reason) {
			if reason == "" {
				reason = fmt.Sprintf("QRZ rejected credentials (RESULT=%s)", result)
			}
			s.disableLocationCredential(ctx, cred.ID, locCredQRZ, reason)
			return report, fmt.Errorf("syncer: QRZ fetch auth failed: %s", reason)
		}
		if result == "FAIL" {
			if strings.Contains(strings.ToLower(reason), "no records") {
				continue
			}
			return report, fmt.Errorf("syncer: QRZ fetch failed: %s", reason)
		}

		adifPayload := html.UnescapeString(vals.Get("ADIF"))
		if strings.TrimSpace(adifPayload) == "" {
			continue
		}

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

			isConfirmed := strings.EqualFold(strings.TrimSpace(rec.Fields["APP_QRZLOG_STATUS"]), "C")
			confirmed, reconciled, matchErr := s.reconcileRemoteQSO(ctx, logbookID, rec, reconcileSpec{
				sentStatusCol: "qrz_upload_status",
				sentDateCol:   "qrz_upload_date",
				rcvdStatusCol: "qrz_qsl_rcvd",
				rcvdDateCol:   "qrz_qsl_rcvd_date",
				isConfirmed:   isConfirmed,
			}, now)
			if matchErr != nil {
				return report, matchErr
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

func (s *Service) uploadClubLog(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderClubLog, Direction: "upload"}

	apiKey := buildkeys.Resolve(s.clubLogAPIKey, buildkeys.ClubLogAPIKey)
	if apiKey == "" {
		return report, ErrMissingClubLogAPIKey
	}

	link, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderClubLog)
	if err != nil {
		return report, err
	}
	email := strings.TrimSpace(acct.Username)
	password := acct.Secret
	if email == "" || password == "" {
		return report, ErrNoCredentials
	}

	var qsos []model.QSO
	if err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND clublog_upload_status IN ?", logbookID, []string{"", radio.QSLSentNo, radio.QSLSentQueued}).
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
		if len(group) == 1 {
			q := group[0]
			form := url.Values{
				"email":    {email},
				"password": {password},
				"callsign": {callsign},
				"api":      {apiKey},
				"adif":     {formatQSOAsADIF(q)},
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, clubLogEndpoint, strings.NewReader(form.Encode()))
			if err != nil {
				report.Errors++
				continue
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
			if err != nil {
				report.Errors++
				s.logger.WarnContext(ctx, "ClubLog upload request failed",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"error", err,
				)
				continue
			}
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				reason := extractJSONErrorReason(body, fmt.Sprintf("ClubLog rejected credentials (HTTP %d)", status))
				s.disableProviderAccount(ctx, acct.ID, ProviderClubLog, reason)
				report.Errors++
				report.Message = reason
				s.updateLinkSyncState(ctx, link.ID, reason, now)
				return report, fmt.Errorf("syncer: %s", reason)
			}
			if status == http.StatusTooManyRequests || status == 444 {
				reason := fmt.Sprintf("ClubLog rate limit or block (HTTP %d); stopping upload", status)
				report.Errors++
				report.Message = reason
				s.updateLinkSyncState(ctx, link.ID, reason, now)
				return report, fmt.Errorf("syncer: %s", reason)
			}
			if status != http.StatusOK {
				report.Errors++
				s.logger.WarnContext(ctx, "ClubLog rejected QSO upload",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", status,
					"response", strings.TrimSpace(string(body)),
				)
				continue
			}

			if err := s.db.WithContext(ctx).
				Model(&model.QSO{}).
				Where("id = ? AND logbook_id = ?", q.ID, logbookID).
				Updates(map[string]any{
					"clublog_upload_status": radio.QSLSentYes,
					"clublog_upload_date":   &now,
					"updated_at":            now,
				}).Error; err != nil {
				return report, fmt.Errorf("syncer: mark ClubLog QSO uploaded: %w", err)
			}
			report.Uploaded++
			continue
		}

		// Use ClubLog's bulk multipart putlogs.php endpoint (clear=0) for batches to avoid
		// triggering IP bans from per-QSO realtime.php loops.
		for start := 0; start < len(group); start += clubLogBulkBatchSize {
			if err := ctx.Err(); err != nil {
				return report, err
			}
			end := start + clubLogBulkBatchSize
			if end > len(group) {
				end = len(group)
			}
			batch := group[start:end]

			var payload bytes.Buffer
			mw := multipart.NewWriter(&payload)
			for k, v := range map[string]string{
				"email":    email,
				"password": password,
				"callsign": callsign,
				"api":      apiKey,
				"clear":    "0",
			} {
				if err := mw.WriteField(k, v); err != nil {
					report.Errors += len(batch)
					break
				}
			}
			part, partErr := mw.CreateFormFile("file", "signalbook.adi")
			if partErr != nil {
				report.Errors += len(batch)
				continue
			}
			if _, writeErr := io.WriteString(part, s.formatQSOsAsADIF(batch, nil)); writeErr != nil {
				report.Errors += len(batch)
				continue
			}
			if closeErr := mw.Close(); closeErr != nil {
				report.Errors += len(batch)
				continue
			}

			req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, clubLogBulkEndpoint, &payload)
			if reqErr != nil {
				report.Errors += len(batch)
				continue
			}
			req.Header.Set("Content-Type", mw.FormDataContentType())

			status, body, _, httpErr := s.doHTTPRequest(ctx, req, maxResponseBytes)
			if httpErr != nil {
				report.Errors += len(batch)
				s.logger.WarnContext(ctx, "ClubLog bulk upload request failed",
					"logbook_id", logbookID,
					"callsign", callsign,
					"batch_size", len(batch),
					"error", httpErr,
				)
				continue
			}
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				reason := extractJSONErrorReason(body, fmt.Sprintf("ClubLog rejected credentials (HTTP %d)", status))
				s.disableProviderAccount(ctx, acct.ID, ProviderClubLog, reason)
				report.Errors += len(batch)
				report.Message = reason
				s.updateLinkSyncState(ctx, link.ID, reason, now)
				return report, fmt.Errorf("syncer: %s", reason)
			}
			if status == http.StatusTooManyRequests || status == 444 {
				reason := fmt.Sprintf("ClubLog rate limit or block (HTTP %d); stopping bulk upload", status)
				report.Errors += len(batch)
				report.Message = reason
				s.updateLinkSyncState(ctx, link.ID, reason, now)
				return report, fmt.Errorf("syncer: %s", reason)
			}
			if status != http.StatusOK {
				report.Errors += len(batch)
				s.logger.WarnContext(ctx, "ClubLog rejected bulk ADIF upload",
					"logbook_id", logbookID,
					"callsign", callsign,
					"batch_size", len(batch),
					"status", status,
					"response", strings.TrimSpace(string(body)),
				)
				continue
			}

			ids := make([]string, 0, len(batch))
			for _, q := range batch {
				ids = append(ids, q.ID)
			}
			if err := s.db.WithContext(ctx).
				Model(&model.QSO{}).
				Where("id IN ? AND logbook_id = ?", ids, logbookID).
				Updates(map[string]any{
					"clublog_upload_status": radio.QSLSentYes,
					"clublog_upload_date":   &now,
					"updated_at":            now,
				}).Error; err != nil {
				return report, fmt.Errorf("syncer: mark ClubLog batch uploaded: %w", err)
			}
			report.Uploaded += len(batch)
		}
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to ClubLog (%d skipped, %d errors)", report.Uploaded, report.Skipped, report.Errors)
	s.updateLinkSyncState(ctx, link.ID, report.Message, now)
	s.logger.InfoContext(ctx, "completed ClubLog upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"skipped", report.Skipped,
		"errors", report.Errors,
	)
	return report, nil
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

	qthCreds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredEQSLQTH)
	if err != nil {
		return report, err
	}
	qthByLoc := make(map[string]string, len(qthCreds))
	for _, c := range qthCreds {
		nick := strings.TrimSpace(c.Username)
		if nick == "" {
			nick = strings.TrimSpace(c.Secret)
		}
		if nick != "" {
			qthByLoc[c.StationLocationID] = nick
		}
	}

	var qsos []model.QSO
	if err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND eqsl_qsl_sent IN ?", logbookID, []string{"", radio.QSLSentNo, radio.QSLSentQueued}).
		Order("qso_start ASC, id ASC").
		Find(&qsos).Error; err != nil {
		return report, fmt.Errorf("syncer: query pending eQSL QSOs: %w", err)
	}
	if len(qsos) == 0 {
		report.Message = "no pending QSOs for eQSL"
		return report, nil
	}

	locOrder := make([]string, 0)
	byLoc := make(map[string][]model.QSO)
	for _, q := range qsos {
		if _, seen := byLoc[q.StationLocationID]; !seen {
			locOrder = append(locOrder, q.StationLocationID)
		}
		byLoc[q.StationLocationID] = append(byLoc[q.StationLocationID], q)
	}

	now := time.Now().UTC()
	for _, locID := range locOrder {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		group := byLoc[locID]
		extra := map[string]string{
			"EQSL_USER": username,
			"EQSL_PSWD": password,
		}
		if nick := qthByLoc[locID]; nick != "" {
			extra["APP_EQSL_QTH_NICKNAME"] = nick
		}

		adifPayload := s.formatQSOsAsADIF(group, extra)
		form := url.Values{
			"ADIFData": {adifPayload},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, eqslImportEndpoint, strings.NewReader(form.Encode()))
		if err != nil {
			report.Errors += len(group)
			continue
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
		if err != nil {
			report.Errors += len(group)
			s.logger.WarnContext(ctx, "eQSL upload request failed",
				"logbook_id", logbookID,
				"station_location_id", locID,
				"error", err,
			)
			continue
		}

		bodyStr := string(body)
		if authReason, isAuth := eqslAuthError(status, bodyStr); isAuth {
			s.disableProviderAccount(ctx, acct.ID, ProviderEQSL, authReason)
			report.Errors += len(group)
			report.Message = authReason
			s.updateLinkSyncState(ctx, link.ID, authReason, now)
			return report, fmt.Errorf("syncer: %s", authReason)
		}
		if status != http.StatusOK || strings.Contains(strings.ToLower(bodyStr), "error:") {
			report.Errors += len(group)
			s.logger.WarnContext(ctx, "eQSL rejected ADIF upload",
				"logbook_id", logbookID,
				"station_location_id", locID,
				"status", status,
			)
			continue
		}

		ids := make([]string, 0, len(group))
		for _, q := range group {
			ids = append(ids, q.ID)
		}
		if err := s.db.WithContext(ctx).
			Model(&model.QSO{}).
			Where("id IN ? AND logbook_id = ?", ids, logbookID).
			Updates(map[string]any{
				"eqsl_qsl_sent":      radio.QSLSentYes,
				"eqsl_qsl_sent_date": &now,
				"updated_at":         now,
			}).Error; err != nil {
			return report, fmt.Errorf("syncer: mark eQSL QSOs uploaded: %w", err)
		}
		report.Uploaded += len(group)
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to eQSL (%d errors)", report.Uploaded, report.Errors)
	s.updateLinkSyncState(ctx, link.ID, report.Message, now)
	s.logger.InfoContext(ctx, "completed eQSL upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"errors", report.Errors,
	)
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

	params := url.Values{
		"UserName":      {username},
		"Password":      {password},
		"ConfirmedOnly": {"1"},
	}
	if link.LastSyncAt != nil && !link.LastSyncAt.IsZero() {
		params.Set("RcvdSince", link.LastSyncAt.UTC().Format("200601021504"))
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
	if authReason, isAuth := eqslAuthError(status, string(body)); isAuth {
		s.disableProviderAccount(ctx, acct.ID, ProviderEQSL, authReason)
		s.updateLinkSyncState(ctx, link.ID, authReason, time.Now().UTC())
		return report, fmt.Errorf("syncer: %s", authReason)
	}
	if status != http.StatusOK {
		return report, fmt.Errorf("syncer: eQSL inbox returned HTTP %d", status)
	}

	adifBytes := body
	upperBody := strings.ToUpper(string(body))
	if !strings.Contains(upperBody, "<EOH>") && !strings.Contains(upperBody, "<EOR>") {
		match := reEQSLADILink.FindSubmatch(body)
		if len(match) < 2 {
			now := time.Now().UTC()
			report.Message = "no eQSL confirmations available"
			s.updateLinkSyncState(ctx, link.ID, report.Message, now)
			return report, nil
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

	now := time.Now().UTC()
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

		if status := strings.TrimSpace(rec.Fields["EQSL_QSL_RCVD"]); status != "" && !radio.IsQSLConfirmed(status) {
			report.Skipped++
			continue
		}

		matched, matchErr := s.matchAndConfirmQSO(ctx, logbookID, rec, "eqsl_qsl_rcvd", "eqsl_qsl_rcvd_date", now)
		if matchErr != nil {
			return report, matchErr
		}
		if matched {
			report.Confirmed++
		} else {
			report.Skipped++
		}
	}

	report.Message = fmt.Sprintf("confirmed %d QSOs from eQSL (%d unmatched)", report.Confirmed, report.Skipped)
	s.updateLinkSyncState(ctx, link.ID, report.Message, now)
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
// model.QSLImage record with source = "eqsl".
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

	ts := q.QSOStart.UTC()
	params := url.Values{
		"Username":     {username},
		"Password":     {password},
		"CallsignFrom": {strings.ToUpper(strings.TrimSpace(q.Call))},
		"QSOBand":      {strings.ToUpper(strings.TrimSpace(q.Band))},
		"QSOMode":      {strings.ToUpper(strings.TrimSpace(q.Mode))},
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
	if status != http.StatusOK {
		return model.QSLImage{}, fmt.Errorf("syncer: GeteQSL returned HTTP %d", status)
	}

	imgMatch := reEQSLImgSrc.FindSubmatch(body)
	if len(imgMatch) < 2 {
		return model.QSLImage{}, errors.New("syncer: no eQSL card image URL found in response")
	}

	imgURL, err := resolveURL(eqslBaseURL, html.UnescapeString(string(imgMatch[1])))
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: resolve eQSL image URL: %w", err)
	}

	imgReq, err := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: build eQSL image request: %w", err)
	}
	imgStatus, imgBytes, contentType, err := s.doHTTPRequest(ctx, imgReq, maxImageBytes)
	if err != nil {
		return model.QSLImage{}, fmt.Errorf("syncer: download eQSL card image: %w", err)
	}
	if imgStatus != http.StatusOK {
		return model.QSLImage{}, fmt.Errorf("syncer: eQSL image download returned HTTP %d", imgStatus)
	}
	if len(imgBytes) == 0 {
		return model.QSLImage{}, errors.New("syncer: downloaded eQSL card image is empty")
	}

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
