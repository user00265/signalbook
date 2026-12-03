package formats

import (
	"bufio"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/geo"
	"github.com/user00265/signalbook/internal/store/model"
)

const greatCircleSteps = 32

const kmlHeader = `<?xml version="1.0" encoding="UTF-8"?>
<kml xmlns="http://www.opengis.net/kml/2.2">
<Document>
  <name>Signal Book QSOs</name>
  <Style id="qsoPin">
    <IconStyle>
      <color>ff6b6f1f</color>
      <scale>0.9</scale>
    </IconStyle>
  </Style>
  <Style id="qsoPath">
    <LineStyle>
      <color>cc6b6f1f</color>
      <width>2</width>
    </LineStyle>
  </Style>
`

const kmlFooter = `</Document>
</kml>
`

// ExportKML streams valid Google Earth KML 2.2 XML containing Placemarks for
// worked stations and great-circle LineString paths from my_gridsquare to grid.
// The [start, end) time range is half-open: start is inclusive and end is exclusive.
func ExportKML(
	ctx context.Context,
	db *gorm.DB,
	logbookIDs []string,
	start, end *time.Time,
	w io.Writer,
) (int, error) {
	if w == nil {
		return 0, fmt.Errorf("%w: nil writer", ErrInvalidExportInput)
	}

	bw := bufio.NewWriter(w)
	if _, err := bw.WriteString(kmlHeader); err != nil {
		return 0, fmt.Errorf("formats: write kml header: %w", err)
	}

	exported := 0
	_, err := forEachQSO(ctx, db, logbookIDs, start, end, nil, func(q model.QSO) error {
		dstLat, dstLon, ok := geo.GridToLatLon(q.Grid)
		if !ok {
			return nil
		}

		if err := writeKMLStationPlacemark(bw, q, dstLat, dstLon); err != nil {
			return err
		}

		if srcLat, srcLon, ok := geo.GridToLatLon(q.MyGridsquare); ok {
			if err := writeKMLPathPlacemark(bw, q, srcLat, srcLon, dstLat, dstLon); err != nil {
				return err
			}
		}

		exported++
		return nil
	})
	if err != nil {
		return exported, err
	}

	if _, err := bw.WriteString(kmlFooter); err != nil {
		return exported, fmt.Errorf("formats: write kml footer: %w", err)
	}
	if err := bw.Flush(); err != nil {
		return exported, fmt.Errorf("formats: flush kml: %w", err)
	}
	return exported, nil
}

func writeKMLStationPlacemark(w *bufio.Writer, q model.QSO, lat, lon float64) error {
	desc := formatKMLDescription(q)

	if _, err := w.WriteString("  <Placemark>\n    <name>"); err != nil {
		return fmt.Errorf("formats: write kml placemark: %w", err)
	}
	if err := xml.EscapeText(w, []byte(q.Call)); err != nil {
		return fmt.Errorf("formats: escape kml call: %w", err)
	}
	if _, err := w.WriteString("</name>\n    <description>"); err != nil {
		return fmt.Errorf("formats: write kml description open: %w", err)
	}
	if err := xml.EscapeText(w, []byte(desc)); err != nil {
		return fmt.Errorf("formats: escape kml description: %w", err)
	}
	_, err := fmt.Fprintf(
		w,
		"</description>\n    <styleUrl>#qsoPin</styleUrl>\n    <Point>\n      <coordinates>%.5f,%.5f,0</coordinates>\n    </Point>\n  </Placemark>\n",
		lon, lat,
	)
	if err != nil {
		return fmt.Errorf("formats: write kml point: %w", err)
	}
	return nil
}

func writeKMLPathPlacemark(w *bufio.Writer, q model.QSO, srcLat, srcLon, dstLat, dstLon float64) error {
	name := fmt.Sprintf("%s -> %s (%s %s)", q.StationCallsign, q.Call, q.Band, q.Mode)

	if _, err := w.WriteString("  <Placemark>\n    <name>"); err != nil {
		return fmt.Errorf("formats: write kml path open: %w", err)
	}
	if err := xml.EscapeText(w, []byte(name)); err != nil {
		return fmt.Errorf("formats: escape kml path name: %w", err)
	}
	if _, err := w.WriteString("</name>\n    <styleUrl>#qsoPath</styleUrl>\n    <LineString>\n      <tessellate>1</tessellate>\n      <coordinates>"); err != nil {
		return fmt.Errorf("formats: write kml linestring open: %w", err)
	}

	pts := greatCirclePoints(srcLat, srcLon, dstLat, dstLon, greatCircleSteps)
	for i, p := range pts {
		if i > 0 {
			if err := w.WriteByte(' '); err != nil {
				return fmt.Errorf("formats: write kml coord sep: %w", err)
			}
		}
		if _, err := fmt.Fprintf(w, "%.5f,%.5f,0", p.lon, p.lat); err != nil {
			return fmt.Errorf("formats: write kml coord: %w", err)
		}
	}

	if _, err := w.WriteString("</coordinates>\n    </LineString>\n  </Placemark>\n"); err != nil {
		return fmt.Errorf("formats: write kml linestring close: %w", err)
	}
	return nil
}

func formatKMLDescription(q model.QSO) string {
	var parts []string
	parts = append(parts, q.QSOStart.UTC().Format("2006-01-02 15:04 UTC"))
	bandMode := strings.TrimSpace(q.Band + " " + q.Mode)
	if q.FreqHz > 0 {
		bandMode += " (" + adif.FormatHzToMHz(q.FreqHz) + " MHz)"
	}
	parts = append(parts, bandMode)
	if q.RSTSent != "" || q.RSTRcvd != "" {
		parts = append(parts, fmt.Sprintf("RST %s/%s", q.RSTSent, q.RSTRcvd))
	}
	if q.Grid != "" {
		parts = append(parts, "Grid "+q.Grid)
	}
	if q.Country != "" {
		parts = append(parts, q.Country)
	}
	if q.Comment != "" {
		parts = append(parts, q.Comment)
	}
	return strings.Join(parts, "\n")
}

type geoPoint struct {
	lat float64
	lon float64
}

// greatCirclePoints computes steps+1 points along the spherical great-circle arc
// from (lat1, lon1) to (lat2, lon2) in degrees.
func greatCirclePoints(lat1, lon1, lat2, lon2 float64, steps int) []geoPoint {
	rad := math.Pi / 180.0
	deg := 180.0 / math.Pi

	p1 := lat1 * rad
	l1 := lon1 * rad
	p2 := lat2 * rad
	l2 := lon2 * rad

	x1 := math.Cos(p1) * math.Cos(l1)
	y1 := math.Cos(p1) * math.Sin(l1)
	z1 := math.Sin(p1)

	x2 := math.Cos(p2) * math.Cos(l2)
	y2 := math.Cos(p2) * math.Sin(l2)
	z2 := math.Sin(p2)

	dot := x1*x2 + y1*y2 + z1*z2
	if dot > 1 {
		dot = 1
	} else if dot < -1 {
		dot = -1
	}
	omega := math.Acos(dot)

	if omega < 1e-6 || steps <= 1 {
		return []geoPoint{{lat: lat1, lon: lon1}, {lat: lat2, lon: lon2}}
	}

	sinOmega := math.Sin(omega)
	out := make([]geoPoint, 0, steps+1)
	for i := 0; i <= steps; i++ {
		f := float64(i) / float64(steps)
		a := math.Sin((1-f)*omega) / sinOmega
		b := math.Sin(f*omega) / sinOmega
		x := a*x1 + b*x2
		y := a*y1 + b*y2
		z := a*z1 + b*z2

		lat := math.Atan2(z, math.Hypot(x, y)) * deg
		lon := math.Atan2(y, x) * deg
		out = append(out, geoPoint{lat: lat, lon: lon})
	}
	return out
}
