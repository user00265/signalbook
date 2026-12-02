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

	"github.com/user00265/signalbook/internal/radio"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	hrdLogEndpoint         = "https://robot.hrdlog.net/NewEntry.aspx"
	hamQTHEndpoint         = "https://www.hamqth.com/qso_realtime.php"
	defaultDxQSOEndpoint   = "https://dxqso.org/api/v1/qso"
	defaultPOTACATEndpoint = "https://api.potacat.com/v1/spots"
	defaultDCLEndpoint     = "https://dcl.darc.de/api/v1/adif"
	defaultWebADIFBaseURL  = "https://qo100dx.club/api"
)

func (s *Service) uploadHRDLog(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderHRDLog, Direction: "upload"}

	creds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredHRDLog)
	if err != nil {
		return report, err
	}
	if len(creds) == 0 {
		return report, ErrNoCredentials
	}

	now := time.Now().UTC()
	for _, cred := range creds {
		uploadCode := strings.TrimSpace(cred.Secret)
		if uploadCode == "" {
			continue
		}

		var qsos []model.QSO
		if err := s.db.WithContext(ctx).
			Where(
				"logbook_id = ? AND station_location_id = ? AND hrdlog_upload_status IN ?",
				logbookID, cred.StationLocationID, []string{"", radio.QSLSentNo, radio.QSLSentQueued},
			).
			Order("qso_start ASC, id ASC").
			Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query pending HRDlog QSOs: %w", err)
		}

		for _, q := range qsos {
			if err := ctx.Err(); err != nil {
				return report, err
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
				report.Errors++
				continue
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
			if err != nil {
				report.Errors++
				s.logger.WarnContext(ctx, "HRDlog upload request failed",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"error", err,
				)
				continue
			}

			if status != http.StatusOK || strings.Contains(strings.ToLower(string(body)), "<error>") {
				report.Errors++
				s.logger.WarnContext(ctx, "HRDlog rejected QSO upload",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", status,
				)
				continue
			}

			if err := s.db.WithContext(ctx).
				Model(&model.QSO{}).
				Where("id = ? AND logbook_id = ?", q.ID, logbookID).
				Updates(map[string]any{
					"hrdlog_upload_status": radio.QSLSentYes,
					"hrdlog_upload_date":   &now,
					"updated_at":           now,
				}).Error; err != nil {
				return report, fmt.Errorf("syncer: mark HRDlog QSO uploaded: %w", err)
			}
			report.Uploaded++
		}
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to HRDlog (%d errors)", report.Uploaded, report.Errors)
	s.logger.InfoContext(ctx, "completed HRDlog upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"errors", report.Errors,
	)
	return report, nil
}

func (s *Service) uploadHamQTH(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderHamQTH, Direction: "upload"}

	link, acct, err := s.loadProviderAccount(ctx, logbookID, ProviderHamQTH)
	if err == nil && strings.TrimSpace(acct.Username) != "" && acct.Secret != "" {
		query := s.db.WithContext(ctx).Where("logbook_id = ?", logbookID)
		if link.LastSyncAt != nil && !link.LastSyncAt.IsZero() {
			query = query.Where("updated_at > ?", link.LastSyncAt.UTC())
		}
		var qsos []model.QSO
		if err := query.Order("qso_start ASC, id ASC").Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query HamQTH QSOs: %w", err)
		}

		s.postHamQTHQSOs(ctx, logbookID, strings.TrimSpace(acct.Username), acct.Secret, qsos, &report, func(reason string) {
			s.disableProviderAccount(ctx, acct.ID, ProviderHamQTH, reason)
		})
		now := time.Now().UTC()
		report.Message = fmt.Sprintf("uploaded %d QSOs to HamQTH (%d errors)", report.Uploaded, report.Errors)
		s.updateLinkSyncState(ctx, link.ID, report.Message, now)
		s.logger.InfoContext(ctx, "completed HamQTH upload",
			"logbook_id", logbookID,
			"uploaded", report.Uploaded,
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
		password := cred.Secret
		if username == "" || password == "" {
			continue
		}
		var qsos []model.QSO
		if err := s.db.WithContext(ctx).
			Where("logbook_id = ? AND station_location_id = ?", logbookID, cred.StationLocationID).
			Order("qso_start ASC, id ASC").
			Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query HamQTH location QSOs: %w", err)
		}
		s.postHamQTHQSOs(ctx, logbookID, username, password, qsos, &report, func(reason string) {
			s.disableLocationCredential(ctx, cred.ID, locCredHamQTH, reason)
		})
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to HamQTH (%d errors)", report.Uploaded, report.Errors)
	s.logger.InfoContext(ctx, "completed HamQTH upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"errors", report.Errors,
	)
	return report, nil
}

func (s *Service) postHamQTHQSOs(
	ctx context.Context,
	logbookID, username, password string,
	qsos []model.QSO,
	report *SyncReport,
	onAuthFail func(reason string),
) {
	for _, q := range qsos {
		if ctx.Err() != nil {
			return
		}
		form := url.Values{
			"u":    {username},
			"p":    {password},
			"adif": {formatQSOAsADIF(q)},
			"cmd":  {"insert"},
			"prg":  {"SignalBook"},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, hamQTHEndpoint, strings.NewReader(form.Encode()))
		if err != nil {
			report.Errors++
			continue
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
		if err == nil && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			report.Errors++
			reason := extractJSONErrorReason(body, fmt.Sprintf("HamQTH rejected credentials (HTTP %d)", status))
			if onAuthFail != nil {
				onAuthFail(reason)
			}
			return
		}
		if err == nil && status == http.StatusTooManyRequests {
			report.Errors++
			s.logger.WarnContext(ctx, "HamQTH rate limited; stopping QSO upload batch",
				"logbook_id", logbookID,
				"qso_id", q.ID,
			)
			return
		}
		if err != nil || status != http.StatusOK {
			report.Errors++
			s.logger.WarnContext(ctx, "HamQTH QSO upload failed",
				"logbook_id", logbookID,
				"qso_id", q.ID,
				"status", status,
				"error", err,
			)
			continue
		}
		report.Uploaded++
	}
}

func (s *Service) uploadDxQSO(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderDxQSO, Direction: "upload"}

	creds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredDxQSO)
	if err != nil {
		return report, err
	}
	if len(creds) == 0 {
		return report, ErrNoCredentials
	}

	for _, cred := range creds {
		apiKey := strings.TrimSpace(cred.Secret)
		if apiKey == "" {
			continue
		}
		endpoint := strings.TrimSpace(cred.EndpointURL)
		if endpoint == "" {
			endpoint = defaultDxQSOEndpoint
		}

		var qsos []model.QSO
		if err := s.db.WithContext(ctx).
			Where("logbook_id = ? AND station_location_id = ?", logbookID, cred.StationLocationID).
			Order("qso_start ASC, id ASC").
			Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query DxQSO QSOs: %w", err)
		}
		if len(qsos) == 0 {
			continue
		}

		payload := s.formatQSOsAsADIF(qsos, nil)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(payload))
		if err != nil {
			report.Errors += len(qsos)
			continue
		}
		req.Header.Set("Authorization", "Bearer "+apiKey)
		req.Header.Set("Content-Type", "text/plain; charset=utf-8")

		status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
		if err == nil && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			reason := extractJSONErrorReason(body, fmt.Sprintf("DxQSO rejected credentials (HTTP %d)", status))
			s.disableLocationCredential(ctx, cred.ID, locCredDxQSO, reason)
			report.Errors += len(qsos)
			continue
		}
		if err != nil || status < http.StatusOK || status >= http.StatusMultipleChoices {
			report.Errors += len(qsos)
			s.logger.WarnContext(ctx, "DxQSO upload failed",
				"logbook_id", logbookID,
				"station_location_id", cred.StationLocationID,
				"status", status,
				"error", err,
			)
			continue
		}
		report.Uploaded += len(qsos)
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to DxQSO (%d errors)", report.Uploaded, report.Errors)
	s.logger.InfoContext(ctx, "completed DxQSO upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"errors", report.Errors,
	)
	return report, nil
}

type potacatPayload struct {
	Activator  string `json:"activator"`
	Spotter    string `json:"spotter"`
	Frequency  string `json:"frequency"`
	Mode       string `json:"mode"`
	Band       string `json:"band"`
	Reference  string `json:"reference"`
	Comments   string `json:"comments,omitempty"`
	QSOStart   string `json:"qso_start"`
	StationRef string `json:"station_ref,omitempty"`
}

func (s *Service) uploadPOTACAT(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderPOTACAT, Direction: "upload"}

	creds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredPOTACAT)
	if err != nil {
		return report, err
	}
	if len(creds) == 0 {
		return report, ErrNoCredentials
	}

	for _, cred := range creds {
		apiKey := strings.TrimSpace(cred.Secret)
		if apiKey == "" {
			continue
		}
		endpoint := strings.TrimSpace(cred.EndpointURL)
		if endpoint == "" {
			endpoint = defaultPOTACATEndpoint
		}

		var qsos []model.QSO
		if err := s.db.WithContext(ctx).
			Where("logbook_id = ? AND station_location_id = ?", logbookID, cred.StationLocationID).
			Order("qso_start ASC, id ASC").
			Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query POTACAT QSOs: %w", err)
		}

		for _, q := range qsos {
			if err := ctx.Err(); err != nil {
				return report, err
			}

			ref := strings.TrimSpace(q.POTARef)
			if ref == "" {
				ref = strings.TrimSpace(q.MyPOTARef)
			}
			if ref == "" {
				report.Skipped++
				continue
			}

			bodyObj := potacatPayload{
				Activator:  strings.ToUpper(strings.TrimSpace(q.Call)),
				Spotter:    strings.ToUpper(strings.TrimSpace(q.StationCallsign)),
				Frequency:  radio.FormatHzToMHz(q.FreqHz),
				Mode:       strings.ToUpper(strings.TrimSpace(q.Mode)),
				Band:       strings.ToLower(strings.TrimSpace(q.Band)),
				Reference:  ref,
				Comments:   strings.TrimSpace(q.Comment),
				QSOStart:   q.QSOStart.UTC().Format(time.RFC3339),
				StationRef: strings.TrimSpace(q.MyPOTARef),
			}
			rawJSON, err := json.Marshal(bodyObj)
			if err != nil {
				report.Errors++
				continue
			}

			req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawJSON))
			if err != nil {
				report.Errors++
				continue
			}
			req.Header.Set("Authorization", "Bearer "+apiKey)
			req.Header.Set("Content-Type", "application/json")

			status, body, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
			if err == nil && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
				reason := extractJSONErrorReason(body, fmt.Sprintf("POTACAT rejected credentials (HTTP %d)", status))
				s.disableLocationCredential(ctx, cred.ID, locCredPOTACAT, reason)
				report.Errors++
				break
			}
			if err == nil && status == http.StatusTooManyRequests {
				report.Errors++
				s.logger.WarnContext(ctx, "POTACAT rate limited; stopping upload batch",
					"logbook_id", logbookID,
					"qso_id", q.ID,
				)
				break
			}
			if err != nil || status < http.StatusOK || status >= http.StatusMultipleChoices {
				report.Errors++
				s.logger.WarnContext(ctx, "POTACAT upload failed",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", status,
					"error", err,
				)
				continue
			}
			report.Uploaded++
		}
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
					logbookID, cred.StationLocationID, []string{"", radio.QSLSentNo, radio.QSLSentQueued},
				).
				Order("qso_start ASC, id ASC").
				Find(&qsos).Error; err != nil {
				return report, fmt.Errorf("syncer: query pending DCL QSOs: %w", err)
			}
			if len(qsos) == 0 {
				continue
			}

			if err := s.postDCLBatch(ctx, logbookID, endpoint, token, qsos, now, &report); err != nil {
				return report, err
			}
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
		Where("logbook_id = ? AND dcl_qsl_sent IN ?", logbookID, []string{"", radio.QSLSentNo, radio.QSLSentQueued}).
		Order("qso_start ASC, id ASC").
		Find(&qsos).Error; err != nil {
		return report, fmt.Errorf("syncer: query pending DCL QSOs: %w", err)
	}
	if len(qsos) > 0 {
		if err := s.postDCLBatch(ctx, logbookID, defaultDCLEndpoint, token, qsos, now, &report); err != nil {
			return report, err
		}
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to DCL (%d errors)", report.Uploaded, report.Errors)
	s.updateLinkSyncState(ctx, link.ID, report.Message, now)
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
) error {
	payload := s.formatQSOsAsADIF(qsos, nil)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(payload))
	if err != nil {
		report.Errors += len(qsos)
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")

	status, _, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
	if err != nil || status < http.StatusOK || status >= http.StatusMultipleChoices {
		report.Errors += len(qsos)
		s.logger.WarnContext(ctx, "DCL ADIF upload failed",
			"logbook_id", logbookID,
			"status", status,
			"error", err,
		)
		return nil
	}

	ids := make([]string, 0, len(qsos))
	for _, q := range qsos {
		ids = append(ids, q.ID)
	}
	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id IN ? AND logbook_id = ?", ids, logbookID).
		Updates(map[string]any{
			"dcl_qsl_sent":      radio.QSLSentYes,
			"dcl_qsl_sent_date": &now,
			"updated_at":        now,
		}).Error; err != nil {
		return fmt.Errorf("syncer: mark DCL QSOs uploaded: %w", err)
	}
	report.Uploaded += len(qsos)
	return nil
}

func (s *Service) uploadWebADIF(ctx context.Context, logbookID string) (SyncReport, error) {
	report := SyncReport{Provider: ProviderWebADIF, Direction: "upload"}

	creds, err := s.loadStationLocationCredentials(ctx, logbookID, locCredWebADIF)
	if err != nil {
		return report, err
	}
	if len(creds) == 0 {
		return report, ErrNoCredentials
	}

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

		var qsos []model.QSO
		if err := s.db.WithContext(ctx).
			Where("logbook_id = ? AND station_location_id = ?", logbookID, cred.StationLocationID).
			Order("qso_start ASC, id ASC").
			Find(&qsos).Error; err != nil {
			return report, fmt.Errorf("syncer: query WebADIF QSOs: %w", err)
		}

		for _, q := range qsos {
			if err := ctx.Err(); err != nil {
				return report, err
			}

			req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(formatQSOAsADIF(q)))
			if err != nil {
				report.Errors++
				continue
			}
			req.Header.Set("X-API-Key", apiKey)
			req.Header.Set("Content-Type", "text/plain; charset=utf-8")

			status, _, _, err := s.doHTTPRequest(ctx, req, maxResponseBytes)
			if err != nil || status < http.StatusOK || status >= http.StatusMultipleChoices {
				report.Errors++
				s.logger.WarnContext(ctx, "WebADIF QSO upload failed",
					"logbook_id", logbookID,
					"qso_id", q.ID,
					"status", status,
					"error", err,
				)
				continue
			}
			report.Uploaded++
		}
	}

	report.Message = fmt.Sprintf("uploaded %d QSOs to WebADIF (%d errors)", report.Uploaded, report.Errors)
	s.logger.InfoContext(ctx, "completed WebADIF upload",
		"logbook_id", logbookID,
		"uploaded", report.Uploaded,
		"errors", report.Errors,
	)
	return report, nil
}
