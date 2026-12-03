// Package callsign parses, normalizes, validates, and classifies amateur radio
// callsigns and their portable, location, and license modifiers.
package callsign

import "strings"

// ParsedCallsign holds the normalized callsign and its parsed components.
type ParsedCallsign struct {
	Raw            string
	Normalized     string
	Base           string
	PrefixOverride string
	Portable       string
	Modifier       string
}

// HasLocationModifier reports whether the callsign carries a location-changing
// prefix or suffix (such as KP4/W1AW, W1AW/KP4, W1AW/KH6, W1AW/1, /MM, or /AM).
func (p ParsedCallsign) HasLocationModifier() bool {
	if p.PrefixOverride != "" || p.IsMaritimeOrAero() {
		return true
	}
	return len(p.Modifier) == 1 && p.Modifier[0] >= '0' && p.Modifier[0] <= '9'
}

// HasPortableModifier reports whether the callsign carries an away-from-home
// operating suffix (/P, /M, /QRP, /B, /LH), excluding license-only suffixes.
func (p ParsedCallsign) HasPortableModifier() bool {
	switch p.Portable {
	case "P", "M":
		return true
	}
	switch p.Modifier {
	case "QRP", "B", "LH":
		return true
	}
	return false
}

// IsMaritimeOrAero reports whether the callsign carries a /MM or /AM indicator.
func (p ParsedCallsign) IsMaritimeOrAero() bool {
	return p.Portable == "MM" || p.Portable == "AM"
}

// IsLicenseSuffix reports whether the callsign carries a US license-status
// suffix (/AG, /AE, /KT, /T) that does not affect station location.
func (p ParsedCallsign) IsLicenseSuffix() bool {
	switch p.Modifier {
	case "AG", "AE", "KT", "T":
		return true
	}
	return false
}

// HasModifier reports whether the callsign contains any slash prefix, portable
// indicator, or modifier suffix.
func (p ParsedCallsign) HasModifier() bool {
	return p.PrefixOverride != "" || p.Portable != "" || p.Modifier != "" || strings.Contains(p.Normalized, "/")
}

var portableIndicators = map[string]struct{}{
	"P":  {},
	"M":  {},
	"MM": {},
	"AM": {},
}

var callModifiers = map[string]struct{}{
	"QRP": {},
	"AG":  {},
	"AE":  {},
	"KT":  {},
	"T":   {},
	"B":   {},
	"LH":  {},
	"R":   {},
}

// ParseCallsign normalizes a raw amateur callsign and extracts its base call,
// country prefix override, portable indicator, and operating/license modifier.
func ParseCallsign(raw string) ParsedCallsign {
	norm := strings.ToUpper(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "Ø", "0")

	parsed := ParsedCallsign{
		Raw:        raw,
		Normalized: norm,
	}
	if norm == "" {
		return parsed
	}

	parts := strings.Split(norm, "/")
	if len(parts) == 1 {
		parsed.Base = parts[0]
		return parsed
	}

	var core []string
	for i, part := range parts {
		if part == "" {
			continue
		}
		if i > 0 {
			if _, ok := portableIndicators[part]; ok {
				if parsed.Portable == "" {
					parsed.Portable = part
				}
				continue
			}
			if _, ok := callModifiers[part]; ok {
				if parsed.Modifier == "" {
					parsed.Modifier = part
				}
				continue
			}
			if len(part) == 1 && part[0] >= '0' && part[0] <= '9' {
				if parsed.Modifier == "" {
					parsed.Modifier = part
				}
				continue
			}
		}
		core = append(core, part)
	}

	switch len(core) {
	case 0:
		parsed.Base = parts[0]
	case 1:
		parsed.Base = core[0]
	default:
		first, second := core[0], core[1]
		firstIsCall := looksLikeFullCallsign(first)
		secondIsCall := looksLikeFullCallsign(second)

		switch {
		case firstIsCall && !secondIsCall:
			parsed.Base = first
			parsed.PrefixOverride = second
		case !firstIsCall && secondIsCall:
			parsed.Base = second
			parsed.PrefixOverride = first
		case len(first) > len(second):
			parsed.Base = first
			parsed.PrefixOverride = second
		default:
			parsed.Base = second
			parsed.PrefixOverride = first
		}
	}

	return parsed
}

// looksLikeFullCallsign reports whether s has a prefix with at least one digit
// followed by at least one trailing letter (e.g. W1AW, DL1ABC, 2E0XYZ).
func looksLikeFullCallsign(s string) bool {
	if len(s) < 3 {
		return false
	}
	lastDigit := -1
	hasLetterBefore := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			lastDigit = i
		} else if c >= 'A' && c <= 'Z' {
			if lastDigit == -1 {
				hasLetterBefore = true
			}
		} else {
			return false
		}
	}
	if lastDigit < 0 || lastDigit == len(s)-1 {
		return false
	}
	// Allow digit-leading prefixes like 2E0ABC or 3DA0AB where a letter appears before the separating digit.
	if !hasLetterBefore && lastDigit == 0 {
		return false
	}
	return true
}

// IsValidCallsign reports whether raw normalizes to a structurally valid
// amateur radio callsign (3-32 characters of A-Z, 0-9, and non-empty '/'
// segments, with a base callsign containing at least one letter and digit).
func IsValidCallsign(raw string) bool {
	parsed := ParseCallsign(raw)
	norm := parsed.Normalized
	if len(norm) < 3 || len(norm) > 32 {
		return false
	}
	parts := strings.Split(norm, "/")
	for _, p := range parts {
		if p == "" {
			return false
		}
		for i := 0; i < len(p); i++ {
			c := p[i]
			if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
				return false
			}
		}
	}
	return looksLikeFullCallsign(parsed.Base)
}
