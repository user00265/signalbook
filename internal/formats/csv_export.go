package formats

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/store/model"
)

const exportBatchSize = 500

var (
	// ErrInvalidExportInput reports missing or invalid export parameters.
	ErrInvalidExportInput = errors.New("formats: invalid export input")

	// ErrInvalidVariant reports an unsupported CSV export variant.
	ErrInvalidVariant = errors.New("formats: invalid csv variant")
)

var standardCSVHeader = []string{
	"date_utc",
	"time_utc",
	"call",
	"band",
	"freq_mhz",
	"mode",
	"submode",
	"rst_sent",
	"rst_rcvd",
	"grid",
	"dxcc",
	"country",
	"state",
	"pota_ref",
	"sota_ref",
	"iota",
	"qsl_sent",
	"qsl_rcvd",
	"lotw_qsl_sent",
	"lotw_qsl_rcvd",
	"eqsl_qsl_sent",
	"eqsl_qsl_rcvd",
	"station_callsign",
	"operator",
	"comment",
}

// ExportCSV streams QSOs matching scope in keyset batches and writes CSV rows
// to w. Supported variants are "standard" (default when empty) and "sota"
// (SOTA CSV v2). The [Start, End) time range is half-open: Start is inclusive
// and End is exclusive.
func ExportCSV(
	ctx context.Context,
	db *gorm.DB,
	scope model.QSOScope,
	variant string,
	w io.Writer,
) (int, error) {
	if w == nil {
		return 0, fmt.Errorf("%w: nil writer", ErrInvalidExportInput)
	}

	v := strings.ToLower(strings.TrimSpace(variant))
	if v == "" {
		v = "standard"
	}
	if v != "standard" && v != "sota" {
		return 0, fmt.Errorf("%w: %q", ErrInvalidVariant, variant)
	}

	cw := csv.NewWriter(w)
	if v == "standard" {
		if err := cw.Write(standardCSVHeader); err != nil {
			return 0, fmt.Errorf("formats: write csv header: %w", err)
		}
	}

	count, err := forEachQSO(ctx, db, scope, nil, func(q model.QSO) error {
		var row []string
		if v == "sota" {
			row = formatSOTACSVRow(q)
		} else {
			row = formatStandardCSVRow(q)
		}
		if err := cw.Write(row); err != nil {
			return fmt.Errorf("formats: write csv row %s: %w", q.ID, err)
		}
		return nil
	})
	if err != nil {
		return count, err
	}

	cw.Flush()
	if err := cw.Error(); err != nil {
		return count, fmt.Errorf("formats: flush csv: %w", err)
	}
	return count, nil
}

func formatStandardCSVRow(q model.QSO) []string {
	t := q.QSOStart.UTC()
	freq := ""
	if q.FreqHz > 0 {
		freq = adif.FormatHzToMHz(q.FreqHz)
	}
	dxcc := ""
	if q.DXCC > 0 {
		dxcc = strconv.Itoa(q.DXCC)
	}

	return []string{
		t.Format("2006-01-02"),
		t.Format("15:04:05"),
		q.Call,
		q.Band,
		freq,
		q.Mode,
		q.Submode,
		q.RSTSent,
		q.RSTRcvd,
		q.Grid,
		dxcc,
		q.Country,
		q.State,
		q.POTARef,
		q.SOTARef,
		q.IOTA,
		q.QSLSent,
		q.QSLRcvd,
		q.LoTWQSLSent,
		q.LoTWQSLRcvd,
		q.EQSLQSLSent,
		q.EQSLQSLRcvd,
		q.StationCallsign,
		q.Operator,
		q.Comment,
	}
}

// formatSOTACSVRow formats a QSO in SOTA CSV v2 format:
// V2,MyCall,MySummit,Date,Time,Freq,Mode,HisCall,HisSummit,Notes
func formatSOTACSVRow(q model.QSO) []string {
	t := q.QSOStart.UTC()
	freq := q.Band
	if q.FreqHz > 0 {
		freq = adif.FormatHzToMHz(q.FreqHz) + "MHz"
	}

	return []string{
		"V2",
		q.StationCallsign,
		q.MySOTARef,
		t.Format("02/01/06"),
		t.Format("1504"),
		freq,
		sotaMode(q.Mode, q.Submode),
		q.Call,
		q.SOTARef,
		q.Comment,
	}
}

func sotaMode(mode, submode string) string {
	switch adif.MainMode(mode, submode) {
	case "CW":
		return "CW"
	case "SSB":
		return "SSB"
	case "FM":
		return "FM"
	case "AM":
		return "AM"
	case "DIGITALVOICE":
		return "DV"
	default:
		return "DATA"
	}
}

func normalizeLogbookIDs(logbookIDs []string) []string {
	clean := make([]string, 0, len(logbookIDs))
	seen := make(map[string]struct{}, len(logbookIDs))
	for _, raw := range logbookIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	return clean
}

// forEachQSO streams QSOs matching scope in keyset order (qso_start ASC, id ASC)
// over the half-open [Start, End) time range, calling fn for each row.
func forEachQSO(
	ctx context.Context,
	db *gorm.DB,
	scope model.QSOScope,
	extraWhere func(*gorm.DB) *gorm.DB,
	fn func(model.QSO) error,
) (int, error) {
	if db == nil {
		return 0, fmt.Errorf("%w: nil database", ErrInvalidExportInput)
	}
	cleanIDs := normalizeLogbookIDs(scope.LogbookIDs)
	if len(cleanIDs) == 0 {
		return 0, fmt.Errorf("%w: logbook_id is required", ErrInvalidExportInput)
	}

	locID := strings.TrimSpace(scope.StationLocationID)
	stationCall := strings.ToUpper(strings.TrimSpace(scope.StationCallsign))

	var (
		processed  int
		cursorTime *time.Time
		cursorID   string
	)

	for {
		if err := ctx.Err(); err != nil {
			return processed, err
		}

		query := db.WithContext(ctx).Model(&model.QSO{}).Where("logbook_id IN ?", cleanIDs)
		if locID != "" {
			query = query.Where("station_location_id = ?", locID)
		}
		if stationCall != "" {
			query = query.Where("UPPER(station_callsign) = ?", stationCall)
		}
		if extraWhere != nil {
			query = extraWhere(query)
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
			return processed, fmt.Errorf("formats: query qsos: %w", err)
		}
		if len(batch) == 0 {
			return processed, nil
		}

		for i := range batch {
			if err := fn(batch[i]); err != nil {
				return processed, err
			}
			processed++
		}

		last := batch[len(batch)-1]
		t := last.QSOStart.UTC()
		cursorTime = &t
		cursorID = last.ID

		if len(batch) < exportBatchSize {
			return processed, nil
		}
	}
}
