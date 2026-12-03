package radio

import (
	"errors"
	"sort"
	"strings"
)

// ModeEntry represents one ADIF mode or mode/submode pair.
type ModeEntry struct {
	Mode    string
	Submode string
}

// Modes returns all ADIF 3.1.8 modes and submodes sorted by Mode then Submode.
func Modes() []ModeEntry {
	out := make([]ModeEntry, 0, len(adifModes)+len(submodeToMainMode))
	for m := range adifModes {
		out = append(out, ModeEntry{Mode: m})
	}
	for sub, main := range submodeToMainMode {
		out = append(out, ModeEntry{Mode: main, Submode: sub})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Mode != out[j].Mode {
			return out[i].Mode < out[j].Mode
		}
		return out[i].Submode < out[j].Submode
	})
	return out
}

// ADIF QSL_SENT, QSL_RCVD, and QSL_SENT_VIA status codes.
const (
	QSLSentNo         = "N"
	QSLSentYes        = "Y"
	QSLSentRequested  = "R"
	QSLSentQueued     = "Q"
	QSLSentIgnore     = "I"
	QSLUploadModified = "M"

	QSLRcvdNo        = "N"
	QSLRcvdYes       = "Y"
	QSLRcvdVerified  = "V"
	QSLRcvdRequested = "R"
	QSLRcvdIgnore    = "I"

	QSLViaBureau     = "B"
	QSLViaDirect     = "D"
	QSLViaElectronic = "E"
	QSLViaManager    = "M"
)

// ErrInvalidRST reports a signal report that does not match the mode family.
var ErrInvalidRST = errors.New("radio: invalid signal report")

// adifModes lists canonical ADIF 3.1.8 modes.
var adifModes = map[string]struct{}{
	"AM":           {},
	"ARDOP":        {},
	"ATV":          {},
	"CHIP":         {},
	"CLO":          {},
	"CONTESTI":     {},
	"CW":           {},
	"DIGITALVOICE": {},
	"DOMINO":       {},
	"DYNAMIC":      {},
	"FAX":          {},
	"FM":           {},
	"FSK":          {},
	"FSK441":       {},
	"FT8":          {},
	"HELL":         {},
	"ISCAT":        {},
	"JT4":          {},
	"JT6M":         {},
	"JT9":          {},
	"JT44":         {},
	"JT65":         {},
	"MFSK":         {},
	"MSK144":       {},
	"MT63":         {},
	"OLIVIA":       {},
	"OPERA":        {},
	"PAC":          {},
	"PAX":          {},
	"PKT":          {},
	"PSK":          {},
	"PSK2K":        {},
	"Q15":          {},
	"QRA64":        {},
	"ROS":          {},
	"RTTY":         {},
	"RTTYM":        {},
	"SSB":          {},
	"SSTV":         {},
	"T10":          {},
	"THOR":         {},
	"THRB":         {},
	"TOR":          {},
	"V4":           {},
	"VOI":          {},
	"WINMOR":       {},
	"WSPR":         {},
}

// submodeToMainMode maps ADIF 3.1.8 submodes (and Wavelog dedupe aliases) to their parent main mode.
var submodeToMainMode = map[string]string{
	// SSB
	"LSB": "SSB",
	"USB": "SSB",

	// CW
	"PCW": "CW",

	// RTTY
	"ASCI": "RTTY",

	// MFSK (includes MSK144 for Wavelog-compatible dedupe)
	"FSQCALL":  "MFSK",
	"FST4":     "MFSK",
	"FST4W":    "MFSK",
	"FT4":      "MFSK",
	"JS8":      "MFSK",
	"JTMS":     "MFSK",
	"MFSK4":    "MFSK",
	"MFSK8":    "MFSK",
	"MFSK11":   "MFSK",
	"MFSK16":   "MFSK",
	"MFSK22":   "MFSK",
	"MFSK31":   "MFSK",
	"MFSK32":   "MFSK",
	"MFSK64":   "MFSK",
	"MFSK64L":  "MFSK",
	"MFSK128":  "MFSK",
	"MFSK128L": "MFSK",
	"MSK144":   "MFSK",
	"Q65":      "MFSK",

	// PSK
	"8PSK125":   "PSK",
	"8PSK125F":  "PSK",
	"8PSK125FL": "PSK",
	"8PSK250":   "PSK",
	"8PSK250F":  "PSK",
	"8PSK250FL": "PSK",
	"8PSK500":   "PSK",
	"8PSK500F":  "PSK",
	"8PSK1000":  "PSK",
	"8PSK1000F": "PSK",
	"8PSK1200F": "PSK",
	"FSK31":     "PSK",
	"PSK10":     "PSK",
	"PSK31":     "PSK",
	"PSK63":     "PSK",
	"PSK63F":    "PSK",
	"PSK63RC4":  "PSK",
	"PSK63RC5":  "PSK",
	"PSK63RC10": "PSK",
	"PSK63RC20": "PSK",
	"PSK63RC32": "PSK",
	"PSK125":    "PSK",
	"PSK125C12": "PSK",
	"PSK125R":   "PSK",
	"PSK125RC4": "PSK",
	"PSK125RC5": "PSK",
	"PSK125RC10": "PSK",
	"PSK125RC12": "PSK",
	"PSK125RC16": "PSK",
	"PSK250":    "PSK",
	"PSK250C6":  "PSK",
	"PSK250R":   "PSK",
	"PSK250RC2": "PSK",
	"PSK250RC3": "PSK",
	"PSK250RC5": "PSK",
	"PSK250RC6": "PSK",
	"PSK250RC7": "PSK",
	"PSK500":    "PSK",
	"PSK500C2":  "PSK",
	"PSK500C4":  "PSK",
	"PSK500R":   "PSK",
	"PSK500RC2": "PSK",
	"PSK500RC3": "PSK",
	"PSK500RC4": "PSK",
	"PSK800C2":  "PSK",
	"PSK800RC2": "PSK",
	"PSK1000":   "PSK",
	"PSK1000C2": "PSK",
	"PSK1000R":  "PSK",
	"PSK1000RC2": "PSK",
	"PSKAM10":   "PSK",
	"PSKAM31":   "PSK",
	"PSKAM50":   "PSK",
	"PSKFEC31":  "PSK",
	"QPSK31":    "PSK",
	"QPSK63":    "PSK",
	"QPSK125":   "PSK",
	"QPSK250":   "PSK",
	"QPSK500":   "PSK",
	"SIM31":     "PSK",

	// DIGITALVOICE
	"C4FM":   "DIGITALVOICE",
	"DMR":    "DIGITALVOICE",
	"DSTAR":  "DIGITALVOICE",
	"FREEDV": "DIGITALVOICE",
	"M17":    "DIGITALVOICE",

	// DOMINO
	"DOM-M":    "DOMINO",
	"DOM4":     "DOMINO",
	"DOM5":     "DOMINO",
	"DOM8":     "DOMINO",
	"DOM11":    "DOMINO",
	"DOM16":    "DOMINO",
	"DOM22":    "DOMINO",
	"DOM44":    "DOMINO",
	"DOM88":    "DOMINO",
	"DOMINOEX": "DOMINO",
	"DOMINOF":  "DOMINO",

	// DYNAMIC
	"VARA HF":        "DYNAMIC",
	"VARA SATELLITE": "DYNAMIC",
	"VARA FM 1200":   "DYNAMIC",
	"VARA FM 9600":   "DYNAMIC",

	// CHIP
	"CHIP64":  "CHIP",
	"CHIP128": "CHIP",

	// FSK
	"SCAMP_FAST":   "FSK",
	"SCAMP_SLOW":   "FSK",
	"SCAMP_VSLOW":  "FSK",
	"SCAMP_OO":     "FSK",
	"SCAMP_OO_SLW": "FSK",

	// HELL
	"FMHELL":   "HELL",
	"FSKHELL":  "HELL",
	"HELL80":   "HELL",
	"HELLX5":   "HELL",
	"HELLX9":   "HELL",
	"HFSK":     "HELL",
	"PSKHELL":  "HELL",
	"SLOWHELL": "HELL",

	// ISCAT
	"ISCAT-A": "ISCAT",
	"ISCAT-B": "ISCAT",

	// JT4
	"JT4A": "JT4",
	"JT4B": "JT4",
	"JT4C": "JT4",
	"JT4D": "JT4",
	"JT4E": "JT4",
	"JT4F": "JT4",
	"JT4G": "JT4",

	// JT9
	"JT9-1":     "JT9",
	"JT9-2":     "JT9",
	"JT9-5":     "JT9",
	"JT9-10":    "JT9",
	"JT9-30":    "JT9",
	"JT9A":      "JT9",
	"JT9B":      "JT9",
	"JT9C":      "JT9",
	"JT9D":      "JT9",
	"JT9E":      "JT9",
	"JT9E FAST": "JT9",
	"JT9F":      "JT9",
	"JT9F FAST": "JT9",
	"JT9G":      "JT9",
	"JT9G FAST": "JT9",
	"JT9H":      "JT9",
	"JT9H FAST": "JT9",

	// JT65
	"JT65A":  "JT65",
	"JT65B":  "JT65",
	"JT65B2": "JT65",
	"JT65C":  "JT65",
	"JT65C2": "JT65",

	// OLIVIA
	"OLIVIA 4/125":   "OLIVIA",
	"OLIVIA 4/250":   "OLIVIA",
	"OLIVIA 8/250":   "OLIVIA",
	"OLIVIA 8/500":   "OLIVIA",
	"OLIVIA 16/500":  "OLIVIA",
	"OLIVIA 16/1000": "OLIVIA",
	"OLIVIA 32/1000": "OLIVIA",

	// OPERA
	"OPERA-BEACON": "OPERA",
	"OPERA-QSO":    "OPERA",

	// PAC / PAX
	"PAC2": "PAC",
	"PAC3": "PAC",
	"PAC4": "PAC",
	"PAX2": "PAX",

	// QRA64
	"QRA64A": "QRA64",
	"QRA64B": "QRA64",
	"QRA64C": "QRA64",
	"QRA64D": "QRA64",
	"QRA64E": "QRA64",

	// ROS
	"ROS-EME": "ROS",
	"ROS-HF":  "ROS",
	"ROS-MF":  "ROS",

	// THOR
	"THOR-M":   "THOR",
	"THOR4":    "THOR",
	"THOR5":    "THOR",
	"THOR8":    "THOR",
	"THOR11":   "THOR",
	"THOR16":   "THOR",
	"THOR22":   "THOR",
	"THOR25X4": "THOR",
	"THOR50X1": "THOR",
	"THOR50X2": "THOR",
	"THOR100":  "THOR",

	// THRB
	"THRBX":  "THRB",
	"THRBX1": "THRB",
	"THRBX2": "THRB",
	"THRBX4": "THRB",
	"THROB1": "THRB",
	"THROB2": "THRB",
	"THROB4": "THRB",

	// TOR
	"AMTORFEC": "TOR",
	"GTOR":     "TOR",
	"NAVTEX":   "TOR",
	"SITORB":   "TOR",
}

// dbReportModes lists modes and submodes that use signed dB signal reports (e.g. "-05", "+09").
var dbReportModes = map[string]struct{}{
	"JT65":   {},
	"JT65B":  {},
	"JT6C":   {},
	"JTMS":   {},
	"ISCAT":  {},
	"MSK144": {},
	"JTMSK":  {},
	"QRA64":  {},
	"FT8":    {},
	"FT4":    {},
	"JS8":    {},
	"JT9":    {},
	"JT9-1":  {},
	"ROS":    {},
}

// meteorScatterModes lists modes that default to 2-digit meteor scatter reports ("26").
var meteorScatterModes = map[string]struct{}{
	"FSK441": {},
	"JT6M":   {},
}

// IsValidMode reports whether mode is a recognized ADIF 3.1.8 mode or submode.
func IsValidMode(mode string) bool {
	m := strings.ToUpper(strings.TrimSpace(mode))
	if _, ok := adifModes[m]; ok {
		return true
	}
	_, ok := submodeToMainMode[m]
	return ok
}

// MainMode normalizes a mode and optional submode to the canonical ADIF parent mode
// used for Wavelog-compatible deduplication (e.g. USB/LSB -> SSB, FT4/JS8/MSK144 -> MFSK,
// PSK31/PSK63 -> PSK).
func MainMode(mode, submode string) string {
	m := strings.ToUpper(strings.TrimSpace(mode))
	sm := strings.ToUpper(strings.TrimSpace(submode))

	if parent, ok := submodeToMainMode[m]; ok {
		return parent
	}
	if m != "" {
		return m
	}
	if parent, ok := submodeToMainMode[sm]; ok {
		return parent
	}
	return sm
}

// LoTWModeGroup maps an ADIF mode and optional submode to the ARRL LoTW mode
// group ("CW", "PHONE", "DATA", "IMAGE") or "" if unrecognized.
func LoTWModeGroup(mode, submode string) string {
	main := MainMode(mode, submode)
	if main == "" {
		return ""
	}
	switch main {
	case "CW":
		return "CW"
	case "PHONE", "AM", "FM", "SSB", "DIGITALVOICE", "VOI":
		return "PHONE"
	case "IMAGE", "ATV", "FAX", "SSTV":
		return "IMAGE"
	case "DATA":
		return "DATA"
	default:
		if IsValidMode(main) {
			return "DATA"
		}
		return ""
	}
}

// DefaultRST returns the default signal report for the given mode, submode, and
// propagation mode, matching Wavelog's setRst() rules.
func DefaultRST(mode, submode, propMode string) string {
	m := strings.ToUpper(strings.TrimSpace(mode))
	sm := strings.ToUpper(strings.TrimSpace(submode))
	prop := strings.ToUpper(strings.TrimSpace(propMode))

	for _, candidate := range []string{sm, m} {
		if candidate == "" {
			continue
		}
		if _, ok := dbReportModes[candidate]; ok {
			return "-05"
		}
		if _, ok := meteorScatterModes[candidate]; ok {
			return "26"
		}
		switch candidate {
		case "CW":
			if prop == "AUR" {
				return "59A"
			}
			return "599"
		case "RTTY", "PSK31", "PSK63":
			return "599"
		case "SSTV", "ATV":
			return "595"
		}
	}

	return "59"
}

// ValidateRST validates a signal report against the mode family.
func ValidateRST(mode, submode, rst string) error {
	r := strings.TrimSpace(rst)
	if r == "" {
		return ErrInvalidRST
	}

	m := strings.ToUpper(strings.TrimSpace(mode))
	sm := strings.ToUpper(strings.TrimSpace(submode))

	if isDBReportMode(m, sm) {
		return validateDBReport(r)
	}
	if isMeteorScatterMode(m, sm) {
		return validateMeteorReport(r)
	}
	return validateStandardRST(r)
}

func isDBReportMode(mode, submode string) bool {
	for _, candidate := range []string{submode, mode} {
		if candidate == "" {
			continue
		}
		if _, ok := dbReportModes[candidate]; ok {
			return true
		}
		if strings.HasPrefix(candidate, "JT65") ||
			strings.HasPrefix(candidate, "JT9") ||
			strings.HasPrefix(candidate, "JT4") ||
			strings.HasPrefix(candidate, "ISCAT") ||
			strings.HasPrefix(candidate, "QRA64") ||
			strings.HasPrefix(candidate, "ROS") ||
			candidate == "FST4" || candidate == "FST4W" || candidate == "Q65" || candidate == "WSPR" {
			return true
		}
	}
	return false
}

func isMeteorScatterMode(mode, submode string) bool {
	for _, candidate := range []string{submode, mode} {
		if _, ok := meteorScatterModes[candidate]; ok {
			return true
		}
	}
	return false
}

func validateDBReport(r string) error {
	s := strings.TrimSpace(r)
	if s == "" {
		return ErrInvalidRST
	}
	if s[0] == '+' || s[0] == '-' {
		s = s[1:]
	}
	if len(s) < 1 || len(s) > 2 {
		return ErrInvalidRST
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return ErrInvalidRST
		}
	}
	return nil
}

func validateMeteorReport(r string) error {
	if len(r) != 2 {
		return ErrInvalidRST
	}
	if r[0] < '1' || r[0] > '5' || r[1] < '6' || r[1] > '9' {
		return ErrInvalidRST
	}
	return nil
}

// validateStandardRST accepts 2-digit RS ("59"), 3-digit RST ("599", "595"),
// aurora/scatter reports ("59A", "59S"), 3-digit RST with a standard trailing
// CW modifier ("599A", "599C", "599K", "599S", "599X"), and S-meter over-9
// reports ("59+20", "59+20dB", "599+10").
func validateStandardRST(r string) error {
	u := strings.ToUpper(strings.TrimSpace(r))
	if plusIdx := strings.IndexByte(u, '+'); plusIdx > 0 {
		base := u[:plusIdx]
		over := strings.TrimSuffix(u[plusIdx+1:], "DB")
		if (base != "59" && base != "599") || len(over) < 1 || len(over) > 2 {
			return ErrInvalidRST
		}
		for i := 0; i < len(over); i++ {
			if over[i] < '0' || over[i] > '9' {
				return ErrInvalidRST
			}
		}
		return nil
	}
	if len(u) < 2 || len(u) > 4 {
		return ErrInvalidRST
	}
	if u[0] < '1' || u[0] > '5' || u[1] < '1' || u[1] > '9' {
		return ErrInvalidRST
	}
	switch len(u) {
	case 2:
		return nil
	case 3:
		if (u[2] >= '1' && u[2] <= '9') || u[2] == 'A' || u[2] == 'S' {
			return nil
		}
		return ErrInvalidRST
	case 4:
		if u[2] < '1' || u[2] > '9' {
			return ErrInvalidRST
		}
		switch u[3] {
		case 'A', 'C', 'K', 'S', 'X':
			return nil
		default:
			return ErrInvalidRST
		}
	default:
		return ErrInvalidRST
	}
}

// ValidQSLSent reports whether code is a valid ADIF QSL_SENT status (N, Y, R, Q, I).
func ValidQSLSent(code string) bool {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case QSLSentNo, QSLSentYes, QSLSentRequested, QSLSentQueued, QSLSentIgnore:
		return true
	default:
		return false
	}
}

// ValidQSLUploadStatus reports whether code is a valid ADIF QSO_Upload_Status
// (N, Y, M) or internal QSL_SENT queue/ignore status (R, Q, I).
func ValidQSLUploadStatus(code string) bool {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case QSLSentNo, QSLSentYes, QSLUploadModified, QSLSentRequested, QSLSentQueued, QSLSentIgnore:
		return true
	default:
		return false
	}
}

// ValidQSLRcvd reports whether code is a valid ADIF QSL_RCVD status (N, Y, V, R, I).
func ValidQSLRcvd(code string) bool {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case QSLRcvdNo, QSLRcvdYes, QSLRcvdVerified, QSLRcvdRequested, QSLRcvdIgnore:
		return true
	default:
		return false
	}
}

// IsQSLConfirmed reports whether a QSL_RCVD code indicates a confirmed QSO
// (ADIF 'Y' or award-verified 'V').
func IsQSLConfirmed(code string) bool {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case QSLRcvdYes, QSLRcvdVerified:
		return true
	default:
		return false
	}
}

// ValidQSLSentVia reports whether code is a valid ADIF QSL_SENT_VIA value (B, D, E, M).
func ValidQSLSentVia(code string) bool {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case QSLViaBureau, QSLViaDirect, QSLViaElectronic, QSLViaManager:
		return true
	default:
		return false
	}
}
