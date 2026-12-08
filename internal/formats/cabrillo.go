package formats

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/store/model"
)

const hzPerKHz int64 = 1000

// CabrilloOptions configures Cabrillo 3.0 header metadata for contest log export.
type CabrilloOptions struct {
	Contest             string
	Callsign            string
	CategoryOperator    string
	CategoryAssisted    string
	CategoryBand        string
	CategoryPower       string
	CategoryMode        string
	CategoryTransmitter string
	Location            string
	Operators           string
	Club                string
	Name                string
	Email               string
	Soapbox             string
}

// ExportCabrillo streams QSOs matching scope in keyset order over the half-open
// [Start, End) UTC time range and writes a Cabrillo 3.0 log to w.
func ExportCabrillo(
	ctx context.Context,
	db *gorm.DB,
	scope model.QSOScope,
	opts CabrilloOptions,
	w io.Writer,
) (int, error) {
	if w == nil {
		return 0, fmt.Errorf("%w: nil writer", ErrInvalidExportInput)
	}
	if db == nil {
		return 0, fmt.Errorf("%w: nil database", ErrInvalidExportInput)
	}
	cleanIDs := normalizeLogbookIDs(scope.LogbookIDs)
	if len(cleanIDs) == 0 {
		return 0, fmt.Errorf("%w: logbook_id is required", ErrInvalidExportInput)
	}
	scope.LogbookIDs = cleanIDs

	callsign := strings.ToUpper(sanitizeCabrilloValue(opts.Callsign))
	if callsign == "" {
		callsign = strings.ToUpper(sanitizeCabrilloValue(scope.StationCallsign))
	}
	if callsign == "" {
		var lb model.Logbook
		err := db.WithContext(ctx).Select("callsign").Where("id = ?", cleanIDs[0]).First(&lb).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, fmt.Errorf("formats: load logbook callsign: %w", err)
		}
		callsign = strings.ToUpper(sanitizeCabrilloValue(lb.Callsign))
	}

	bw := bufio.NewWriter(w)
	if err := writeCabrilloHeader(bw, callsign, opts); err != nil {
		return 0, fmt.Errorf("formats: write cabrillo header: %w", err)
	}

	count, err := forEachQSO(ctx, db, scope, nil, func(q model.QSO) error {
		line := formatCabrilloQSO(q, callsign)
		if _, writeErr := bw.WriteString(line + "\n"); writeErr != nil {
			return fmt.Errorf("formats: write cabrillo qso %s: %w", q.ID, writeErr)
		}
		return nil
	})
	if err != nil {
		return count, err
	}

	if _, err := bw.WriteString("END-OF-LOG:\n"); err != nil {
		return count, fmt.Errorf("formats: write cabrillo footer: %w", err)
	}
	if err := bw.Flush(); err != nil {
		return count, fmt.Errorf("formats: flush cabrillo: %w", err)
	}
	return count, nil
}

func writeCabrilloHeader(bw *bufio.Writer, callsign string, opts CabrilloOptions) error {
	lines := []struct {
		tag   string
		value string
		upper bool
	}{
		{tag: "START-OF-LOG", value: "3.0"},
		{tag: "CREATED-BY", value: "Signal Book"},
		{tag: "CONTEST", value: opts.Contest, upper: true},
		{tag: "CALLSIGN", value: callsign, upper: true},
		{tag: "CATEGORY-OPERATOR", value: opts.CategoryOperator, upper: true},
		{tag: "CATEGORY-ASSISTED", value: opts.CategoryAssisted, upper: true},
		{tag: "CATEGORY-BAND", value: opts.CategoryBand, upper: true},
		{tag: "CATEGORY-POWER", value: opts.CategoryPower, upper: true},
		{tag: "CATEGORY-MODE", value: opts.CategoryMode, upper: true},
		{tag: "CATEGORY-TRANSMITTER", value: opts.CategoryTransmitter, upper: true},
		{tag: "LOCATION", value: opts.Location, upper: true},
		{tag: "OPERATORS", value: opts.Operators, upper: true},
		{tag: "CLUB", value: opts.Club},
		{tag: "NAME", value: opts.Name},
		{tag: "EMAIL", value: opts.Email},
	}

	for _, entry := range lines {
		val := sanitizeCabrilloValue(entry.value)
		if val == "" {
			continue
		}
		if entry.upper {
			val = strings.ToUpper(val)
		}
		if _, err := fmt.Fprintf(bw, "%s: %s\n", entry.tag, val); err != nil {
			return err
		}
	}

	if strings.TrimSpace(opts.Soapbox) != "" {
		for _, rawLine := range strings.Split(strings.ReplaceAll(opts.Soapbox, "\r\n", "\n"), "\n") {
			line := sanitizeCabrilloValue(rawLine)
			if line == "" {
				continue
			}
			if _, err := fmt.Fprintf(bw, "SOAPBOX: %s\n", line); err != nil {
				return err
			}
		}
	}

	return nil
}

func formatCabrilloQSO(q model.QSO, fallbackCall string) string {
	freqKHz := cabrilloFreqKHz(q.FreqHz, q.Band)
	mode := cabrilloMode(q.Mode, q.Submode)
	t := q.QSOStart.UTC()
	dateStr := t.Format("2006-01-02")
	timeStr := t.Format("1504")

	stationCall := strings.ToUpper(sanitizeCabrilloToken(q.StationCallsign))
	if stationCall == "" {
		stationCall = fallbackCall
	}
	if stationCall == "" {
		stationCall = "-"
	}

	workedCall := strings.ToUpper(sanitizeCabrilloToken(q.Call))
	if workedCall == "" {
		workedCall = "-"
	}

	rstSent := sanitizeCabrilloToken(q.RSTSent)
	if rstSent == "" {
		rstSent = adif.DefaultRST(q.Mode, q.Submode, q.PropMode)
	}
	rstRcvd := sanitizeCabrilloToken(q.RSTRcvd)
	if rstRcvd == "" {
		rstRcvd = adif.DefaultRST(q.Mode, q.Submode, q.PropMode)
	}

	extra := parseExtraADIF(q.ExtraADIF)
	sentExch := cabrilloExchange(extra, "STX_STRING", "STX", q.MyState, q.MyGridsquare)
	rcvdExch := cabrilloExchange(extra, "SRX_STRING", "SRX", q.State, q.Grid)

	return fmt.Sprintf(
		"QSO: %5d %2s %s %s %-13s %-3s %-6s %-13s %-3s %s",
		freqKHz,
		mode,
		dateStr,
		timeStr,
		stationCall,
		rstSent,
		sentExch,
		workedCall,
		rstRcvd,
		rcvdExch,
	)
}

func cabrilloFreqKHz(freqHz int64, band string) int64 {
	if freqHz > 0 {
		return freqHz / hzPerKHz
	}
	norm := adif.NormalizeBand(band)
	if norm == "" {
		return 0
	}
	for _, b := range adif.Bands() {
		if b.Name == norm {
			return b.LowerHz / hzPerKHz
		}
	}
	return 0
}

func cabrilloMode(mode, submode string) string {
	switch adif.MainMode(mode, submode) {
	case "CW":
		return "CW"
	case "SSB", "AM", "DIGITALVOICE":
		return "PH"
	case "FM":
		return "FM"
	case "RTTY", "RTTYM":
		return "RY"
	default:
		return "DG"
	}
}

func parseExtraADIF(raw string) map[string]string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var fields map[string]string
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return nil
	}
	out := make(map[string]string, len(fields))
	for k, v := range fields {
		out[strings.ToUpper(strings.TrimSpace(k))] = v
	}
	return out
}

func cabrilloExchange(extra map[string]string, primaryKey, secondaryKey, stateFallback, gridFallback string) string {
	candidates := []string{
		extra[primaryKey],
		extra[secondaryKey],
		stateFallback,
		gridFallback,
	}
	for _, c := range candidates {
		val := strings.ToUpper(sanitizeCabrilloValue(c))
		if val != "" {
			return val
		}
	}
	return "-"
}

func sanitizeCabrilloValue(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func sanitizeCabrilloToken(s string) string {
	fields := strings.Fields(sanitizeCabrilloValue(s))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}
