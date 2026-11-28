package adif

import (
	"fmt"
	"strings"
	"time"
)

// ParseDateTime parses ADIF QSO_DATE (YYYYMMDD) and TIME_ON (HHMM or HHMMSS)
// into a UTC time.Time.
func ParseDateTime(qsoDate, timeOn string) (time.Time, error) {
	date := strings.TrimSpace(qsoDate)
	tod := strings.TrimSpace(timeOn)

	if len(date) != 8 || !isAllDigits(date) {
		return time.Time{}, fmt.Errorf("adif: invalid QSO_DATE %q (expected YYYYMMDD)", qsoDate)
	}

	switch len(tod) {
	case 4:
		if !isAllDigits(tod) {
			return time.Time{}, fmt.Errorf("adif: invalid TIME_ON %q (expected HHMM or HHMMSS)", timeOn)
		}
		tod += "00"
	case 6:
		if !isAllDigits(tod) {
			return time.Time{}, fmt.Errorf("adif: invalid TIME_ON %q (expected HHMM or HHMMSS)", timeOn)
		}
	default:
		return time.Time{}, fmt.Errorf("adif: invalid TIME_ON %q (expected HHMM or HHMMSS)", timeOn)
	}

	t, err := time.ParseInLocation("20060102150405", date+tod, time.UTC)
	if err != nil {
		return time.Time{}, fmt.Errorf("adif: parse date/time %q %q: %w", qsoDate, timeOn, err)
	}
	return t, nil
}

// FormatDateTime formats t in UTC into ADIF QSO_DATE (YYYYMMDD) and TIME_ON (HHMMSS).
func FormatDateTime(t time.Time) (qsoDate, timeOn string) {
	u := t.UTC()
	return u.Format("20060102"), u.Format("150405")
}

func isAllDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
