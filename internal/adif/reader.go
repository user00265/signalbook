// Package adif implements a streaming ADIF 3.1.8 reader and writer.
package adif

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"maps"
	"strconv"
	"strings"
)

const (
	// ADIFVersion is the ADIF specification version emitted by Writer.
	ADIFVersion = "3.1.8"

	// DefaultMaxFieldLength caps the byte length of any single ADIF field value.
	DefaultMaxFieldLength = 1 << 20 // 1 MiB

	// maxTagHeaderLength bounds the bytes scanned between '<' and '>' for a single tag.
	maxTagHeaderLength = 256
)

var (
	// ErrFieldTooLarge reports an ADIF tag whose declared length exceeds the reader's cap.
	ErrFieldTooLarge = errors.New("adif: field length exceeds limit")

	// ErrInvalidFieldLength reports a malformed or negative ADIF field length.
	ErrInvalidFieldLength = errors.New("adif: invalid field length")
)

// Record holds a single ADIF QSO record with uppercase-normalized field keys.
// All fields, including unknown and APP_* tags, are preserved as raw strings.
type Record struct {
	Fields map[string]string
}

// Reader streams ADIF 3.1.8 headers and records from an io.Reader.
type Reader struct {
	br          *bufio.Reader
	maxFieldLen int

	headerParsed bool
	header       map[string]string
	headerErr    error

	markers map[string]struct{}

	hasPending bool
	pending    Record
}

// NewReader returns a streaming ADIF Reader with the default per-field length cap.
func NewReader(r io.Reader) *Reader {
	return &Reader{
		br:          bufio.NewReader(r),
		maxFieldLen: DefaultMaxFieldLength,
		header:      make(map[string]string),
		markers:     make(map[string]struct{}),
	}
}

// HasMarker reports whether a valueless marker tag (such as <APP_LoTW_EOF>)
// has been encountered while reading the stream. Matching is case-insensitive.
func (r *Reader) HasMarker(name string) bool {
	if r == nil || r.markers == nil {
		return false
	}
	_, ok := r.markers[strings.ToUpper(strings.TrimSpace(name))]
	return ok
}

// Header returns a copy of the parsed ADIF header fields.
// If the stream has no <EOH>-terminated header, Header returns an empty map.
func (r *Reader) Header() map[string]string {
	r.ensureHeader()
	return maps.Clone(r.header)
}

// Next reads and returns the next <EOR>-terminated ADIF record, or io.EOF when
// no more records remain.
func (r *Reader) Next() (Record, error) {
	r.ensureHeader()
	if r.headerErr != nil {
		err := r.headerErr
		r.headerErr = nil
		return Record{}, err
	}
	if r.hasPending {
		rec := r.pending
		r.pending = Record{}
		r.hasPending = false
		return rec, nil
	}

	fields, marker, err := r.readUntilMarker(false)
	if err != nil {
		return Record{}, err
	}
	if marker == "" {
		return Record{}, io.EOF
	}
	return Record{Fields: fields}, nil
}

func (r *Reader) ensureHeader() {
	if r.headerParsed {
		return
	}
	r.headerParsed = true

	fields, marker, err := r.readUntilMarker(true)
	if err != nil {
		if !errors.Is(err, io.EOF) {
			r.headerErr = err
		}
		return
	}

	switch marker {
	case "EOH":
		r.header = fields
	case "EOR":
		r.pending = Record{Fields: fields}
		r.hasPending = true
	}
}

// readUntilMarker parses ADIF fields until <EOR> (or <EOH> when allowEOH is true).
// It returns io.EOF when the stream ends before a terminating marker.
func (r *Reader) readUntilMarker(allowEOH bool) (map[string]string, string, error) {
	fields := make(map[string]string)

	for {
		tag, err := r.nextTag()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, "", io.EOF
			}
			return nil, "", err
		}

		upper := strings.ToUpper(strings.TrimSpace(tag))
		if upper == "EOR" {
			return fields, "EOR", nil
		}
		if upper == "EOH" {
			if allowEOH {
				return fields, "EOH", nil
			}
			continue
		}

		name, length, ok, err := parseTagHeader(tag, r.maxFieldLen)
		if err != nil {
			return nil, "", err
		}
		if !ok {
			if !strings.Contains(tag, ":") && isValidFieldName(upper) {
				if r.markers == nil {
					r.markers = make(map[string]struct{})
				}
				r.markers[upper] = struct{}{}
			}
			// Skip stray angle-bracketed text (such as URLs or emails in comments).
			continue
		}

		val := make([]byte, length)
		if length > 0 {
			if _, err := io.ReadFull(r.br, val); err != nil {
				return nil, "", fmt.Errorf("adif: truncated value for field %s: %w", name, io.ErrUnexpectedEOF)
			}
		}
		fields[name] = string(val)
	}
}

// nextTag scans past stray text and returns the raw contents between '<' and '>'.
func (r *Reader) nextTag() (string, error) {
	for {
		b, err := r.br.ReadByte()
		if err != nil {
			return "", err
		}
		if b != '<' {
			continue
		}

		var buf [maxTagHeaderLength]byte
		n := 0
		for {
			c, err := r.br.ReadByte()
			if err != nil {
				if errors.Is(err, io.EOF) {
					return "", io.EOF
				}
				return "", err
			}
			if c == '<' {
				// Earlier '<' was stray text; restart tag capture here.
				n = 0
				continue
			}
			if c == '>' {
				if n == 0 {
					break
				}
				return string(buf[:n]), nil
			}
			if n < len(buf) {
				buf[n] = c
				n++
			} else {
				// Exceeded maxTagHeaderLength without '>'; treat as stray text.
				break
			}
		}
	}
}

// parseTagHeader parses "NAME:LEN" or "NAME:LEN:TYPE".
// It returns ok=false for non-tag angle-bracketed text that should be skipped.
func parseTagHeader(raw string, maxLen int) (name string, length int, ok bool, err error) {
	parts := strings.Split(raw, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return "", 0, false, nil
	}

	name = strings.ToUpper(strings.TrimSpace(parts[0]))
	if !isValidFieldName(name) {
		return "", 0, false, nil
	}

	lenStr := strings.TrimSpace(parts[1])
	if lenStr == "" {
		return "", 0, false, nil
	}

	n, parseErr := strconv.Atoi(lenStr)
	if parseErr != nil {
		// Non-numeric token after ':' (for example a URL in a header comment).
		return "", 0, false, nil
	}
	if n < 0 {
		return "", 0, false, fmt.Errorf("%w: field %s has length %d", ErrInvalidFieldLength, name, n)
	}
	if n > maxLen {
		return "", 0, false, fmt.Errorf("%w: field %s has length %d (max %d)", ErrFieldTooLarge, name, n, maxLen)
	}

	return name, n, true, nil
}

func isValidFieldName(name string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		c := name[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.' {
			continue
		}
		return false
	}
	return true
}
