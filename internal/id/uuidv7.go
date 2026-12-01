// Package id generates and parses RFC 9562 UUIDv7 identifiers.
package id

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// ErrInvalidUUID reports a malformed UUID string.
var ErrInvalidUUID = errors.New("id: invalid UUID")

// New generates a new RFC 9562 UUIDv7 as a canonical lowercase 36-character string.
func New() (string, error) {
	ms := time.Now().UTC().UnixMilli()
	if ms < 0 {
		return "", errors.New("id: negative unix timestamp")
	}

	var u [16]byte
	ts := uint64(ms)
	u[0] = byte(ts >> 40)
	u[1] = byte(ts >> 32)
	u[2] = byte(ts >> 24)
	u[3] = byte(ts >> 16)
	u[4] = byte(ts >> 8)
	u[5] = byte(ts)

	if _, err := rand.Read(u[6:]); err != nil {
		return "", fmt.Errorf("id: read random bytes: %w", err)
	}

	// RFC 9562 version 7 (0111) and variant 2 (10).
	u[6] = (u[6] & 0x0f) | 0x70
	u[8] = (u[8] & 0x3f) | 0x80

	return formatUUID(u), nil
}

// MustNew calls New and panics if random generation fails.
func MustNew() string {
	s, err := New()
	if err != nil {
		panic(err)
	}
	return s
}

// Parse decodes a canonical hyphenated 36-character UUID string into 16 bytes.
func Parse(s string) ([16]byte, error) {
	var u [16]byte
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return u, ErrInvalidUUID
	}

	var src [32]byte
	copy(src[0:8], s[0:8])
	copy(src[8:12], s[9:13])
	copy(src[12:16], s[14:18])
	copy(src[16:20], s[19:23])
	copy(src[20:32], s[24:36])

	if _, err := hex.Decode(u[:], src[:]); err != nil {
		return [16]byte{}, ErrInvalidUUID
	}

	return u, nil
}

// Timestamp extracts the embedded UTC creation timestamp from an RFC 9562 UUIDv7 string.
func Timestamp(s string) (time.Time, bool) {
	u, err := Parse(s)
	if err != nil {
		return time.Time{}, false
	}
	if u[6]>>4 != 7 {
		return time.Time{}, false
	}
	ms := int64(u[0])<<40 |
		int64(u[1])<<32 |
		int64(u[2])<<24 |
		int64(u[3])<<16 |
		int64(u[4])<<8 |
		int64(u[5])
	return time.UnixMilli(ms).UTC(), true
}

// IsValid reports whether s is a valid hyphenated 36-character UUID string.
func IsValid(s string) bool {
	_, err := Parse(s)
	return err == nil
}

func formatUUID(u [16]byte) string {
	var buf [36]byte
	hex.Encode(buf[0:8], u[0:4])
	buf[8] = '-'
	hex.Encode(buf[9:13], u[4:6])
	buf[13] = '-'
	hex.Encode(buf[14:18], u[6:8])
	buf[18] = '-'
	hex.Encode(buf[19:23], u[8:10])
	buf[23] = '-'
	hex.Encode(buf[24:36], u[10:16])
	return string(buf[:])
}
