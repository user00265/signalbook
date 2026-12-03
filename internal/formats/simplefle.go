// Package formats implements import and export formats beyond ADIF 3.1.8:
// SimpleFLE import, spreadsheet and SOTA CSV export, Google Earth KML export,
// and printable QSL label sheets in CSV and PDF.
package formats

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/geo"
	"github.com/user00265/signalbook/internal/qso"
	"github.com/user00265/signalbook/internal/store/model"
)

// ErrInvalidSimpleFLE reports a malformed SimpleFLE input line or missing context.
var ErrInvalidSimpleFLE = errors.New("formats: invalid simplefle")

// SimpleFLERecord holds a single parsed QSO entry from a SimpleFLE log.
type SimpleFLERecord struct {
	Line            int
	QSOStart        time.Time
	Call            string
	Band            string
	FreqHz          int64
	Mode            string
	Submode         string
	RSTSent         string
	RSTRcvd         string
	Grid            string
	POTARef         string
	SOTARef         string
	WWFFRef         string
	Comment         string
	QSLMsg          string
	StationCallsign string
	Operator        string
	MyGridsquare    string
	MyPOTARef       string
	MySOTARef       string
	MyWWFFRef       string
}

type simpleFLEState struct {
	myCall   string
	myGrid   string
	myWWFF   string
	mySOTA   string
	myPOTA   string
	operator string
	qslMsg   string

	dateSet bool
	date    time.Time
	hasTime bool
	hour    int
	minute  int

	band    string
	freqHz  int64
	mode    string
	submode string
}

// ParseSimpleFLE parses Fast Log Entry (SimpleFLE) text from r into records.
// If defaultDate is non-empty (YYYY-MM-DD), it seeds the initial current date
// until overridden by an explicit `date` directive in the input.
func ParseSimpleFLE(r io.Reader, defaultDate string) ([]SimpleFLERecord, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: nil reader", ErrInvalidSimpleFLE)
	}

	var (
		state   simpleFLEState
		records []SimpleFLERecord
		scanner = bufio.NewScanner(r)
	)
	scanner.Buffer(make([]byte, 0, 16*1024), 1024*1024)

	if trimmedDate := strings.TrimSpace(defaultDate); trimmedDate != "" {
		d, err := parseSimpleFLEDate(trimmedDate)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid default_date %q", ErrInvalidSimpleFLE, trimmedDate)
		}
		state.date = d
		state.dateSet = true
	}

	lineNum := 0
	for scanner.Scan() {
		lineNum++
		raw := strings.TrimSpace(scanner.Text())
		if raw == "" || strings.HasPrefix(raw, "//") {
			continue
		}
		// Treat "# ..." (hash with space or standalone) as a line comment, while
		// preserving "#GRID" tokens that appear on QSO lines.
		if raw == "#" || strings.HasPrefix(raw, "# ") || strings.HasPrefix(raw, "#\t") {
			continue
		}

		handled, err := parseDirective(&state, raw, lineNum)
		if err != nil {
			return nil, err
		}
		if handled {
			continue
		}

		comment, qslMsg, remainder, err := extractBracketed(raw, lineNum)
		if err != nil {
			return nil, err
		}

		tokens := strings.Fields(remainder)
		if len(tokens) == 0 {
			continue
		}

		if comment == "" && qslMsg == "" && tryParseBandModeLine(&state, tokens) {
			continue
		}

		rec, err := parseQSOLine(&state, tokens, comment, qslMsg, lineNum)
		if err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("formats: scan simplefle: %w", err)
	}
	return records, nil
}

// ImportSimpleFLE parses SimpleFLE text from r and routes every parsed record
// through qsos.Upsert so validation, enrichment, and deduplication stay unified.
func ImportSimpleFLE(
	ctx context.Context,
	qsos *qso.Service,
	logbookID, locationID, operatorCallsign string,
	r io.Reader,
	defaultDate string,
) (qso.ImportReport, error) {
	var report qso.ImportReport
	if qsos == nil {
		return report, fmt.Errorf("%w: nil qso service", ErrInvalidSimpleFLE)
	}

	records, err := ParseSimpleFLE(r, defaultDate)
	if err != nil {
		return report, err
	}

	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return report, err
		}

		op := rec.Operator
		if op == "" {
			op = operatorCallsign
		}

		q := model.QSO{
			LogbookID:         logbookID,
			StationLocationID: locationID,
			Call:              rec.Call,
			QSOStart:          rec.QSOStart,
			Band:              rec.Band,
			FreqHz:            rec.FreqHz,
			Mode:              rec.Mode,
			Submode:           rec.Submode,
			RSTSent:           rec.RSTSent,
			RSTRcvd:           rec.RSTRcvd,
			Grid:              rec.Grid,
			POTARef:           rec.POTARef,
			SOTARef:           rec.SOTARef,
			WWFFRef:           rec.WWFFRef,
			Comment:           rec.Comment,
			QSLMsgSent:        rec.QSLMsg,
			StationCallsign:   rec.StationCallsign,
			Operator:          op,
			MyGridsquare:      rec.MyGridsquare,
			MyPOTARef:         rec.MyPOTARef,
			MySOTARef:         rec.MySOTARef,
			MyWWFFRef:         rec.MyWWFFRef,
		}

		_, action, err := qsos.Upsert(ctx, &q, qso.UpsertOptions{})
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("line %d (%s): %v", rec.Line, rec.Call, err))
			continue
		}

		switch action {
		case qso.ActionAdded:
			report.Added++
		case qso.ActionMerged:
			report.Merged++
		case qso.ActionSkipped:
			report.Skipped++
		}
	}
	return report, nil
}

func parseDirective(state *simpleFLEState, line string, lineNum int) (bool, error) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return true, nil
	}

	key := strings.ToLower(fields[0])
	rest := strings.TrimSpace(line[len(fields[0]):])

	switch key {
	case "mycall":
		state.myCall = callsign.ParseCallsign(rest).Normalized
		return true, nil
	case "mygrid":
		state.myGrid = strings.ToUpper(strings.TrimSpace(rest))
		return true, nil
	case "mywwff":
		state.myWWFF = strings.ToUpper(strings.TrimSpace(rest))
		return true, nil
	case "mysota":
		state.mySOTA = strings.ToUpper(strings.TrimSpace(rest))
		return true, nil
	case "mypota":
		state.myPOTA = strings.ToUpper(strings.TrimSpace(rest))
		return true, nil
	case "operator":
		state.operator = callsign.ParseCallsign(rest).Normalized
		return true, nil
	case "qslmsg":
		state.qslMsg = rest
		return true, nil
	case "date":
		d, err := parseSimpleFLEDate(rest)
		if err != nil {
			return true, fmt.Errorf("%w: line %d: invalid date %q", ErrInvalidSimpleFLE, lineNum, rest)
		}
		state.date = d
		state.dateSet = true
		state.hasTime = false
		return true, nil
	case "day":
		if !state.dateSet {
			return true, fmt.Errorf("%w: line %d: day directive before date", ErrInvalidSimpleFLE, lineNum)
		}
		if rest == "" || strings.Trim(rest, "+") != "" {
			return true, fmt.Errorf("%w: line %d: invalid day offset %q", ErrInvalidSimpleFLE, lineNum, rest)
		}
		state.date = state.date.AddDate(0, 0, len(rest))
		state.hasTime = false
		return true, nil
	default:
		return false, nil
	}
}

func parseSimpleFLEDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "/", "-")
	s = strings.ReplaceAll(s, ".", "-")
	t, err := time.ParseInLocation("2006-01-02", s, time.UTC)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func extractBracketed(line string, lineNum int) (comment, qslMsg, remainder string, err error) {
	var (
		rem      strings.Builder
		comments []string
		qslMsgs  []string
	)

	for i := 0; i < len(line); {
		switch line[i] {
		case '<':
			end := strings.IndexByte(line[i+1:], '>')
			if end < 0 {
				return "", "", "", fmt.Errorf("%w: line %d: unclosed comment '<'", ErrInvalidSimpleFLE, lineNum)
			}
			c := strings.TrimSpace(line[i+1 : i+1+end])
			if c != "" {
				comments = append(comments, c)
			}
			rem.WriteByte(' ')
			i += end + 2
		case '[':
			end := strings.IndexByte(line[i+1:], ']')
			if end < 0 {
				return "", "", "", fmt.Errorf("%w: line %d: unclosed qslmsg '['", ErrInvalidSimpleFLE, lineNum)
			}
			m := strings.TrimSpace(line[i+1 : i+1+end])
			if m != "" {
				qslMsgs = append(qslMsgs, m)
			}
			rem.WriteByte(' ')
			i += end + 2
		default:
			rem.WriteByte(line[i])
			i++
		}
	}

	return strings.Join(comments, " "), strings.Join(qslMsgs, " "), rem.String(), nil
}

func tryParseBandModeLine(state *simpleFLEState, tokens []string) bool {
	var (
		sawBand   bool
		band      string
		sawFreq   bool
		freqHz    int64
		sawMode   bool
		mode      string
		submode   string
	)

	for _, tok := range tokens {
		if adif.IsValidBand(tok) {
			band = adif.NormalizeBand(tok)
			sawBand = true
			continue
		}
		if strings.ContainsRune(tok, '.') {
			if hz, err := adif.ParseMHzToHz(tok); err == nil {
				if b, ok := adif.BandFromFreqHz(hz); ok {
					freqHz = hz
					band = b
					sawFreq = true
					sawBand = true
					continue
				}
			}
		}
		if adif.IsValidMode(tok) {
			mode, submode = splitModeSubmode(tok)
			sawMode = true
			continue
		}
		return false
	}

	if !sawBand && !sawFreq && !sawMode {
		return false
	}
	if sawBand {
		state.band = band
		if sawFreq {
			state.freqHz = freqHz
		} else {
			state.freqHz = 0
		}
	}
	if sawMode {
		state.mode = mode
		state.submode = submode
	}
	return true
}

func splitModeSubmode(tok string) (mode, submode string) {
	upper := strings.ToUpper(strings.TrimSpace(tok))
	main := adif.MainMode(upper, "")
	if main != "" && main != upper {
		return main, upper
	}
	return upper, ""
}

func parseQSOLine(state *simpleFLEState, tokens []string, comment, qslMsg string, lineNum int) (SimpleFLERecord, error) {
	if !state.dateSet {
		return SimpleFLERecord{}, fmt.Errorf("%w: line %d: QSO before date directive", ErrInvalidSimpleFLE, lineNum)
	}
	if state.band == "" {
		return SimpleFLERecord{}, fmt.Errorf("%w: line %d: QSO before band or frequency", ErrInvalidSimpleFLE, lineNum)
	}
	if state.mode == "" {
		return SimpleFLERecord{}, fmt.Errorf("%w: line %d: QSO before mode", ErrInvalidSimpleFLE, lineNum)
	}

	idx := 0
	if hour, minute, ok := parseSimpleFLETime(tokens[0], state); ok {
		state.hour = hour
		state.minute = minute
		state.hasTime = true
		idx++
	} else if !state.hasTime {
		return SimpleFLERecord{}, fmt.Errorf("%w: line %d: missing QSO time", ErrInvalidSimpleFLE, lineNum)
	}

	if idx >= len(tokens) {
		return SimpleFLERecord{}, fmt.Errorf("%w: line %d: missing callsign", ErrInvalidSimpleFLE, lineNum)
	}

	call := callsign.ParseCallsign(tokens[idx]).Normalized
	if !looksLikeCallsign(call) {
		return SimpleFLERecord{}, fmt.Errorf("%w: line %d: invalid callsign %q", ErrInvalidSimpleFLE, lineNum, tokens[idx])
	}
	idx++

	rec := SimpleFLERecord{
		Line:            lineNum,
		QSOStart:        time.Date(state.date.Year(), state.date.Month(), state.date.Day(), state.hour, state.minute, 0, 0, time.UTC),
		Call:            call,
		Band:            state.band,
		FreqHz:          state.freqHz,
		Mode:            state.mode,
		Submode:         state.submode,
		Comment:         comment,
		QSLMsg:          qslMsg,
		StationCallsign: state.myCall,
		Operator:        state.operator,
		MyGridsquare:    state.myGrid,
		MyPOTARef:       state.myPOTA,
		MySOTARef:       state.mySOTA,
		MyWWFFRef:       state.myWWFF,
	}
	if rec.QSLMsg == "" {
		rec.QSLMsg = state.qslMsg
	}

	for ; idx < len(tokens); idx++ {
		tok := tokens[idx]
		upper := strings.ToUpper(tok)

		if classifyAwardRef(&rec, tok) {
			continue
		}

		if strings.HasPrefix(tok, "#") {
			candidate := strings.ToUpper(strings.TrimPrefix(tok, "#"))
			if _, _, ok := geo.GridToLatLon(candidate); ok {
				rec.Grid = candidate
				continue
			}
		}

		if rec.RSTSent == "" && adif.ValidateRST(rec.Mode, rec.Submode, tok) == nil {
			rec.RSTSent = upper
			continue
		}
		if rec.RSTRcvd == "" && adif.ValidateRST(rec.Mode, rec.Submode, tok) == nil {
			rec.RSTRcvd = upper
			continue
		}

		if rec.Grid == "" {
			if _, _, ok := geo.GridToLatLon(upper); ok {
				rec.Grid = upper
				continue
			}
		}
	}

	defRST := adif.DefaultRST(rec.Mode, rec.Submode, "")
	if rec.RSTSent == "" {
		rec.RSTSent = defRST
	}
	if rec.RSTRcvd == "" {
		rec.RSTRcvd = defRST
	}

	return rec, nil
}

func parseSimpleFLETime(tok string, state *simpleFLEState) (hour, minute int, ok bool) {
	if !allDigits(tok) {
		return 0, 0, false
	}
	switch len(tok) {
	case 4:
		h, _ := strconv.Atoi(tok[:2])
		m, _ := strconv.Atoi(tok[2:])
		if h < 0 || h > 23 || m < 0 || m > 59 {
			return 0, 0, false
		}
		return h, m, true
	case 2:
		if !state.hasTime {
			return 0, 0, false
		}
		m, _ := strconv.Atoi(tok)
		if m < 0 || m > 59 {
			return 0, 0, false
		}
		return state.hour, m, true
	case 1:
		if !state.hasTime {
			return 0, 0, false
		}
		d := int(tok[0] - '0')
		m := (state.minute/10)*10 + d
		if m > 59 {
			return 0, 0, false
		}
		return state.hour, m, true
	default:
		return 0, 0, false
	}
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func looksLikeCallsign(s string) bool {
	if len(s) < 3 {
		return false
	}
	hasLetter := false
	hasDigit := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z':
			hasLetter = true
		case c >= '0' && c <= '9':
			hasDigit = true
		case c == '/':
		default:
			return false
		}
	}
	return hasLetter && hasDigit
}

func classifyAwardRef(rec *SimpleFLERecord, tok string) bool {
	upper := strings.ToUpper(strings.TrimSpace(tok))
	if val, ok := strings.CutPrefix(upper, "POTA:"); ok && val != "" {
		rec.POTARef = appendRef(rec.POTARef, val)
		return true
	}
	if val, ok := strings.CutPrefix(upper, "SOTA:"); ok && val != "" {
		rec.SOTARef = val
		return true
	}
	if val, ok := strings.CutPrefix(upper, "WWFF:"); ok && val != "" {
		rec.WWFFRef = val
		return true
	}

	if isSOTARef(upper) {
		rec.SOTARef = upper
		return true
	}
	if isWWFFRef(upper) {
		rec.WWFFRef = upper
		return true
	}
	if isPOTARef(upper) {
		rec.POTARef = appendRef(rec.POTARef, upper)
		return true
	}
	return false
}

func appendRef(existing, val string) string {
	if existing == "" {
		return val
	}
	return existing + "," + val
}

// isSOTARef matches "<assoc>/<region>-<3 digits>", e.g. W7W/KG-001 or G/LD-003.
func isSOTARef(s string) bool {
	assoc, rest, ok := strings.Cut(s, "/")
	if !ok || len(assoc) < 1 || len(assoc) > 4 {
		return false
	}
	region, num, ok := strings.Cut(rest, "-")
	if !ok || len(region) != 2 || len(num) != 3 {
		return false
	}
	return allAlphaNum(assoc) && allAlpha(region) && allDigits(num)
}

// isWWFFRef matches "<prefix>FF-<4 digits>", e.g. KFF-1234 or DLFF-0001.
func isWWFFRef(s string) bool {
	prefix, num, ok := strings.Cut(s, "FF-")
	if !ok || len(prefix) < 1 || len(prefix) > 4 || len(num) != 4 {
		return false
	}
	return allAlphaNum(prefix) && allDigits(num)
}

// isPOTARef matches "<1-2 letters>-<4-5 digits>" (or comma-separated list), e.g. US-1234 or K-1234.
func isPOTARef(s string) bool {
	parts := strings.Split(s, ",")
	for _, p := range parts {
		prefix, num, ok := strings.Cut(p, "-")
		if !ok || len(prefix) < 1 || len(prefix) > 2 || len(num) < 4 || len(num) > 5 {
			return false
		}
		if !allAlpha(prefix) || !allDigits(num) {
			return false
		}
	}
	return len(parts) > 0
}

func allAlpha(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return true
}

func allAlphaNum(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}
