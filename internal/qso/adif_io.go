package qso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	exportBatchSize = 500
	adifProgramID   = "Signal Book"
)

// ImportOptions configures optional behavior for ADIF imports.
type ImportOptions struct {
	MarkUploaded   []string
	ImporterUserID string
	SkipDedupe     bool
}

// ImportReport summarizes the outcome of an ADIF import run.
type ImportReport struct {
	Added   int      `json:"added"`
	Merged  int      `json:"merged"`
	Skipped int      `json:"skipped"`
	Errors  []string `json:"errors,omitempty"`
}

// ImportADIF streams ADIF 3.1.8 records from r, maps each record into a
// model.QSO (preserving unmapped and APP_* tags in ExtraADIF JSON), and routes
// every record through Service.Upsert.
func (s *Service) ImportADIF(
	ctx context.Context,
	logbookID, locationID, operatorCallsign string,
	r io.Reader,
	opts ImportOptions,
) (ImportReport, error) {
	var report ImportReport
	catalog, err := LoadEquipmentCatalog(ctx, s.db, opts.ImporterUserID, logbookID)
	if err != nil {
		return report, fmt.Errorf("qso: load equipment catalog: %w", err)
	}

	reader := adif.NewReader(r)

	recordNum := 0
	for {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		rec, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return report, nil
		}
		if err != nil {
			return report, fmt.Errorf("qso: read adif record %d: %w", recordNum+1, err)
		}
		recordNum++

		q, err := mapADIFRecord(rec, logbookID, locationID, operatorCallsign)
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("record %d: %v", recordNum, err))
			continue
		}
		applyMarkUploaded(&q, opts.MarkUploaded)
		if q.RadioID == nil && q.MyRig != "" {
			q.RadioID = catalog.MatchRadio(q.MyRig)
		}
		if q.AntennaID == nil && q.MyAntenna != "" {
			q.AntennaID = catalog.MatchAntenna(q.MyAntenna)
		}

		_, action, err := s.Upsert(ctx, &q, UpsertOptions{
			SkipLocationEquipmentDefaults: true,
			SkipDedupe:                    opts.SkipDedupe,
		})
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("record %d (%s): %v", recordNum, q.Call, err))
			continue
		}

		switch action {
		case ActionAdded:
			report.Added++
		case ActionMerged:
			report.Merged++
		case ActionSkipped:
			report.Skipped++
		}
	}
}

func applyMarkUploaded(q *model.QSO, services []string) {
	if q == nil || len(services) == 0 {
		return
	}
	markIfUnset := func(field *string) {
		v := strings.TrimSpace(*field)
		if v == "" || strings.EqualFold(v, adif.QSLSentNo) {
			*field = adif.QSLSentYes
		}
	}
	for _, raw := range services {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "lotw":
			markIfUnset(&q.LoTWQSLSent)
		case "eqsl":
			markIfUnset(&q.EQSLQSLSent)
		case "qrz":
			markIfUnset(&q.QRZUploadStatus)
		case "clublog":
			markIfUnset(&q.ClubLogUploadStatus)
		case "hrdlog":
			markIfUnset(&q.HRDLogUploadStatus)
		case "dcl":
			markIfUnset(&q.DCLQSLSent)
		}
	}
}

// ExportADIF streams QSOs matching scope in keyset batches and writes ADIF 3.1.8
// records to w. The optional [Start, End) time range is half-open: Start is
// inclusive and End is exclusive.
func (s *Service) ExportADIF(
	ctx context.Context,
	scope model.QSOScope,
	w io.Writer,
	programVersion string,
) (int, error) {
	cleanIDs := make([]string, 0, len(scope.LogbookIDs))
	seen := make(map[string]struct{}, len(scope.LogbookIDs))
	for _, raw := range scope.LogbookIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleanIDs = append(cleanIDs, id)
	}
	if len(cleanIDs) == 0 {
		return 0, fmt.Errorf("%w: logbook_id is required", ErrInvalidInput)
	}

	locID := strings.TrimSpace(scope.StationLocationID)
	stationCall := strings.ToUpper(strings.TrimSpace(scope.StationCallsign))

	writer := adif.NewWriter(w)
	if err := writer.WriteHeader(adifProgramID, programVersion); err != nil {
		return 0, fmt.Errorf("qso: export adif header: %w", err)
	}

	exported := 0
	var cursorTime *time.Time
	var cursorID string

	for {
		if err := ctx.Err(); err != nil {
			return exported, err
		}

		query := s.db.WithContext(ctx).Model(&model.QSO{}).Where("logbook_id IN ?", cleanIDs)
		if locID != "" {
			query = query.Where("station_location_id = ?", locID)
		}
		if stationCall != "" {
			query = query.Where("UPPER(station_callsign) = ?", stationCall)
		}
		if scope.Start != nil {
			// Half-open time range: start is inclusive (qso_start >= start), end is exclusive (qso_start < end).
			query = query.Where("qso_start >= ?", scope.Start.UTC())
		}
		if scope.End != nil {
			// Half-open time range: start is inclusive (qso_start >= start), end is exclusive (qso_start < end).
			query = query.Where("qso_start < ?", scope.End.UTC())
		}
		if cursorTime != nil && cursorID != "" {
			query = query.Where("(qso_start > ?) OR (qso_start = ? AND id > ?)", *cursorTime, *cursorTime, cursorID)
		}

		var batch []model.QSO
		if err := query.Order("qso_start ASC, id ASC").Limit(exportBatchSize).Find(&batch).Error; err != nil {
			return exported, fmt.Errorf("qso: export adif query: %w", err)
		}
		if len(batch) == 0 {
			return exported, nil
		}

		for i := range batch {
			fields, err := qsoToADIFFields(batch[i])
			if err != nil {
				return exported, fmt.Errorf("qso: marshal record %s: %w", batch[i].ID, err)
			}
			if err := writer.WriteRecord(fields); err != nil {
				return exported, fmt.Errorf("qso: write adif record %s: %w", batch[i].ID, err)
			}
			exported++
		}

		last := batch[len(batch)-1]
		t := last.QSOStart.UTC()
		cursorTime = &t
		cursorID = last.ID

		if len(batch) < exportBatchSize {
			return exported, nil
		}
	}
}

// ExportSelectedADIF writes only the specified QSO IDs within logbookID to w as ADIF 3.1.8.
func (s *Service) ExportSelectedADIF(
	ctx context.Context,
	logbookID string,
	qsoIDs []string,
	w io.Writer,
	programVersion string,
) (int, error) {
	logbookID = strings.TrimSpace(logbookID)
	if logbookID == "" {
		return 0, fmt.Errorf("%w: logbook_id is required", ErrInvalidInput)
	}
	cleanIDs := make([]string, 0, len(qsoIDs))
	seen := make(map[string]struct{}, len(qsoIDs))
	for _, raw := range qsoIDs {
		idStr := strings.TrimSpace(raw)
		if idStr == "" {
			continue
		}
		if _, dup := seen[idStr]; dup {
			continue
		}
		seen[idStr] = struct{}{}
		cleanIDs = append(cleanIDs, idStr)
	}
	if len(cleanIDs) == 0 {
		return 0, fmt.Errorf("%w: at least one QSO ID is required", ErrInvalidInput)
	}

	writer := adif.NewWriter(w)
	if err := writer.WriteHeader(adifProgramID, programVersion); err != nil {
		return 0, fmt.Errorf("qso: export selected adif header: %w", err)
	}

	var rows []model.QSO
	if err := s.db.WithContext(ctx).
		Where("logbook_id = ? AND id IN ?", logbookID, cleanIDs).
		Order("qso_start ASC, id ASC").
		Find(&rows).Error; err != nil {
		return 0, fmt.Errorf("qso: query selected QSOs for export: %w", err)
	}

	exported := 0
	for i := range rows {
		if err := ctx.Err(); err != nil {
			return exported, err
		}
		fields, err := qsoToADIFFields(rows[i])
		if err != nil {
			return exported, fmt.Errorf("qso: marshal record %s: %w", rows[i].ID, err)
		}
		if err := writer.WriteRecord(fields); err != nil {
			return exported, fmt.Errorf("qso: write adif record %s: %w", rows[i].ID, err)
		}
		exported++
	}
	return exported, nil
}

func mapADIFRecord(rec adif.Record, logbookID, locationID, operatorCallsign string) (model.QSO, error) {
	q := model.QSO{
		LogbookID:         logbookID,
		StationLocationID: locationID,
		Operator:          operatorCallsign,
	}

	var (
		qsoDate    string
		timeOn     string
		qsoDateOff string
		timeOff    string
		extra      = make(map[string]string)
	)

	for key, rawVal := range rec.Fields {
		val := strings.TrimSpace(rawVal)
		switch key {
		case "CALL":
			q.Call = val
		case "QSO_DATE":
			qsoDate = val
		case "TIME_ON":
			timeOn = val
		case "QSO_DATE_OFF":
			qsoDateOff = val
		case "TIME_OFF":
			timeOff = val
		case "BAND":
			q.Band = val
		case "FREQ":
			if val != "" {
				hz, err := adif.ParseMHzToHz(val)
				if err != nil {
					return model.QSO{}, fmt.Errorf("invalid FREQ %q: %w", val, err)
				}
				q.FreqHz = hz
			}
		case "BAND_RX":
			q.RXBand = val
		case "FREQ_RX":
			if val != "" {
				hz, err := adif.ParseMHzToHz(val)
				if err != nil {
					return model.QSO{}, fmt.Errorf("invalid FREQ_RX %q: %w", val, err)
				}
				q.RXFreqHz = hz
			}
		case "MODE":
			q.Mode = val
		case "SUBMODE":
			q.Submode = val
		case "RST_SENT":
			q.RSTSent = val
		case "RST_RCVD":
			q.RSTRcvd = val
		case "NAME":
			q.Name = val
		case "QTH":
			q.QTH = val
		case "GRIDSQUARE":
			q.Grid = val
		case "DXCC":
			if val != "" {
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil {
					return model.QSO{}, fmt.Errorf("invalid DXCC %q: %w", val, err)
				}
				q.DXCC = n
			}
		case "COUNTRY":
			q.Country = val
		case "CQZ":
			if val != "" {
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil {
					return model.QSO{}, fmt.Errorf("invalid CQZ %q: %w", val, err)
				}
				q.CQZone = n
			}
		case "ITUZ":
			if val != "" {
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil {
					return model.QSO{}, fmt.Errorf("invalid ITUZ %q: %w", val, err)
				}
				q.ITUZone = n
			}
		case "STATE":
			q.State = val
		case "CNTY":
			q.County = val
		case "IOTA":
			q.IOTA = val
		case "SOTA_REF":
			q.SOTARef = val
		case "POTA_REF":
			q.POTARef = val
		case "WWFF_REF":
			q.WWFFRef = val
		case "DARC_DOK":
			q.DOK = val
		case "PROP_MODE":
			q.PropMode = val
		case "SAT_NAME":
			q.SatName = val
		case "SAT_MODE":
			q.SatMode = val
		case "DISTANCE":
			if val != "" {
				d, err := parseADIFDistance(val)
				if err != nil {
					return model.QSO{}, fmt.Errorf("invalid DISTANCE %q: %w", val, err)
				}
				q.DistanceKm = d
			}
		case "COMMENT":
			q.Comment = rawVal
		case "NOTES":
			q.Notes = rawVal
		case "STATION_CALLSIGN":
			q.StationCallsign = val
		case "OPERATOR":
			if val != "" {
				q.Operator = val
			}
		case "MY_GRIDSQUARE":
			q.MyGridsquare = val
		case "MY_DXCC":
			if val != "" {
				n, err := strconv.Atoi(strings.TrimSpace(val))
				if err != nil {
					return model.QSO{}, fmt.Errorf("invalid MY_DXCC %q: %w", val, err)
				}
				q.MyDXCC = n
			}
		case "MY_STATE":
			q.MyState = val
		case "MY_CNTY":
			q.MyCounty = val
		case "MY_IOTA":
			q.MyIOTA = val
		case "MY_SOTA_REF":
			q.MySOTARef = val
		case "MY_POTA_REF":
			q.MyPOTARef = val
		case "MY_WWFF_REF":
			q.MyWWFFRef = val
		case "APP_EQSL_QTH_NICKNAME":
			q.EQSLQTHNickname = val
		case "MY_RIG":
			q.MyRig = val
		case "MY_ANTENNA":
			q.MyAntenna = val
		case "TX_PWR":
			if val != "" {
				if pwr, err := strconv.ParseFloat(val, 64); err == nil && pwr > 0 && !math.IsNaN(pwr) && !math.IsInf(pwr, 0) {
					q.TXPwr = pwr
				}
			}
		case "QSL_SENT":
			q.QSLSent = val
		case "QSL_SENT_VIA":
			via := strings.ToUpper(strings.TrimSpace(val))
			if len(via) > 4 {
				via = via[:4]
			}
			q.QSLSentVia = via
		case "QSL_RCVD":
			q.QSLRcvd = val
		case "QSLSDATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.QSLSentDate = t
			}
		case "QSLRDATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.QSLRcvdDate = t
			}
		case "QSLMSG":
			q.QSLMsgSent = rawVal
		case "QSLMSG_RCVD":
			q.QSLMsgRcvd = rawVal
		case "LOTW_QSL_SENT":
			q.LoTWQSLSent = val
		case "LOTW_QSL_RCVD":
			q.LoTWQSLRcvd = val
		case "LOTW_QSLSDATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.LoTWQSLSentDate = t
			}
		case "LOTW_QSLRDATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.LoTWQSLRcvdDate = t
			}
		case "EQSL_QSL_SENT":
			q.EQSLQSLSent = val
		case "EQSL_QSL_RCVD":
			q.EQSLQSLRcvd = val
		case "EQSL_QSLSDATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.EQSLQSLSentDate = t
			}
		case "EQSL_QSLRDATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.EQSLQSLRcvdDate = t
			}
		case "QRZCOM_QSO_UPLOAD_STATUS":
			q.QRZUploadStatus = val
		case "QRZCOM_QSO_UPLOAD_DATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.QRZUploadDate = t
			}
		case "APP_QRZLOG_STATUS":
			extra[key] = val
			switch strings.ToUpper(val) {
			case "C":
				q.QRZQSLRcvd = adif.QSLRcvdYes
			case "N":
				q.QRZQSLRcvd = adif.QSLRcvdNo
			}
		case "APP_QRZLOG_QSLDATE":
			extra[key] = val
			if t, err := parseADIFDatePtr(val); err == nil {
				q.QRZQSLRcvdDate = t
			}
		case "CLUBLOG_QSO_UPLOAD_STATUS":
			q.ClubLogUploadStatus = val
		case "CLUBLOG_QSO_UPLOAD_DATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.ClubLogUploadDate = t
			}
		case "HRDLOG_QSO_UPLOAD_STATUS":
			q.HRDLogUploadStatus = val
		case "HRDLOG_QSO_UPLOAD_DATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.HRDLogUploadDate = t
			}
		case "DCL_QSL_SENT":
			q.DCLQSLSent = val
		case "DCL_QSL_RCVD":
			q.DCLQSLRcvd = val
		case "DCL_QSLSDATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.DCLQSLSentDate = t
			}
		case "DCL_QSLRDATE":
			if t, err := parseADIFDatePtr(val); err == nil {
				q.DCLQSLRcvdDate = t
			}
		default:
			if rawVal != "" {
				extra[key] = rawVal
			}
		}
	}

	startTime, err := adif.ParseDateTime(qsoDate, timeOn)
	if err != nil {
		return model.QSO{}, err
	}
	q.QSOStart = startTime

	if timeOff != "" {
		endDate := qsoDateOff
		if endDate == "" {
			endDate = qsoDate
		}
		if endTime, err := adif.ParseDateTime(endDate, timeOff); err == nil {
			q.QSOEnd = &endTime
		}
	}

	// Clear received dates for unconfirmed services; some exporters emit
	// stale/inherited dates alongside N or R status codes.
	if !adif.IsQSLConfirmed(q.QSLRcvd) {
		q.QSLRcvdDate = nil
	}
	if !adif.IsQSLConfirmed(q.LoTWQSLRcvd) {
		q.LoTWQSLRcvdDate = nil
	}
	if !adif.IsQSLConfirmed(q.EQSLQSLRcvd) {
		q.EQSLQSLRcvdDate = nil
	}
	if !adif.IsQSLConfirmed(q.QRZQSLRcvd) {
		q.QRZQSLRcvdDate = nil
	}
	if !adif.IsQSLConfirmed(q.DCLQSLRcvd) {
		q.DCLQSLRcvdDate = nil
	}

	if len(extra) > 0 {
		b, err := json.Marshal(extra)
		if err != nil {
			return model.QSO{}, fmt.Errorf("marshal extra_adif: %w", err)
		}
		q.ExtraADIF = string(b)
	}

	return q, nil
}

func qsoToADIFFields(q model.QSO) (map[string]string, error) {
	fields := make(map[string]string, 48)

	if q.ExtraADIF != "" {
		if err := json.Unmarshal([]byte(q.ExtraADIF), &fields); err != nil {
			return nil, fmt.Errorf("unmarshal extra_adif: %w", err)
		}
	}

	setStr := func(k, v string) {
		if v != "" {
			fields[k] = v
		}
	}
	setInt := func(k string, v int) {
		if v > 0 {
			fields[k] = strconv.Itoa(v)
		}
	}
	setDate := func(k string, t *time.Time) {
		if t != nil {
			fields[k] = t.UTC().Format("20060102")
		}
	}

	qsoDate, timeOn := adif.FormatDateTime(q.QSOStart)
	setStr("CALL", q.Call)
	setStr("QSO_DATE", qsoDate)
	setStr("TIME_ON", timeOn)
	if q.QSOEnd != nil {
		endDate, timeOff := adif.FormatDateTime(*q.QSOEnd)
		setStr("QSO_DATE_OFF", endDate)
		setStr("TIME_OFF", timeOff)
	}

	setStr("BAND", q.Band)
	if q.FreqHz > 0 {
		fields["FREQ"] = adif.FormatHzToMHz(q.FreqHz)
	}
	setStr("BAND_RX", q.RXBand)
	if q.RXFreqHz > 0 {
		fields["FREQ_RX"] = adif.FormatHzToMHz(q.RXFreqHz)
	}

	setStr("MODE", q.Mode)
	setStr("SUBMODE", q.Submode)
	setStr("RST_SENT", q.RSTSent)
	setStr("RST_RCVD", q.RSTRcvd)
	setStr("NAME", q.Name)
	setStr("QTH", q.QTH)
	setStr("GRIDSQUARE", q.Grid)
	setInt("DXCC", q.DXCC)
	setStr("COUNTRY", q.Country)
	setInt("CQZ", q.CQZone)
	setInt("ITUZ", q.ITUZone)
	setStr("STATE", q.State)
	setStr("CNTY", q.County)
	setStr("IOTA", q.IOTA)
	setStr("SOTA_REF", q.SOTARef)
	setStr("POTA_REF", q.POTARef)
	setStr("WWFF_REF", q.WWFFRef)
	setStr("DARC_DOK", q.DOK)
	setStr("PROP_MODE", q.PropMode)
	setStr("SAT_NAME", q.SatName)
	setStr("SAT_MODE", q.SatMode)
	setInt("DISTANCE", q.DistanceKm)
	setStr("COMMENT", q.Comment)
	setStr("NOTES", q.Notes)

	setStr("STATION_CALLSIGN", q.StationCallsign)
	if q.Operator != "" {
		fields["OPERATOR"] = q.Operator
	}
	setStr("MY_GRIDSQUARE", q.MyGridsquare)
	setInt("MY_DXCC", q.MyDXCC)
	setStr("MY_STATE", q.MyState)
	setStr("MY_CNTY", q.MyCounty)
	setStr("MY_IOTA", q.MyIOTA)
	setStr("MY_SOTA_REF", q.MySOTARef)
	setStr("MY_POTA_REF", q.MyPOTARef)
	setStr("MY_WWFF_REF", q.MyWWFFRef)
	setStr("APP_EQSL_QTH_NICKNAME", q.EQSLQTHNickname)
	setStr("MY_RIG", q.MyRig)
	setStr("MY_ANTENNA", q.MyAntenna)
	if q.TXPwr > 0 {
		fields["TX_PWR"] = strconv.FormatFloat(q.TXPwr, 'f', -1, 64)
	}

	setStr("QSL_SENT", q.QSLSent)
	setStr("QSL_SENT_VIA", q.QSLSentVia)
	setStr("QSL_RCVD", q.QSLRcvd)
	setDate("QSLSDATE", q.QSLSentDate)
	setDate("QSLRDATE", q.QSLRcvdDate)
	setStr("QSLMSG", q.QSLMsgSent)
	setStr("QSLMSG_RCVD", q.QSLMsgRcvd)

	setStr("LOTW_QSL_SENT", q.LoTWQSLSent)
	setStr("LOTW_QSL_RCVD", q.LoTWQSLRcvd)
	setDate("LOTW_QSLSDATE", q.LoTWQSLSentDate)
	setDate("LOTW_QSLRDATE", q.LoTWQSLRcvdDate)

	setStr("EQSL_QSL_SENT", q.EQSLQSLSent)
	setStr("EQSL_QSL_RCVD", q.EQSLQSLRcvd)
	setDate("EQSL_QSLSDATE", q.EQSLQSLSentDate)
	setDate("EQSL_QSLRDATE", q.EQSLQSLRcvdDate)

	setStr("QRZCOM_QSO_UPLOAD_STATUS", q.QRZUploadStatus)
	setDate("QRZCOM_QSO_UPLOAD_DATE", q.QRZUploadDate)
	if adif.IsQSLConfirmed(q.QRZQSLRcvd) {
		fields["APP_QRZLOG_STATUS"] = "C"
		setDate("APP_QRZLOG_QSLDATE", q.QRZQSLRcvdDate)
	}

	setStr("CLUBLOG_QSO_UPLOAD_STATUS", q.ClubLogUploadStatus)
	setDate("CLUBLOG_QSO_UPLOAD_DATE", q.ClubLogUploadDate)

	setStr("HRDLOG_QSO_UPLOAD_STATUS", q.HRDLogUploadStatus)
	setDate("HRDLOG_QSO_UPLOAD_DATE", q.HRDLogUploadDate)

	setStr("DCL_QSL_SENT", q.DCLQSLSent)
	setStr("DCL_QSL_RCVD", q.DCLQSLRcvd)
	setDate("DCL_QSLSDATE", q.DCLQSLSentDate)
	setDate("DCL_QSLRDATE", q.DCLQSLRcvdDate)

	return fields, nil
}

func parseADIFDistance(s string) (int, error) {
	s = strings.TrimSpace(s)
	if n, err := strconv.Atoi(s); err == nil {
		return n, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	return int(math.Round(f)), nil
}

func parseADIFDatePtr(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation("20060102", s, time.UTC)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
