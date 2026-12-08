package formats

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/store/model"
)

var qslLabelCSVHeader = []string{
	"call",
	"station_callsign",
	"date_utc",
	"time_utc",
	"band",
	"freq_mhz",
	"mode",
	"submode",
	"rst_sent",
	"rst_rcvd",
	"grid",
	"qsl_sent",
	"qsl_sent_via",
	"qsl_rcvd",
	"qsl_msg",
	"my_grid",
	"my_sota",
	"my_pota",
	"operator",
}

// ExportQSLLabelsCSV exports QSOs marked qsl_sent IN ('Q', 'R') (or all QSOs in
// the selected scope if none are queued/requested) as a mail-merge CSV for QSL
// label or postcard printing. The [Start, End) time range is half-open: Start
// is inclusive and End is exclusive.
func ExportQSLLabelsCSV(
	ctx context.Context,
	db *gorm.DB,
	scope model.QSOScope,
	w io.Writer,
) (int, error) {
	if w == nil {
		return 0, fmt.Errorf("%w: nil writer", ErrInvalidExportInput)
	}

	extraWhere, err := qslLabelFilter(ctx, db, scope)
	if err != nil {
		return 0, err
	}

	cw := csv.NewWriter(w)
	if err := cw.Write(qslLabelCSVHeader); err != nil {
		return 0, fmt.Errorf("formats: write qsl label csv header: %w", err)
	}

	count, err := forEachQSO(ctx, db, scope, extraWhere, func(q model.QSO) error {
		t := q.QSOStart.UTC()
		freq := ""
		if q.FreqHz > 0 {
			freq = adif.FormatHzToMHz(q.FreqHz)
		}
		row := []string{
			q.Call,
			q.StationCallsign,
			t.Format("2006-01-02"),
			t.Format("15:04"),
			q.Band,
			freq,
			q.Mode,
			q.Submode,
			q.RSTSent,
			q.RSTRcvd,
			q.Grid,
			q.QSLSent,
			q.QSLSentVia,
			q.QSLRcvd,
			q.QSLMsgSent,
			q.MyGridsquare,
			q.MySOTARef,
			q.MyPOTARef,
			q.Operator,
		}
		if err := cw.Write(row); err != nil {
			return fmt.Errorf("formats: write qsl label csv row %s: %w", q.ID, err)
		}
		return nil
	})
	if err != nil {
		return count, err
	}

	cw.Flush()
	if err := cw.Error(); err != nil {
		return count, fmt.Errorf("formats: flush qsl label csv: %w", err)
	}
	return count, nil
}

// ExportQSLLabelsPDF generates a printable 3x8 PDF 1.4 QSL label sheet using
// built-in Type1 Helvetica and Courier fonts with zero external dependencies.
// It exports QSOs marked qsl_sent IN ('Q', 'R'), falling back to all QSOs in
// the selected scope when none are marked queued or requested.
func ExportQSLLabelsPDF(
	ctx context.Context,
	db *gorm.DB,
	scope model.QSOScope,
	w io.Writer,
) (int, error) {
	if w == nil {
		return 0, fmt.Errorf("%w: nil writer", ErrInvalidExportInput)
	}

	extraWhere, err := qslLabelFilter(ctx, db, scope)
	if err != nil {
		return 0, err
	}

	const (
		pageWidthPt  = 612.0 // US Letter 8.5 in
		pageHeightPt = 792.0 // US Letter 11.0 in
		marginX      = 18.0
		marginY      = 36.0
		cols         = 3
		rows         = 8
		perPage      = cols * rows
		cellW        = (pageWidthPt - 2*marginX) / cols
		cellH        = (pageHeightPt - 2*marginY) / rows
	)

	var (
		pages   [][]byte
		curPage bytes.Buffer
		inPage  int
	)

	count, err := forEachQSO(ctx, db, scope, extraWhere, func(q model.QSO) error {
		col := inPage % cols
		row := inPage / cols

		x := marginX + float64(col)*cellW
		// PDF origin is bottom-left; row 0 sits at the top margin.
		y := pageHeightPt - marginY - float64(row+1)*cellH

		renderPDFLabel(&curPage, q, x, y, cellW, cellH)
		inPage++
		if inPage == perPage {
			pages = append(pages, append([]byte(nil), curPage.Bytes()...))
			curPage.Reset()
			inPage = 0
		}
		return nil
	})
	if err != nil {
		return count, err
	}

	if inPage > 0 {
		pages = append(pages, append([]byte(nil), curPage.Bytes()...))
	}
	if len(pages) == 0 {
		var empty bytes.Buffer
		fmt.Fprintf(&empty, "BT /F2 11 Tf 72 720 Td (%s) Tj ET\n", pdfEscape("No QSL labels in selected range."))
		pages = append(pages, empty.Bytes())
	}

	if err := writePDFDocument(w, pages, pageWidthPt, pageHeightPt); err != nil {
		return count, fmt.Errorf("formats: write qsl labels pdf: %w", err)
	}
	return count, nil
}

// qslLabelFilter returns a GORM filter for qsl_sent IN ('Q', 'R') when any
// matching QSOs exist in scope, or nil to include all QSOs in scope.
func qslLabelFilter(
	ctx context.Context,
	db *gorm.DB,
	scope model.QSOScope,
) (func(*gorm.DB) *gorm.DB, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database", ErrInvalidExportInput)
	}
	cleanIDs := normalizeLogbookIDs(scope.LogbookIDs)
	if len(cleanIDs) == 0 {
		return nil, fmt.Errorf("%w: logbook_id is required", ErrInvalidExportInput)
	}

	query := db.WithContext(ctx).Model(&model.QSO{}).
		Where("logbook_id IN ? AND qsl_sent IN (?, ?)", cleanIDs, adif.QSLSentQueued, adif.QSLSentRequested)
	if locID := strings.TrimSpace(scope.StationLocationID); locID != "" {
		query = query.Where("station_location_id = ?", locID)
	}
	if stationCall := strings.ToUpper(strings.TrimSpace(scope.StationCallsign)); stationCall != "" {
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

	var queued int64
	if err := query.Limit(1).Count(&queued).Error; err != nil {
		return nil, fmt.Errorf("formats: count queued qsl labels: %w", err)
	}
	if queued == 0 {
		return nil, nil
	}
	return func(tx *gorm.DB) *gorm.DB {
		return tx.Where("qsl_sent IN (?, ?)", adif.QSLSentQueued, adif.QSLSentRequested)
	}, nil
}

func renderPDFLabel(buf *bytes.Buffer, q model.QSO, x, y, w, h float64) {
	const padX = 7.0
	t := q.QSOStart.UTC()

	// Light border for label alignment.
	fmt.Fprintf(buf, "q 0.82 G 0.5 w %.2f %.2f %.2f %.2f re S Q\n", x+2, y+2, w-4, h-4)

	qslTag := "PSE QSL"
	if q.QSLRcvd == adif.QSLRcvdYes {
		qslTag = "TNX QSL"
	}

	header := fmt.Sprintf("To: %s", q.Call)
	confirm := fmt.Sprintf("Confirming QSO de %s", q.StationCallsign)
	if q.MyGridsquare != "" {
		confirm += " (" + q.MyGridsquare + ")"
	}

	dateLine := t.Format("2006-01-02  15:04 UTC")
	freqPart := q.Band
	if q.FreqHz > 0 {
		freqPart = fmt.Sprintf("%s  %s MHz", q.Band, adif.FormatHzToMHz(q.FreqHz))
	}
	modePart := q.Mode
	if q.Submode != "" && q.Submode != q.Mode {
		modePart = q.Submode
	}
	bandLine := fmt.Sprintf("%s  %s", freqPart, modePart)

	rstLine := fmt.Sprintf("RST %s/%s", q.RSTSent, q.RSTRcvd)
	if q.Grid != "" {
		rstLine += "  Grid " + q.Grid
	}

	footer := strings.TrimSpace(q.QSLMsgSent)
	if footer == "" {
		op := q.Operator
		if op == "" {
			op = q.StationCallsign
		}
		footer = "73 de " + op
	}

	tx := x + padX
	top := y + h - 15.0

	fmt.Fprintf(buf, "0 g\n")
	fmt.Fprintf(buf, "BT /F1 10 Tf %.2f %.2f Td (%s) Tj ET\n", tx, top, pdfEscape(truncateASCII(header, 22)))
	fmt.Fprintf(buf, "BT /F1 8 Tf %.2f %.2f Td (%s) Tj ET\n", x+w-46, top+1, pdfEscape(qslTag))
	fmt.Fprintf(buf, "BT /F2 7.5 Tf %.2f %.2f Td (%s) Tj ET\n", tx, top-12, pdfEscape(truncateASCII(confirm, 34)))
	fmt.Fprintf(buf, "BT /F3 8 Tf %.2f %.2f Td (%s) Tj ET\n", tx, top-25, pdfEscape(dateLine))
	if via := qslViaLabel(q.QSLSentVia); via != "" {
		fmt.Fprintf(buf, "BT /F2 7.5 Tf %.2f %.2f Td (%s) Tj ET\n", x+w-56, top-25, pdfEscape(truncateASCII("Via: "+via, 14)))
	}
	fmt.Fprintf(buf, "BT /F3 8 Tf %.2f %.2f Td (%s) Tj ET\n", tx, top-37, pdfEscape(truncateASCII(bandLine, 30)))
	fmt.Fprintf(buf, "BT /F3 8 Tf %.2f %.2f Td (%s) Tj ET\n", tx, top-49, pdfEscape(truncateASCII(rstLine, 30)))
	fmt.Fprintf(buf, "BT /F2 7 Tf %.2f %.2f Td (%s) Tj ET\n", tx, top-62, pdfEscape(truncateASCII(footer, 38)))
}

func qslViaLabel(via string) string {
	switch strings.ToUpper(strings.TrimSpace(via)) {
	case "":
		return ""
	case "B":
		return "Bureau"
	case "D":
		return "Direct"
	case "E":
		return "Electronic"
	case "M":
		return "Manager"
	default:
		return strings.ToUpper(strings.TrimSpace(via))
	}
}

func writePDFDocument(w io.Writer, pageStreams [][]byte, widthPt, heightPt float64) error {
	// Object layout:
	//   1: Catalog
	//   2: Pages
	//   3: Font F1 (Helvetica-Bold)
	//   4: Font F2 (Helvetica)
	//   5: Font F3 (Courier)
	//   6 + 2*i: Page i
	//   7 + 2*i: Content stream for Page i
	totalObjects := 5 + 2*len(pageStreams)
	offsets := make([]int, totalObjects+1)

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")

	writeObj := func(id int, body string) {
		offsets[id] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", id, body)
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")

	var kids strings.Builder
	for i := range pageStreams {
		if i > 0 {
			kids.WriteByte(' ')
		}
		fmt.Fprintf(&kids, "%d 0 R", 6+2*i)
	}
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [ %s ] /Count %d >>", kids.String(), len(pageStreams)))
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(5, "<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>")

	for i, stream := range pageStreams {
		pageObjID := 6 + 2*i
		streamObjID := 7 + 2*i
		writeObj(
			pageObjID,
			fmt.Sprintf(
				"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.0f %.0f] /Resources << /Font << /F1 3 0 R /F2 4 0 R /F3 5 0 R >> >> /Contents %d 0 R >>",
				widthPt, heightPt, streamObjID,
			),
		)

		offsets[streamObjID] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n<< /Length %d >>\nstream\n", streamObjID, len(stream))
		out.Write(stream)
		out.WriteString("endstream\nendobj\n")
	}

	xrefOffset := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n", totalObjects+1)
	out.WriteString("0000000000 65535 f \n")
	for i := 1; i <= totalObjects; i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjects+1, xrefOffset)

	_, err := w.Write(out.Bytes())
	return err
}

func pdfEscape(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c > 0x7e {
			b.WriteByte(' ')
			continue
		}
		if c == '(' || c == ')' || c == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}

func truncateASCII(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}
