package radio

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

// DXCCEntity represents an amateur radio DXCC entity resolved from a callsign.
type DXCCEntity struct {
	ADIF        int
	Name        string
	CountryCode string
	Continent   string
	CQZone      int
	ITUZone     int
	Lat         float64
	Lon         float64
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

// LookupDXCC resolves a callsign to its DXCC entity using longest-prefix matching
// on PrefixOverride (when present) or Base. Maritime mobile (/MM) and aeronautical
// mobile (/AM) callsigns return ADIF entity 0.
func LookupDXCC(call string) (DXCCEntity, bool) {
	parsed := ParseCallsign(call)
	if parsed.Base == "" {
		return DXCCEntity{}, false
	}
	if parsed.Portable == "MM" {
		return DXCCEntity{ADIF: 0, Name: "Maritime Mobile"}, true
	}
	if parsed.Portable == "AM" {
		return DXCCEntity{ADIF: 0, Name: "Aeronautical Mobile"}, true
	}

	target := parsed.PrefixOverride
	if target == "" {
		target = parsed.Base
	}

	for n := len(target); n >= 1; n-- {
		if entity, ok := dxccPrefixTable[target[:n]]; ok {
			return entity, true
		}
	}
	return DXCCEntity{}, false
}

var (
	dxccUSA          = DXCCEntity{ADIF: 291, Name: "United States", CountryCode: "US", Continent: "NA", CQZone: 5, ITUZone: 8, Lat: 39.8, Lon: -98.6}
	dxccAlaska       = DXCCEntity{ADIF: 6, Name: "Alaska", CountryCode: "US", Continent: "NA", CQZone: 1, ITUZone: 1, Lat: 64.2, Lon: -152.5}
	dxccHawaii       = DXCCEntity{ADIF: 110, Name: "Hawaii", CountryCode: "US", Continent: "OC", CQZone: 31, ITUZone: 61, Lat: 20.8, Lon: -156.3}
	dxccPuertoRico   = DXCCEntity{ADIF: 202, Name: "Puerto Rico", CountryCode: "PR", Continent: "NA", CQZone: 8, ITUZone: 11, Lat: 18.2, Lon: -66.6}
	dxccUSVI         = DXCCEntity{ADIF: 285, Name: "Virgin Islands", CountryCode: "VI", Continent: "NA", CQZone: 8, ITUZone: 11, Lat: 18.3, Lon: -64.9}
	dxccGuam         = DXCCEntity{ADIF: 103, Name: "Guam", CountryCode: "GU", Continent: "OC", CQZone: 27, ITUZone: 64, Lat: 13.4, Lon: 144.8}
	dxccCanada       = DXCCEntity{ADIF: 1, Name: "Canada", CountryCode: "CA", Continent: "NA", CQZone: 5, ITUZone: 9, Lat: 56.1, Lon: -106.3}
	dxccGermany      = DXCCEntity{ADIF: 230, Name: "Federal Republic of Germany", CountryCode: "DE", Continent: "EU", CQZone: 14, ITUZone: 28, Lat: 51.2, Lon: 10.4}
	dxccEngland      = DXCCEntity{ADIF: 223, Name: "England", CountryCode: "gb-eng", Continent: "EU", CQZone: 14, ITUZone: 27, Lat: 52.4, Lon: -1.5}
	dxccScotland     = DXCCEntity{ADIF: 279, Name: "Scotland", CountryCode: "gb-sct", Continent: "EU", CQZone: 14, ITUZone: 27, Lat: 56.5, Lon: -4.2}
	dxccWales        = DXCCEntity{ADIF: 294, Name: "Wales", CountryCode: "gb-wls", Continent: "EU", CQZone: 14, ITUZone: 27, Lat: 52.1, Lon: -3.8}
	dxccNIreland     = DXCCEntity{ADIF: 265, Name: "Northern Ireland", CountryCode: "gb-nir", Continent: "EU", CQZone: 14, ITUZone: 27, Lat: 54.6, Lon: -6.5}
	dxccIreland      = DXCCEntity{ADIF: 245, Name: "Ireland", CountryCode: "IE", Continent: "EU", CQZone: 14, ITUZone: 27, Lat: 53.4, Lon: -8.2}
	dxccJapan        = DXCCEntity{ADIF: 339, Name: "Japan", CountryCode: "JP", Continent: "AS", CQZone: 25, ITUZone: 45, Lat: 36.2, Lon: 138.3}
	dxccFrance       = DXCCEntity{ADIF: 227, Name: "France", CountryCode: "FR", Continent: "EU", CQZone: 14, ITUZone: 27, Lat: 46.2, Lon: 2.2}
	dxccItaly        = DXCCEntity{ADIF: 248, Name: "Italy", CountryCode: "IT", Continent: "EU", CQZone: 15, ITUZone: 28, Lat: 41.9, Lon: 12.6}
	dxccSpain        = DXCCEntity{ADIF: 281, Name: "Spain", CountryCode: "ES", Continent: "EU", CQZone: 14, ITUZone: 37, Lat: 40.5, Lon: -3.7}
	dxccCanaryIs     = DXCCEntity{ADIF: 29, Name: "Canary Islands", CountryCode: "ic", Continent: "AF", CQZone: 33, ITUZone: 36, Lat: 28.3, Lon: -16.6}
	dxccBalearicIs   = DXCCEntity{ADIF: 21, Name: "Balearic Islands", CountryCode: "ES", Continent: "EU", CQZone: 14, ITUZone: 37, Lat: 39.6, Lon: 2.9}
	dxccPortugal     = DXCCEntity{ADIF: 272, Name: "Portugal", CountryCode: "PT", Continent: "EU", CQZone: 14, ITUZone: 37, Lat: 39.4, Lon: -8.2}
	dxccBrazil       = DXCCEntity{ADIF: 108, Name: "Brazil", CountryCode: "BR", Continent: "SA", CQZone: 11, ITUZone: 15, Lat: -14.2, Lon: -51.9}
	dxccAustralia    = DXCCEntity{ADIF: 150, Name: "Australia", CountryCode: "AU", Continent: "OC", CQZone: 30, ITUZone: 59, Lat: -25.3, Lon: 133.8}
	dxccNewZealand   = DXCCEntity{ADIF: 170, Name: "New Zealand", CountryCode: "NZ", Continent: "OC", CQZone: 32, ITUZone: 60, Lat: -40.9, Lon: 174.9}
	dxccEuroRussia   = DXCCEntity{ADIF: 54, Name: "European Russia", CountryCode: "RU", Continent: "EU", CQZone: 16, ITUZone: 29, Lat: 55.8, Lon: 37.6}
	dxccAsiaRussia   = DXCCEntity{ADIF: 15, Name: "Asiatic Russia", CountryCode: "RU", Continent: "AS", CQZone: 17, ITUZone: 30, Lat: 56.8, Lon: 60.6}
	dxccPoland       = DXCCEntity{ADIF: 269, Name: "Poland", CountryCode: "PL", Continent: "EU", CQZone: 15, ITUZone: 28, Lat: 51.9, Lon: 19.1}
	dxccNetherlands  = DXCCEntity{ADIF: 263, Name: "Netherlands", CountryCode: "NL", Continent: "EU", CQZone: 14, ITUZone: 27, Lat: 52.1, Lon: 5.3}
	dxccSweden       = DXCCEntity{ADIF: 284, Name: "Sweden", CountryCode: "SE", Continent: "EU", CQZone: 14, ITUZone: 18, Lat: 60.1, Lon: 18.6}
	dxccNorway       = DXCCEntity{ADIF: 266, Name: "Norway", CountryCode: "NO", Continent: "EU", CQZone: 14, ITUZone: 18, Lat: 60.5, Lon: 8.5}
	dxccFinland      = DXCCEntity{ADIF: 224, Name: "Finland", CountryCode: "FI", Continent: "EU", CQZone: 15, ITUZone: 18, Lat: 61.9, Lon: 25.7}
	dxccDenmark      = DXCCEntity{ADIF: 221, Name: "Denmark", CountryCode: "DK", Continent: "EU", CQZone: 14, ITUZone: 18, Lat: 56.3, Lon: 9.5}
	dxccIceland      = DXCCEntity{ADIF: 242, Name: "Iceland", CountryCode: "IS", Continent: "EU", CQZone: 40, ITUZone: 17, Lat: 65.0, Lon: -19.0}
	dxccSwitzerland  = DXCCEntity{ADIF: 287, Name: "Switzerland", CountryCode: "CH", Continent: "EU", CQZone: 14, ITUZone: 28, Lat: 46.8, Lon: 8.2}
	dxccLiechtenst   = DXCCEntity{ADIF: 251, Name: "Liechtenstein", CountryCode: "LI", Continent: "EU", CQZone: 14, ITUZone: 28, Lat: 47.2, Lon: 9.6}
	dxccAustria      = DXCCEntity{ADIF: 206, Name: "Austria", CountryCode: "AT", Continent: "EU", CQZone: 15, ITUZone: 28, Lat: 47.5, Lon: 14.6}
	dxccBelgium      = DXCCEntity{ADIF: 209, Name: "Belgium", CountryCode: "BE", Continent: "EU", CQZone: 14, ITUZone: 27, Lat: 50.5, Lon: 4.5}
	dxccCzech        = DXCCEntity{ADIF: 503, Name: "Czech Republic", CountryCode: "CZ", Continent: "EU", CQZone: 15, ITUZone: 28, Lat: 49.8, Lon: 15.5}
	dxccSlovakia     = DXCCEntity{ADIF: 504, Name: "Slovak Republic", CountryCode: "SK", Continent: "EU", CQZone: 15, ITUZone: 28, Lat: 48.7, Lon: 19.7}
	dxccHungary      = DXCCEntity{ADIF: 239, Name: "Hungary", CountryCode: "HU", Continent: "EU", CQZone: 15, ITUZone: 28, Lat: 47.2, Lon: 19.5}
	dxccRomania      = DXCCEntity{ADIF: 275, Name: "Romania", CountryCode: "RO", Continent: "EU", CQZone: 20, ITUZone: 28, Lat: 45.9, Lon: 25.0}
	dxccBulgaria     = DXCCEntity{ADIF: 212, Name: "Bulgaria", CountryCode: "BG", Continent: "EU", CQZone: 20, ITUZone: 28, Lat: 42.7, Lon: 25.5}
	dxccGreece       = DXCCEntity{ADIF: 236, Name: "Greece", CountryCode: "GR", Continent: "EU", CQZone: 20, ITUZone: 28, Lat: 39.1, Lon: 21.8}
	dxccUkraine      = DXCCEntity{ADIF: 288, Name: "Ukraine", CountryCode: "UA", Continent: "EU", CQZone: 16, ITUZone: 29, Lat: 48.4, Lon: 31.2}
	dxccCroatia      = DXCCEntity{ADIF: 497, Name: "Croatia", CountryCode: "HR", Continent: "EU", CQZone: 15, ITUZone: 28, Lat: 45.1, Lon: 15.2}
	dxccSlovenia     = DXCCEntity{ADIF: 499, Name: "Slovenia", CountryCode: "SI", Continent: "EU", CQZone: 15, ITUZone: 28, Lat: 46.2, Lon: 15.0}
	dxccSerbia       = DXCCEntity{ADIF: 296, Name: "Serbia", CountryCode: "RS", Continent: "EU", CQZone: 15, ITUZone: 28, Lat: 44.0, Lon: 21.0}
	dxccTurkey       = DXCCEntity{ADIF: 390, Name: "Turkey", CountryCode: "TR", Continent: "AS", CQZone: 20, ITUZone: 39, Lat: 39.0, Lon: 35.2}
	dxccIsrael       = DXCCEntity{ADIF: 336, Name: "Israel", CountryCode: "IL", Continent: "AS", CQZone: 20, ITUZone: 39, Lat: 31.0, Lon: 34.9}
	dxccMexico       = DXCCEntity{ADIF: 50, Name: "Mexico", CountryCode: "MX", Continent: "NA", CQZone: 6, ITUZone: 10, Lat: 23.6, Lon: -102.6}
	dxccCuba         = DXCCEntity{ADIF: 70, Name: "Cuba", CountryCode: "CU", Continent: "NA", CQZone: 8, ITUZone: 11, Lat: 21.5, Lon: -77.8}
	dxccArgentina    = DXCCEntity{ADIF: 100, Name: "Argentina", CountryCode: "AR", Continent: "SA", CQZone: 13, ITUZone: 14, Lat: -38.4, Lon: -63.6}
	dxccChile        = DXCCEntity{ADIF: 112, Name: "Chile", CountryCode: "CL", Continent: "SA", CQZone: 12, ITUZone: 14, Lat: -35.7, Lon: -71.5}
	dxccColombia     = DXCCEntity{ADIF: 116, Name: "Colombia", CountryCode: "CO", Continent: "SA", CQZone: 9, ITUZone: 12, Lat: 4.6, Lon: -74.3}
	dxccVenezuela    = DXCCEntity{ADIF: 148, Name: "Venezuela", CountryCode: "VE", Continent: "SA", CQZone: 9, ITUZone: 12, Lat: 6.4, Lon: -66.6}
	dxccPeru         = DXCCEntity{ADIF: 136, Name: "Peru", CountryCode: "PE", Continent: "SA", CQZone: 10, ITUZone: 12, Lat: -9.2, Lon: -75.0}
	dxccUruguay      = DXCCEntity{ADIF: 144, Name: "Uruguay", CountryCode: "UY", Continent: "SA", CQZone: 13, ITUZone: 14, Lat: -32.5, Lon: -55.8}
	dxccSouthAfrica  = DXCCEntity{ADIF: 462, Name: "South Africa", CountryCode: "ZA", Continent: "AF", CQZone: 38, ITUZone: 57, Lat: -30.6, Lon: 22.9}
	dxccChina        = DXCCEntity{ADIF: 318, Name: "China", CountryCode: "CN", Continent: "AS", CQZone: 24, ITUZone: 44, Lat: 35.9, Lon: 104.2}
	dxccTaiwan       = DXCCEntity{ADIF: 386, Name: "Taiwan", CountryCode: "TW", Continent: "AS", CQZone: 24, ITUZone: 44, Lat: 23.7, Lon: 121.0}
	dxccSouthKorea   = DXCCEntity{ADIF: 137, Name: "Republic of Korea", CountryCode: "KR", Continent: "AS", CQZone: 25, ITUZone: 44, Lat: 35.9, Lon: 127.8}
	dxccIndia        = DXCCEntity{ADIF: 324, Name: "India", CountryCode: "IN", Continent: "AS", CQZone: 22, ITUZone: 41, Lat: 20.6, Lon: 79.0}
	dxccIndonesia    = DXCCEntity{ADIF: 327, Name: "Indonesia", CountryCode: "ID", Continent: "OC", CQZone: 28, ITUZone: 54, Lat: -0.8, Lon: 113.9}
	dxccThailand     = DXCCEntity{ADIF: 387, Name: "Thailand", CountryCode: "TH", Continent: "AS", CQZone: 26, ITUZone: 49, Lat: 15.9, Lon: 101.0}
	dxccPhilippines  = DXCCEntity{ADIF: 375, Name: "Philippines", CountryCode: "PH", Continent: "OC", CQZone: 27, ITUZone: 50, Lat: 12.9, Lon: 121.8}
)

var dxccPrefixTable = func() map[string]DXCCEntity {
	m := make(map[string]DXCCEntity, 256)
	add := func(e DXCCEntity, prefixes ...string) {
		for _, p := range prefixes {
			m[p] = e
		}
	}

	// United States and US territories (longest-prefix overrides K/W/N/AA-AL).
	add(dxccUSA, "K", "W", "N", "AA", "AB", "AC", "AD", "AE", "AF", "AG", "AH", "AI", "AJ", "AK")
	add(dxccAlaska, "AL", "KL", "NL", "WL")
	add(dxccHawaii, "AH6", "AH7", "KH6", "KH7", "NH6", "NH7", "WH6", "WH7")
	add(dxccPuertoRico, "KP3", "KP4", "NP3", "NP4", "WP3", "WP4")
	add(dxccUSVI, "KP2", "NP2", "WP2")
	add(dxccGuam, "AH2", "KH2", "NH2", "WH2")

	// Canada
	add(dxccCanada, "VA", "VB", "VC", "VD", "VE", "VF", "VG", "VO", "VX", "VY",
		"CF", "CG", "CH", "CI", "CJ", "CK", "CY", "CZ", "XJ", "XK", "XL", "XM", "XN", "XO")

	// Germany
	add(dxccGermany, "DA", "DB", "DC", "DD", "DE", "DF", "DG", "DH", "DI", "DJ", "DK", "DL", "DM", "DN", "DO", "DP", "DQ", "DR")

	// United Kingdom & Ireland
	add(dxccEngland, "G", "M", "2E")
	add(dxccScotland, "GM", "MM", "2M")
	add(dxccWales, "GW", "MW", "2W")
	add(dxccNIreland, "GI", "MI", "2I")
	add(dxccIreland, "EI", "EJ")

	// Japan
	add(dxccJapan, "JA", "JB", "JC", "JD", "JE", "JF", "JG", "JH", "JI", "JJ", "JK", "JL", "JM", "JN", "JO", "JP", "JQ", "JR", "JS",
		"7J", "7K", "7L", "7M", "7N", "8J", "8K", "8L", "8M", "8N")

	// Western & Southern Europe
	add(dxccFrance, "F", "HW", "HX", "HY", "TH", "TM", "TO", "TP", "TQ", "TV", "TW")
	add(dxccItaly, "I")
	add(dxccSpain, "EA", "EB", "EC", "ED", "EE", "EF", "EG", "EH", "AM", "AN", "AO")
	add(dxccCanaryIs, "EA8", "EB8", "EC8", "ED8", "EE8", "EF8", "EG8", "EH8")
	add(dxccBalearicIs, "EA6", "EB6", "EC6", "ED6", "EE6", "EF6", "EG6", "EH6")
	add(dxccPortugal, "CT", "CQ", "CR", "CS")
	add(dxccNetherlands, "PA", "PB", "PC", "PD", "PE", "PF", "PG", "PH", "PI")
	add(dxccBelgium, "ON", "OO", "OP", "OQ", "OR", "OS", "OT")
	add(dxccSwitzerland, "HB", "HE")
	add(dxccLiechtenst, "HB0")
	add(dxccAustria, "OE")

	// Northern Europe
	add(dxccSweden, "SM", "SA", "SB", "SC", "SD", "SE", "SF", "SG", "SH", "SI", "SJ", "SK", "SL", "7S", "8S")
	add(dxccNorway, "LA", "LB", "LC", "LD", "LE", "LF", "LG", "LH", "LI", "LJ", "LK", "LL", "LM", "LN")
	add(dxccFinland, "OH", "OF", "OG", "OI")
	add(dxccDenmark, "OZ", "OU", "OV", "OW", "XP", "5P", "5Q")
	add(dxccIceland, "TF")

	// Central & Eastern Europe
	add(dxccPoland, "SP", "SN", "SO", "SQ", "SR", "HF", "3Z")
	add(dxccCzech, "OK", "OL")
	add(dxccSlovakia, "OM")
	add(dxccHungary, "HA", "HG")
	add(dxccRomania, "YO", "YP", "YQ", "YR")
	add(dxccBulgaria, "LZ")
	add(dxccGreece, "SV", "SW", "SX", "SY", "SZ", "J4")
	add(dxccUkraine, "UR", "US", "UT", "UU", "UV", "UW", "UX", "UY", "UZ", "EM", "EN", "EO")
	add(dxccCroatia, "9A")
	add(dxccSlovenia, "S5")
	add(dxccSerbia, "YU", "YT")
	add(dxccTurkey, "TA", "TB", "TC", "YM")
	add(dxccIsrael, "4X", "4Z")

	// Russia
	add(dxccEuroRussia, "R", "UA", "UB", "UC", "UD", "UE", "UF", "UG", "UH", "UI")
	add(dxccAsiaRussia, "R9", "R0", "RA9", "RA0", "UA9", "UA0", "UB9", "UB0", "UC9", "UC0", "UD9", "UD0", "UE9", "UE0", "UF9", "UF0", "UG9", "UG0", "UH9", "UH0", "UI9", "UI0")

	// Americas
	add(dxccMexico, "XE", "XF", "XA", "XB", "XC", "XD", "4A", "4B", "4C", "6D", "6E", "6F", "6G", "6H", "6I", "6J")
	add(dxccCuba, "CO", "CM", "CL", "T4")
	add(dxccBrazil, "PP", "PQ", "PR", "PS", "PT", "PU", "PV", "PW", "PX", "PY", "ZV", "ZW", "ZX", "ZY", "ZZ")
	add(dxccArgentina, "LU", "LO", "LP", "LQ", "LR", "LS", "LT", "LV", "LW", "AY", "AZ", "L2", "L3", "L4", "L5", "L6", "L7", "L8", "L9")
	add(dxccChile, "CE", "CA", "CB", "CC", "CD", "XQ", "XR", "3G")
	add(dxccColombia, "HK", "HJ", "5J", "5K")
	add(dxccVenezuela, "YV", "YW", "YX", "YY", "4M")
	add(dxccPeru, "OA", "OB", "OC", "4T")
	add(dxccUruguay, "CX", "CV", "CW")

	// Africa
	add(dxccSouthAfrica, "ZS", "ZR", "ZT", "ZU")

	// Asia & Oceania
	add(dxccChina, "B", "XS", "3H", "3I", "3J", "3K", "3L", "3M", "3N", "3O", "3P", "3Q", "3R", "3S", "3T", "3U")
	add(dxccTaiwan, "BV", "BM", "BN", "BO", "BP", "BQ", "BU", "BW", "BX")
	add(dxccSouthKorea, "HL", "DS", "DT", "D7", "D8", "D9", "6K", "6L", "6M", "6N")
	add(dxccIndia, "VU", "AT", "AU", "AV", "AW", "VT", "VV", "VW", "8T", "8U", "8V", "8W", "8X", "8Y")
	add(dxccIndonesia, "YB", "YC", "YD", "YE", "YF", "YG", "YH", "7A", "7B", "7C", "7D", "7E", "7F", "7G", "7H", "7I", "8A", "8B", "8C", "8D", "8E", "8F", "8G", "8H", "8I")
	add(dxccThailand, "HS", "E2")
	add(dxccPhilippines, "DU", "DV", "DW", "DX", "DY", "DZ", "4D", "4E", "4F", "4G", "4H", "4I")
	add(dxccAustralia, "VK", "AX", "VH", "VI", "VJ", "VL", "VM", "VN", "VZ")
	add(dxccNewZealand, "ZL", "ZM", "ZK")

	return m
}()
