package adif

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Writer writes ADIF 3.1.8 headers and records to an io.Writer.
type Writer struct {
	w io.Writer
}

// NewWriter returns an ADIF Writer that writes to w.
func NewWriter(w io.Writer) *Writer {
	return &Writer{w: w}
}

// WriteHeader writes an ADIF 3.1.8 header with ADIF_VER, CREATED_TIMESTAMP (UTC),
// optional PROGRAMID and PROGRAMVERSION, any sorted extra header fields, and a
// terminating <EOH>.
func (w *Writer) WriteHeader(programID, programVersion string, extra ...map[string]string) error {
	var buf bytes.Buffer
	// Leading non-'<' preamble satisfies ADIF 3.1.8 header detection rules.
	buf.WriteString("ADIF Export\n")

	writeTag(&buf, "ADIF_VER", ADIFVersion)
	buf.WriteByte('\n')

	writeTag(&buf, "CREATED_TIMESTAMP", time.Now().UTC().Format("20060102 150405"))
	buf.WriteByte('\n')

	if programID != "" {
		writeTag(&buf, "PROGRAMID", programID)
		buf.WriteByte('\n')
	}
	if programVersion != "" {
		writeTag(&buf, "PROGRAMVERSION", programVersion)
		buf.WriteByte('\n')
	}

	if len(extra) > 0 {
		merged := make(map[string]string)
		for _, m := range extra {
			for k, v := range m {
				if v == "" {
					continue
				}
				key := strings.ToUpper(strings.TrimSpace(k))
				if key == "" {
					continue
				}
				merged[key] = v
			}
		}
		if len(merged) > 0 {
			keys := make([]string, 0, len(merged))
			for k := range merged {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				writeTag(&buf, k, merged[k])
				buf.WriteByte('\n')
			}
		}
	}

	buf.WriteString("<EOH>\n")
	if _, err := w.w.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("adif: write header: %w", err)
	}
	return nil
}

// WriteRecord writes sorted non-empty fields as <KEY:LEN>VALUE followed by <EOR>\n.
// Keys are normalized to uppercase.
func (w *Writer) WriteRecord(fields map[string]string) error {
	normalized := make(map[string]string, len(fields))
	for k, v := range fields {
		if v == "" {
			continue
		}
		key := strings.ToUpper(strings.TrimSpace(k))
		if key == "" {
			continue
		}
		normalized[key] = v
	}

	keys := make([]string, 0, len(normalized))
	for k := range normalized {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	var buf bytes.Buffer
	for _, k := range keys {
		writeTag(&buf, k, normalized[k])
		buf.WriteByte(' ')
	}
	buf.WriteString("<EOR>\n")

	if _, err := w.w.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("adif: write record: %w", err)
	}
	return nil
}

func writeTag(buf *bytes.Buffer, key, val string) {
	buf.WriteByte('<')
	buf.WriteString(key)
	buf.WriteByte(':')
	buf.WriteString(strconv.Itoa(len(val)))
	buf.WriteByte('>')
	buf.WriteString(val)
}
