// Package radio provides amateur radio domain policy: ADIF bands and modes,
// exact frequency conversions, signal report rules, callsign and DXCC lookup,
// and Maidenhead grid calculations.
package radio

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

const hzPerMHz int64 = 1_000_000

// ErrInvalidFrequency reports a malformed or out-of-range frequency string.
var ErrInvalidFrequency = errors.New("radio: invalid frequency")

// Band defines an ADIF 3.1.8 amateur band with inclusive frequency bounds in Hz.
type Band struct {
	Name    string
	LowerHz int64
	UpperHz int64
}

// adifBands is the ADIF 3.1.8 Band enumeration ordered from lowest to highest frequency.
var adifBands = []Band{
	{Name: "2190m", LowerHz: 135_700, UpperHz: 137_800},
	{Name: "630m", LowerHz: 472_000, UpperHz: 479_000},
	{Name: "560m", LowerHz: 501_000, UpperHz: 504_000},
	{Name: "160m", LowerHz: 1_800_000, UpperHz: 2_000_000},
	{Name: "80m", LowerHz: 3_500_000, UpperHz: 4_000_000},
	{Name: "60m", LowerHz: 5_060_000, UpperHz: 5_450_000},
	{Name: "40m", LowerHz: 7_000_000, UpperHz: 7_300_000},
	{Name: "30m", LowerHz: 10_100_000, UpperHz: 10_150_000},
	{Name: "20m", LowerHz: 14_000_000, UpperHz: 14_350_000},
	{Name: "17m", LowerHz: 18_068_000, UpperHz: 18_168_000},
	{Name: "15m", LowerHz: 21_000_000, UpperHz: 21_450_000},
	{Name: "12m", LowerHz: 24_890_000, UpperHz: 24_990_000},
	{Name: "10m", LowerHz: 28_000_000, UpperHz: 29_700_000},
	{Name: "8m", LowerHz: 40_000_000, UpperHz: 45_000_000},
	{Name: "6m", LowerHz: 50_000_000, UpperHz: 54_000_000},
	{Name: "5m", LowerHz: 54_000_001, UpperHz: 69_900_000},
	{Name: "4m", LowerHz: 70_000_000, UpperHz: 71_000_000},
	{Name: "2m", LowerHz: 144_000_000, UpperHz: 148_000_000},
	{Name: "1.25m", LowerHz: 222_000_000, UpperHz: 225_000_000},
	{Name: "70cm", LowerHz: 420_000_000, UpperHz: 450_000_000},
	{Name: "33cm", LowerHz: 902_000_000, UpperHz: 928_000_000},
	{Name: "23cm", LowerHz: 1_240_000_000, UpperHz: 1_300_000_000},
	{Name: "13cm", LowerHz: 2_300_000_000, UpperHz: 2_450_000_000},
	{Name: "9cm", LowerHz: 3_300_000_000, UpperHz: 3_500_000_000},
	{Name: "6cm", LowerHz: 5_650_000_000, UpperHz: 5_925_000_000},
	{Name: "3cm", LowerHz: 10_000_000_000, UpperHz: 10_500_000_000},
	{Name: "1.25cm", LowerHz: 24_000_000_000, UpperHz: 24_250_000_000},
	{Name: "6mm", LowerHz: 47_000_000_000, UpperHz: 47_200_000_000},
	{Name: "4mm", LowerHz: 75_500_000_000, UpperHz: 81_000_000_000},
	{Name: "2.5mm", LowerHz: 119_980_000_000, UpperHz: 123_000_000_000},
	{Name: "2mm", LowerHz: 134_000_000_000, UpperHz: 149_000_000_000},
	{Name: "1mm", LowerHz: 241_000_000_000, UpperHz: 250_000_000_000},
	{Name: "submm", LowerHz: 300_000_000_000, UpperHz: 7_500_000_000_000},
}

var bandByName = func() map[string]Band {
	m := make(map[string]Band, len(adifBands))
	for _, b := range adifBands {
		m[b.Name] = b
	}
	return m
}()

// Bands returns a copy of the ADIF 3.1.8 band table.
func Bands() []Band {
	out := make([]Band, len(adifBands))
	copy(out, adifBands)
	return out
}

// BandFromFreqHz returns the ADIF band name containing hz (inclusive bounds).
func BandFromFreqHz(hz int64) (string, bool) {
	if hz <= 0 {
		return "", false
	}
	for _, b := range adifBands {
		if hz >= b.LowerHz && hz <= b.UpperHz {
			return b.Name, true
		}
	}
	return "", false
}

// NormalizeBand trims and lowercases an ADIF band name.
func NormalizeBand(band string) string {
	return strings.ToLower(strings.TrimSpace(band))
}

// IsValidBand reports whether band is a valid ADIF 3.1.8 band name.
func IsValidBand(band string) bool {
	_, ok := bandByName[NormalizeBand(band)]
	return ok
}

// ParseMHzToHz parses a decimal MHz string into exact integer Hz without float64.
// Digits beyond 6 fractional places (sub-Hz) are rounded half-up using integer math.
func ParseMHzToHz(mhz string) (int64, error) {
	s := strings.TrimSpace(mhz)
	if s == "" {
		return 0, ErrInvalidFrequency
	}
	if s[0] == '+' {
		s = s[1:]
		if s == "" {
			return 0, ErrInvalidFrequency
		}
	}
	if s[0] == '-' {
		return 0, ErrInvalidFrequency
	}

	wholeStr, fracStr, hasDot := strings.Cut(s, ".")
	if hasDot && strings.ContainsRune(fracStr, '.') {
		return 0, ErrInvalidFrequency
	}
	if wholeStr == "" && fracStr == "" {
		return 0, ErrInvalidFrequency
	}

	var whole int64
	for i := 0; i < len(wholeStr); i++ {
		c := wholeStr[i]
		if c < '0' || c > '9' {
			return 0, ErrInvalidFrequency
		}
		d := int64(c - '0')
		if whole > (math.MaxInt64-d)/10 {
			return 0, ErrInvalidFrequency
		}
		whole = whole*10 + d
	}

	for i := 0; i < len(fracStr); i++ {
		if fracStr[i] < '0' || fracStr[i] > '9' {
			return 0, ErrInvalidFrequency
		}
	}

	var fracHz int64
	scale := hzPerMHz / 10
	limit := min(len(fracStr), 6)
	for i := 0; i < limit; i++ {
		fracHz += int64(fracStr[i]-'0') * scale
		scale /= 10
	}
	if len(fracStr) > 6 && fracStr[6] >= '5' {
		fracHz++
	}

	if whole > (math.MaxInt64-fracHz)/hzPerMHz {
		return 0, ErrInvalidFrequency
	}
	return whole*hzPerMHz + fracHz, nil
}

// FormatHzToMHz formats an integer Hz value as an exact decimal MHz string without float64.
func FormatHzToMHz(hz int64) string {
	if hz == 0 {
		return "0"
	}

	neg := hz < 0
	var abs uint64
	if neg {
		abs = uint64(-(hz + 1)) + 1
	} else {
		abs = uint64(hz)
	}

	whole := abs / uint64(hzPerMHz)
	rem := abs % uint64(hzPerMHz)

	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	b.WriteString(strconv.FormatUint(whole, 10))
	if rem == 0 {
		return b.String()
	}

	var frac [6]byte
	for i := 5; i >= 0; i-- {
		frac[i] = byte('0' + rem%10)
		rem /= 10
	}
	end := 6
	for end > 0 && frac[end-1] == '0' {
		end--
	}

	b.WriteByte('.')
	b.Write(frac[:end])
	return b.String()
}
