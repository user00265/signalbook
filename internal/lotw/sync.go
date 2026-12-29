package lotw

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	gabbi "github.com/user00265/go-gabbi"
	"github.com/user00265/go-gabbi/service"
	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/store/model"
)

// UploadReport summarizes a LoTW QSO signing and upload run.
type UploadReport struct {
	Signed     int    `json:"signed"`
	Duplicates int    `json:"duplicates"`
	Errors     int    `json:"errors"`
	Message    string `json:"message"`
}

// DownloadReport summarizes a LoTW QSL confirmation download run.
type DownloadReport struct {
	Total      int `json:"total"`
	Confirmed  int `json:"confirmed"`
	Reconciled int `json:"reconciled"`
	Unmatched  int `json:"unmatched"`
}

// UploadQSOs signs and uploads un-uploaded QSOs in logbookID using the owner's
// LoTW callsign certificates. QSOs are grouped by station_location_id, signed into
// gzipped .tq8 streams via gabbi.Sign with DB-backed duplicate tracking, uploaded via
// the shared HTTP client, and marked lotw_qsl_sent = 'Y' upon acceptance.
func (s *Service) UploadQSOs(
	ctx context.Context,
	logbookID, ownerType, ownerID string,
) (UploadReport, error) {
	start := time.Now()
	logbookID = strings.TrimSpace(logbookID)
	ownerType = strings.TrimSpace(ownerType)
	ownerID = strings.TrimSpace(ownerID)
	if logbookID == "" || ownerType == "" || ownerID == "" {
		return UploadReport{}, fmt.Errorf("%w: logbook_id, owner_type, and owner_id are required", ErrInvalidInput)
	}

	var certRows []model.LoTWCert
	if err := s.db.WithContext(ctx).
		Where("owner_type = ? AND owner_id = ? AND status <> ?", ownerType, ownerID, "superseded").
		Order("not_after DESC").
		Find(&certRows).Error; err != nil {
		return UploadReport{}, fmt.Errorf("lotw: load certificates: %w", err)
	}
	if len(certRows) == 0 {
		return UploadReport{}, ErrNoCertificates
	}

	creds := make([]gabbi.Credential, 0, len(certRows))
	loadedCertRows := make([]model.LoTWCert, 0, len(certRows))
	for _, row := range certRows {
		cred, _, err := gabbi.LoadPKCS12(row.P12Data, row.P12Password)
		if err != nil {
			s.logger.WarnContext(ctx, "skipping unreadable LoTW certificate",
				"cert_id", row.ID,
				"callsign", row.Callsign,
				"error", err,
			)
			continue
		}
		creds = append(creds, cred)
		loadedCertRows = append(loadedCertRows, row)
	}
	if len(creds) == 0 {
		return UploadReport{}, fmt.Errorf("lotw: no usable certificates: %w", gabbi.ErrNoCertificate)
	}

	var pendingQSOs []model.QSO
	if err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND lotw_qsl_sent IN ?", logbookID, []string{"", adif.QSLSentNo, adif.QSLSentQueued}).
		Order("qso_start ASC, id ASC").
		Find(&pendingQSOs).Error; err != nil {
		return UploadReport{}, fmt.Errorf("lotw: query pending QSOs: %w", err)
	}
	if len(pendingQSOs) == 0 {
		return UploadReport{Message: "no un-uploaded QSOs"}, nil
	}

	locIDs := make([]string, 0)
	byLoc := make(map[string][]model.QSO)
	for _, q := range pendingQSOs {
		if _, seen := byLoc[q.StationLocationID]; !seen {
			locIDs = append(locIDs, q.StationLocationID)
		}
		byLoc[q.StationLocationID] = append(byLoc[q.StationLocationID], q)
	}

	var locRows []model.StationLocation
	if err := s.db.WithContext(ctx).
		Model(&model.StationLocation{}).
		Joins("JOIN logbook_station_locations lsl ON lsl.station_location_id = station_locations.id").
		Where("lsl.logbook_id = ? AND station_locations.id IN ?", logbookID, locIDs).
		Find(&locRows).Error; err != nil {
		return UploadReport{}, fmt.Errorf("lotw: load station locations: %w", err)
	}
	locByID := make(map[string]model.StationLocation, len(locRows))
	for _, loc := range locRows {
		locByID[loc.ID] = loc
	}

	cfg, err := s.loadConfig(ctx)
	if err != nil {
		return UploadReport{}, err
	}

	var (
		totalReport UploadReport
		messages    []string
	)
	for _, locID := range locIDs {
		groupQSOs := byLoc[locID]
		loc := locByID[locID]
		st := buildGabbiStation(cfg, loc, groupQSOs[0])
		certID := matchCertID(loadedCertRows, st.Call, st.DXCC)

		groupRep, msg, updatedCfg, err := s.signAndUploadGroup(ctx, cfg, creds, st, certID, groupQSOs)
		if updatedCfg != nil {
			cfg = updatedCfg
		}
		totalReport.Signed += groupRep.Signed
		totalReport.Duplicates += groupRep.Duplicates
		totalReport.Errors += groupRep.Errors
		if msg != "" {
			messages = append(messages, msg)
		}
		if err != nil {
			totalReport.Message = strings.Join(messages, "; ")
			return totalReport, err
		}
	}

	totalReport.Message = strings.Join(messages, "; ")
	s.logger.InfoContext(ctx, "completed LoTW QSO upload",
		"logbook_id", logbookID,
		"signed", totalReport.Signed,
		"duplicates", totalReport.Duplicates,
		"errors", totalReport.Errors,
		"duration", time.Since(start),
	)
	return totalReport, nil
}

func (s *Service) signAndUploadGroup(
	ctx context.Context,
	cfg *gabbi.Config,
	creds []gabbi.Credential,
	st gabbi.Station,
	certID string,
	groupQSOs []model.QSO,
) (UploadReport, string, *gabbi.Config, error) {
	gabbiQSOs := make([]gabbi.QSO, 0, len(groupQSOs))
	for _, q := range groupQSOs {
		gabbiQSOs = append(gabbiQSOs, toGabbiQSO(q))
	}

	activeCfg := cfg
	retriedConfig := false

	for {
		tx := s.db.WithContext(ctx).Begin()
		if tx.Error != nil {
			return UploadReport{}, "", activeCfg, fmt.Errorf("lotw: begin upload tx: %w", tx.Error)
		}

		var tq8Buf bytes.Buffer
		gz := gzip.NewWriter(&tq8Buf)
		dupes := &dbDupeStore{db: tx, certID: certID}

		signRep, signErr := gabbi.Sign(ctx, gz, activeCfg, creds, st, slices.Values(gabbiQSOs), gabbi.SignOptions{
			Action: gabbi.Compliant,
			Dupes:  dupes,
			Ident:  s.ident(),
		})

		if errors.Is(signErr, gabbi.ErrConfigOutdated) && !retriedConfig && s.refData != nil {
			_ = gz.Close()
			tx.Rollback()
			retriedConfig = true
			if syncErr := s.refreshConfig(ctx); syncErr != nil {
				return UploadReport{}, "", activeCfg, syncErr
			}
			newCfg, loadErr := s.loadConfig(ctx)
			if loadErr != nil {
				return UploadReport{}, "", activeCfg, loadErr
			}
			activeCfg = newCfg
			continue
		}

		if errors.Is(signErr, gabbi.ErrNoQSOs) {
			_ = gz.Close()
			tx.Rollback()
			return UploadReport{
				Duplicates: signRep.Duplicates,
				Errors:     signRep.Failed + signRep.OutOfRange,
			}, "", activeCfg, nil
		}

		if signErr != nil || !signRep.Commit {
			_ = gz.Close()
			tx.Rollback()
			if signErr == nil {
				signErr = errors.New("signing did not commit")
			}
			return UploadReport{
				Duplicates: signRep.Duplicates,
				Errors:     signRep.Failed + signRep.OutOfRange,
			}, "", activeCfg, fmt.Errorf("lotw: sign QSOs for %s: %w", st.Call, signErr)
		}

		if err := gz.Close(); err != nil {
			tx.Rollback()
			return UploadReport{}, "", activeCfg, fmt.Errorf("lotw: finalize gzip stream: %w", err)
		}

		filename := fmt.Sprintf("signalbook-%s.tq8", strings.ToLower(strings.ReplaceAll(st.Call, "/", "-")))
		uploadRes, uploadErr := s.client.Upload(ctx, bytes.NewReader(tq8Buf.Bytes()), filename, service.LogUpload)
		if uploadErr != nil {
			tx.Rollback()
			if certID != "" {
				s.recordCertUploadError(ctx, certID, formatLoTWUploadError(uploadErr))
			}
			return UploadReport{
				Duplicates: signRep.Duplicates,
				Errors:     signRep.Failed + signRep.OutOfRange,
			}, "", activeCfg, fmt.Errorf("lotw: upload tq8 for %s: %w", st.Call, uploadErr)
		}

		now := time.Now().UTC()
		signedIDs := make([]string, 0, signRep.Signed)
		for _, res := range signRep.Results {
			if res.Outcome == gabbi.Signed && res.Index >= 0 && res.Index < len(groupQSOs) {
				signedIDs = append(signedIDs, groupQSOs[res.Index].ID)
			}
		}

		if len(signedIDs) > 0 {
			if err := tx.Model(&model.QSO{}).
				Where("id IN ?", signedIDs).
				Updates(map[string]any{
					"lotw_qsl_sent":      adif.QSLSentYes,
					"lotw_qsl_sent_date": &now,
					"updated_at":         now,
				}).Error; err != nil {
				tx.Rollback()
				return UploadReport{}, "", activeCfg, fmt.Errorf("lotw: mark QSOs uploaded: %w", err)
			}
		}

		if certID != "" {
			if err := tx.Model(&model.LoTWCert{}).
				Where("id = ?", certID).
				Updates(map[string]any{
					"last_upload_at":     &now,
					"last_upload_status": uploadRes.Message,
					"updated_at":         now,
				}).Error; err != nil {
				tx.Rollback()
				return UploadReport{}, "", activeCfg, fmt.Errorf("lotw: update cert upload status: %w", err)
			}
		}

		if err := tx.Commit().Error; err != nil {
			return UploadReport{}, "", activeCfg, fmt.Errorf("lotw: commit upload tx: %w", err)
		}

		return UploadReport{
			Signed:     signRep.Signed,
			Duplicates: signRep.Duplicates,
			Errors:     signRep.Failed + signRep.OutOfRange,
		}, uploadRes.Message, activeCfg, nil
	}
}

// DownloadConfirmations fetches QSL records from LoTW for logbookID's linked
// provider account, matches existing local QSOs within +/-15 minutes on
// (call, band, main_mode, station_callsign), and updates lotw_qsl_sent/rcvd
// without creating new QSOs or overwriting user-entered fields.
//
// Routine runs (fullReconcile=false) query qso_qsl=yes bounded by link.LastSyncAt
// (or the earliest QSO in the logbook when never synced). Explicit one-time
// reconciliation (fullReconcile=true) queries qso_qsl=no bounded by the earliest
// QSO date in the logbook and logbook callsign so already-uploaded QSOs are marked sent.
func (s *Service) DownloadConfirmations(ctx context.Context, logbookID string, fullReconcile bool) (DownloadReport, error) {
	start := time.Now()
	logbookID = strings.TrimSpace(logbookID)
	if logbookID == "" {
		return DownloadReport{}, fmt.Errorf("%w: logbook_id is required", ErrInvalidInput)
	}

	var link model.LogbookProviderLink
	err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND provider = ?", logbookID, "lotw").
		First(&link).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return DownloadReport{}, ErrNoProviderAccount
		}
		return DownloadReport{}, fmt.Errorf("lotw: load provider link: %w", err)
	}

	var acct model.ProviderAccount
	err = s.db.WithContext(ctx).
		Where("id = ?", link.ProviderAccountID).
		First(&acct).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return DownloadReport{}, ErrNoProviderAccount
		}
		return DownloadReport{}, fmt.Errorf("lotw: load provider account: %w", err)
	}
	if acct.Disabled {
		reason := strings.TrimSpace(acct.DisabledReason)
		if reason == "" {
			reason = "account disabled after authentication failure"
		}
		return DownloadReport{}, fmt.Errorf("%w: %s (update credentials in Settings)", ErrAccountDisabled, reason)
	}
	if strings.TrimSpace(acct.Username) == "" || acct.Secret == "" {
		return DownloadReport{}, fmt.Errorf("%w: missing LoTW login credentials", ErrNoProviderAccount)
	}

	var lb model.Logbook
	_ = s.db.WithContext(ctx).Select("callsign").Where("id = ?", logbookID).First(&lb).Error

	var earliestQSO struct {
		MinStart *time.Time
	}
	_ = s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Select("MIN(qso_start) AS min_start").
		Where("logbook_id = ?", logbookID).
		Scan(&earliestQSO).Error

	qslOnly := !fullReconcile
	query := service.ReportQuery{
		Login:     strings.TrimSpace(acct.Username),
		Password:  acct.Secret,
		QSLOnly:   &qslOnly,
		OwnCall:   strings.ToUpper(strings.TrimSpace(lb.Callsign)),
		QSLDetail: true,
		MyDetail:  true,
		WithOwn:   true,
	}
	if fullReconcile {
		if earliestQSO.MinStart != nil && !earliestQSO.MinStart.IsZero() {
			query.StartDate = earliestQSO.MinStart.UTC().Add(-24 * time.Hour)
		}
	} else {
		switch {
		case link.LastDownloadAt != nil && !link.LastDownloadAt.IsZero():
			query.QSLSince = link.LastDownloadAt.UTC()
		case link.LastSyncAt != nil && !link.LastSyncAt.IsZero():
			query.QSLSince = link.LastSyncAt.UTC()
		case earliestQSO.MinStart != nil && !earliestQSO.MinStart.IsZero():
			query.QSLSince = earliestQSO.MinStart.UTC().Add(-24 * time.Hour)
		}
	}

	rc, err := s.client.Confirmations(ctx, query)
	if err != nil {
		if errors.Is(err, service.ErrBadLogin) {
			now := time.Now().UTC()
			reason := "LoTW username or password rejected"
			if dbErr := s.db.WithContext(ctx).
				Model(&model.ProviderAccount{}).
				Where("id = ?", acct.ID).
				Select("disabled", "disabled_reason", "disabled_at", "updated_at").
				Updates(map[string]any{
					"disabled":        true,
					"disabled_reason": reason,
					"disabled_at":     &now,
					"updated_at":      now,
				}).Error; dbErr != nil {
				s.logger.WarnContext(ctx, "failed to disable LoTW provider account after bad login",
					"account_id", acct.ID,
					"error", dbErr,
				)
			}
			s.logger.WarnContext(ctx, "auto-disabled LoTW provider account after bad login",
				"account_id", acct.ID,
				"logbook_id", logbookID,
			)
		}
		s.recordLinkDownloadError(ctx, link.ID, formatLoTWDownloadError(err))
		return DownloadReport{}, fmt.Errorf("lotw: download confirmations: %w", err)
	}
	defer func() {
		if closeErr := rc.Close(); closeErr != nil {
			s.logger.WarnContext(ctx, "failed to close LoTW confirmation stream", "error", closeErr)
		}
	}()

	reader := adif.NewReader(rc)
	now := time.Now().UTC()
	var report DownloadReport

	for {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		rec, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			s.recordLinkDownloadError(ctx, link.ID, fmt.Sprintf("LoTW ADIF parse error: %v", err))
			return report, fmt.Errorf("lotw: parse confirmation ADIF: %w", err)
		}

		report.Total++
		confirmed, reconciled, matchErr := s.applyConfirmation(ctx, logbookID, rec, now)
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
			report.Unmatched++
		}
	}

	if !reader.HasMarker("APP_LOTW_EOF") {
		const truncMsg = "LoTW confirmation stream truncated (missing APP_LoTW_EOF)"
		s.recordLinkDownloadError(ctx, link.ID, truncMsg)
		return report, errors.New("lotw: confirmation stream truncated: missing APP_LoTW_EOF")
	}

	header := reader.Header()
	watermark := now
	if t, ok := parseLoTWHeaderTime(header["APP_LOTW_LASTQSL"]); ok {
		watermark = t
	} else if t, ok := parseLoTWHeaderTime(header["APP_LOTW_LASTQSORX"]); ok {
		watermark = t
	}

	syncMsg := fmt.Sprintf("downloaded %d LoTW records (%d confirmed, %d marked sent, %d unmatched)", report.Total, report.Confirmed, report.Reconciled, report.Unmatched)
	if err := s.db.WithContext(ctx).
		Model(&model.LogbookProviderLink{}).
		Where("id = ?", link.ID).
		Updates(map[string]any{
			"last_download_at": &watermark,
			"last_sync_at":     &watermark,
			"last_sync_result": syncMsg,
			"updated_at":       now,
		}).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to update LoTW provider link sync state",
			"link_id", link.ID,
			"error", err,
		)
	}

	s.logger.InfoContext(ctx, "downloaded LoTW confirmations",
		"logbook_id", logbookID,
		"total", report.Total,
		"confirmed", report.Confirmed,
		"unmatched", report.Unmatched,
		"duration", time.Since(start),
	)
	return report, nil
}

func (s *Service) applyConfirmation(
	ctx context.Context,
	logbookID string,
	rec adif.Record,
	now time.Time,
) (confirmed bool, reconciled bool, err error) {
	qslRcvd := strings.TrimSpace(rec.Fields["QSL_RCVD"])
	isConfirmed := adif.IsQSLConfirmed(qslRcvd)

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

	mode := strings.TrimSpace(rec.Fields["MODE"])
	if mode == "" {
		mode = strings.TrimSpace(rec.Fields["APP_LOTW_MODE"])
	}
	submode := strings.TrimSpace(rec.Fields["SUBMODE"])
	mainMode := adif.MainMode(mode, submode)
	modeGroup := strings.ToUpper(strings.TrimSpace(rec.Fields["APP_LOTW_MODEGROUP"]))
	if modeGroup == "" {
		modeGroup = adif.LoTWModeGroup(mode, submode)
	}
	if mainMode == "" && modeGroup == "" {
		return false, false, nil
	}

	qsoTime, ok := parseADIFDateTime(rec.Fields["QSO_DATE"], rec.Fields["TIME_ON"])
	if !ok {
		return false, false, nil
	}

	stationCall := callsign.ParseCallsign(rec.Fields["STATION_CALLSIGN"]).Normalized
	windowStart := qsoTime.Add(-dedupeWindow)
	windowEnd := qsoTime.Add(dedupeWindow)

	baseQuery := func() *gorm.DB {
		q := s.db.WithContext(ctx).
			Where(map[string]any{"call": call}).
			Where(
				"logbook_id = ? AND band = ? AND qso_start >= ? AND qso_start <= ?",
				logbookID, band, windowStart, windowEnd,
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
		return q
	}

	var (
		existing model.QSO
		matched  bool
	)
	if mainMode != "" {
		err = baseQuery().Where("main_mode = ?", mainMode).Order("qso_start ASC, id ASC").First(&existing).Error
		if err == nil {
			matched = true
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, false, fmt.Errorf("lotw: match confirmation QSO: %w", err)
		}
	}
	if !matched && modeGroup != "" {
		var candidates []model.QSO
		if err = baseQuery().Order("qso_start ASC, id ASC").Find(&candidates).Error; err != nil {
			return false, false, fmt.Errorf("lotw: match confirmation QSO by mode group: %w", err)
		}
		for _, cand := range candidates {
			candGroup := adif.LoTWModeGroup(cand.Mode, cand.Submode)
			if candGroup == "" {
				candGroup = adif.LoTWModeGroup(cand.MainMode, "")
			}
			if candGroup == modeGroup {
				existing = cand
				matched = true
				break
			}
		}
	}
	if !matched {
		return false, false, nil
	}

	updates := map[string]any{}
	if existing.LoTWQSLSent != adif.QSLSentYes {
		updates["lotw_qsl_sent"] = adif.QSLSentYes
		if existing.LoTWQSLSentDate == nil {
			sentDate := now
			updates["lotw_qsl_sent_date"] = &sentDate
		}
		reconciled = true
	}

	if isConfirmed {
		rcvdDate := parseADIFDate(rec.Fields["QSLRDATE"])
		if rcvdDate.IsZero() {
			rcvdDate = now
		}
		updates["lotw_qsl_rcvd"] = adif.QSLRcvdYes
		if existing.LoTWQSLRcvdDate == nil || existing.LoTWQSLRcvd != adif.QSLRcvdYes {
			updates["lotw_qsl_rcvd_date"] = &rcvdDate
		}
		confirmed = true
	}

	if len(updates) == 0 {
		return isConfirmed, false, nil
	}
	updates["updated_at"] = now

	if err := s.db.WithContext(ctx).
		Model(&model.QSO{}).
		Where("id = ? AND logbook_id = ?", existing.ID, logbookID).
		Updates(updates).Error; err != nil {
		return false, false, fmt.Errorf("lotw: update QSO confirmation: %w", err)
	}
	return confirmed, reconciled, nil
}

func buildGabbiStation(cfg *gabbi.Config, loc model.StationLocation, sample model.QSO) gabbi.Station {
	call := strings.ToUpper(strings.TrimSpace(loc.StationCallsign))
	if call == "" {
		call = strings.ToUpper(strings.TrimSpace(sample.StationCallsign))
	}
	dxcc := loc.DXCC
	if dxcc == 0 {
		dxcc = sample.MyDXCC
	}
	grid := strings.TrimSpace(loc.Gridsquare)
	if grid == "" {
		grid = strings.TrimSpace(sample.MyGridsquare)
	}
	iota := strings.ToUpper(strings.TrimSpace(loc.IOTA))
	if iota == "" {
		iota = strings.ToUpper(strings.TrimSpace(sample.MyIOTA))
	}
	state := strings.ToUpper(strings.TrimSpace(loc.State))
	if state == "" {
		state = strings.ToUpper(strings.TrimSpace(sample.MyState))
	}
	county := strings.TrimSpace(loc.County)
	if county == "" {
		county = strings.TrimSpace(sample.MyCounty)
	}

	st := gabbi.Station{
		Call:       call,
		DXCC:       dxcc,
		GridSquare: grid,
		ITUZ:       loc.ITUZone,
		CQZ:        loc.CQZone,
		IOTA:       iota,
	}

	// Populate US_STATE and US_COUNTY for DXCC 291 (USA) when present and valid.
	if dxcc == 291 && state != "" {
		st.Fields = map[string]string{"US_STATE": state}
		if county != "" {
			if prefix := state + ","; strings.HasPrefix(strings.ToUpper(county), prefix) {
				county = strings.TrimSpace(county[len(prefix):])
			}
			if county != "" {
				st.Fields["US_COUNTY"] = county
				if cfg != nil && cfg.ValidateStation(st) != nil {
					delete(st.Fields, "US_COUNTY")
				}
			}
		}
		if cfg != nil && cfg.ValidateStation(st) != nil {
			delete(st.Fields, "US_STATE")
		}
	}

	return st
}

func toGabbiQSO(q model.QSO) gabbi.QSO {
	gq := gabbi.QSO{
		Call:     q.Call,
		Band:     strings.ToUpper(strings.TrimSpace(q.Band)),
		BandRX:   strings.ToUpper(strings.TrimSpace(q.RXBand)),
		Mode:     q.Mode,
		Submode:  q.Submode,
		PropMode: q.PropMode,
		SatName:  q.SatName,
		Time:     q.QSOStart.UTC(),
	}
	if q.FreqHz > 0 {
		gq.Freq = adif.FormatHzToMHz(q.FreqHz)
	}
	if q.RXFreqHz > 0 {
		gq.FreqRX = adif.FormatHzToMHz(q.RXFreqHz)
	}
	return gq
}

func matchCertID(certs []model.LoTWCert, callsign string, dxcc int) string {
	now := time.Now().UTC()
	eligible := func(c model.LoTWCert) bool {
		if strings.EqualFold(c.Status, "superseded") {
			return false
		}
		if !c.NotAfter.IsZero() && c.NotAfter.Before(now) {
			return false
		}
		return true
	}
	for _, c := range certs {
		if !eligible(c) {
			continue
		}
		if strings.EqualFold(c.Callsign, callsign) && (dxcc == 0 || c.DXCC == dxcc) {
			return c.ID
		}
	}
	for _, c := range certs {
		if !eligible(c) {
			continue
		}
		if strings.EqualFold(c.Callsign, callsign) {
			return c.ID
		}
	}
	return ""
}

func parseADIFDateTime(dateStr, timeStr string) (time.Time, bool) {
	d := strings.TrimSpace(dateStr)
	if len(d) != 8 {
		return time.Time{}, false
	}
	t := strings.TrimSpace(timeStr)
	switch len(t) {
	case 4:
		t += "00"
	case 6:
	default:
		return time.Time{}, false
	}
	parsed, err := time.Parse("20060102150405", d+t)
	if err != nil {
		return time.Time{}, false
	}
	return parsed.UTC(), true
}

func parseADIFDate(dateStr string) time.Time {
	d := strings.TrimSpace(dateStr)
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

func parseLoTWHeaderTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05",
		time.RFC3339,
		"2006-01-02",
		"20060102 150405",
		"20060102150405",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

func formatLoTWUploadError(err error) string {
	var rej *service.RejectedError
	if errors.As(err, &rej) && strings.TrimSpace(rej.Message) != "" {
		return strings.TrimSpace(rej.Message)
	}
	if errors.Is(err, service.ErrRateLimited) {
		return "LoTW rate limit reached; retry scheduled"
	}
	return err.Error()
}

func formatLoTWDownloadError(err error) string {
	if errors.Is(err, service.ErrBadLogin) {
		return "LoTW username or password rejected"
	}
	if errors.Is(err, service.ErrRateLimited) {
		return "LoTW rate limit reached; retry scheduled"
	}
	return err.Error()
}

func (s *Service) recordCertUploadError(ctx context.Context, certID, status string) {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	now := time.Now().UTC()
	if err := s.db.WithContext(persistCtx).
		Model(&model.LoTWCert{}).
		Where("id = ?", certID).
		Updates(map[string]any{
			"last_upload_status": status,
			"updated_at":         now,
		}).Error; err != nil {
		s.logger.WarnContext(persistCtx, "failed to record LoTW cert upload error",
			"cert_id", certID,
			"error", err,
		)
	}
}

func (s *Service) recordLinkDownloadError(ctx context.Context, linkID, result string) {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	now := time.Now().UTC()
	if err := s.db.WithContext(persistCtx).
		Model(&model.LogbookProviderLink{}).
		Where("id = ?", linkID).
		Updates(map[string]any{
			"last_sync_result": result,
			"updated_at":       now,
		}).Error; err != nil {
		s.logger.WarnContext(persistCtx, "failed to record LoTW download error",
			"link_id", linkID,
			"error", err,
		)
	}
}
