package analysis

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/user00265/signalbook/internal/adif"
	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/refdata"
	"github.com/user00265/signalbook/internal/store/model"
)

// AwardCard summarizes worked and confirmed progress for a single award program.
type AwardCard struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Worked    int    `json:"worked"`
	Confirmed int    `json:"confirmed"`
	Target    int    `json:"target"`
	Unit      string `json:"unit"`
}

// AwardMatrixRow represents one entity row in the award entity-by-band matrix.
// Bands maps band name to "confirmed" | "worked" | "none" (UI status), while
// Cells maps band name to "C" | "W" | "-".
type AwardMatrixRow struct {
	Entity      string            `json:"entity"`
	Key         string            `json:"key,omitempty"`
	DXCC        int               `json:"dxcc"`
	CountryCode string            `json:"country_code"`
	Bands       map[string]string `json:"bands"`
	Cells       map[string]string `json:"cells,omitempty"`
}

// AwardsResponse is the JSON payload returned by the awards endpoint.
type AwardsResponse struct {
	Program string           `json:"program"`
	Cards   []AwardCard      `json:"cards"`
	Bands   []string         `json:"bands"`
	Matrix  []AwardMatrixRow `json:"matrix"`
}

type awardSpec struct {
	id     string
	code   string
	name   string
	target int
	unit   string
}

var allAwardSpecs = []awardSpec{
	{id: "dxcc", code: "DXCC", name: "DXCC", target: 100, unit: "entities"},
	{id: "was", code: "WAS", name: "Worked All States", target: 50, unit: "states"},
	{id: "vucc", code: "VUCC", name: "VUCC 6m", target: 100, unit: "grids"},
	{id: "iota", code: "IOTA", name: "Islands on the Air", target: 100, unit: "islands"},
	{id: "sota", code: "SOTA", name: "Summits on the Air", target: 100, unit: "summits"},
	{id: "pota", code: "POTA", name: "Parks on the Air", target: 250, unit: "parks"},
	{id: "waz", code: "WAZ", name: "Worked All Zones", target: 40, unit: "zones"},
	{id: "wpx", code: "WPX", name: "CQ WPX", target: 400, unit: "prefixes"},
	{id: "dok", code: "DOK", name: "DARC DOK", target: 100, unit: "DOKs"},
	{id: "wwff", code: "WWFF", name: "World Wide Flora & Fauna", target: 44, unit: "references"},
	{id: "cq", code: "CQ", name: "CQ DX Marathon", target: 100, unit: "points"},
	{id: "rda", code: "RDA", name: "Russian Districts Award", target: 100, unit: "districts"},
	{id: "amsat_rover", code: "AMSAT_ROVER", name: "AMSAT Rover", target: 100, unit: "grids"},
}

var usStates = map[string]string{
	"AL": "Alabama", "AK": "Alaska", "AZ": "Arizona", "AR": "Arkansas", "CA": "California",
	"CO": "Colorado", "CT": "Connecticut", "DE": "Delaware", "FL": "Florida", "GA": "Georgia",
	"HI": "Hawaii", "ID": "Idaho", "IL": "Illinois", "IN": "Indiana", "IA": "Iowa",
	"KS": "Kansas", "KY": "Kentucky", "LA": "Louisiana", "ME": "Maine", "MD": "Maryland",
	"MA": "Massachusetts", "MI": "Michigan", "MN": "Minnesota", "MS": "Mississippi", "MO": "Missouri",
	"MT": "Montana", "NE": "Nebraska", "NV": "Nevada", "NH": "New Hampshire", "NJ": "New Jersey",
	"NM": "New Mexico", "NY": "New York", "NC": "North Carolina", "ND": "North Dakota", "OH": "Ohio",
	"OK": "Oklahoma", "OR": "Oregon", "PA": "Pennsylvania", "RI": "Rhode Island", "SC": "South Carolina",
	"SD": "South Dakota", "TN": "Tennessee", "TX": "Texas", "UT": "Utah", "VT": "Vermont",
	"VA": "Virginia", "WA": "Washington", "WV": "West Virginia", "WI": "Wisconsin", "WY": "Wyoming",
}

var vuccBands = map[string]struct{}{
	"6m": {}, "4m": {}, "2m": {}, "1.25m": {}, "70cm": {},
	"33cm": {}, "23cm": {}, "13cm": {}, "9cm": {}, "6cm": {},
	"3cm": {}, "1.25cm": {}, "6mm": {}, "4mm": {}, "2.5mm": {},
	"2mm": {}, "1mm": {}, "submm": {},
}

// rdaPattern matches Russian Districts Award county codes (e.g. "MO-01", "MA01", "SP-123"),
// following Cloudlog's Rda_award normalization.
var rdaPattern = regexp.MustCompile(`^([A-Z]{2})-?(\d{2,3})$`)

type entityProgress struct {
	key         string
	label       string
	dxcc        int
	countryCode string
	confirmed   bool
	bandState   map[string]bool // band -> confirmed (presence means worked)
}

type awardAccumulator struct {
	entities map[string]*entityProgress
	bands    map[string]struct{}
}

func newAwardAccumulator() *awardAccumulator {
	return &awardAccumulator{
		entities: make(map[string]*entityProgress),
		bands:    make(map[string]struct{}),
	}
}

func (a *awardAccumulator) record(key, label string, dxcc int, countryCode, band string, confirmed bool) {
	if key == "" {
		return
	}
	ep, ok := a.entities[key]
	if !ok {
		ep = &entityProgress{
			key:         key,
			label:       label,
			dxcc:        dxcc,
			countryCode: strings.ToLower(strings.TrimSpace(countryCode)),
			bandState:   make(map[string]bool),
		}
		a.entities[key] = ep
	}
	if label != "" && ep.label == "" {
		ep.label = label
	}
	if ep.countryCode == "" && countryCode != "" {
		ep.countryCode = strings.ToLower(strings.TrimSpace(countryCode))
	}
	if confirmed {
		ep.confirmed = true
	}
	if band != "" {
		a.bands[band] = struct{}{}
		if confirmed {
			ep.bandState[band] = true
		} else if _, exists := ep.bandState[band]; !exists {
			ep.bandState[band] = false
		}
	}
}

func (a *awardAccumulator) counts() (worked, confirmed int) {
	for _, ep := range a.entities {
		worked++
		if ep.confirmed {
			confirmed++
		}
	}
	return worked, confirmed
}

// AwardsData evaluates all 13 award programs across logbookIDs and builds the
// entity-by-band matrix for the selected program (defaulting to "dxcc").
func (s *Service) AwardsData(ctx context.Context, logbookIDs []string, program string) (AwardsResponse, error) {
	selected := normalizeAwardProgram(program)
	resp := AwardsResponse{
		Program: strings.ToUpper(selected),
		Cards:   make([]AwardCard, 0, len(allAwardSpecs)),
		Bands:   []string{"80m", "40m", "20m", "15m", "10m", "6m"},
		Matrix:  make([]AwardMatrixRow, 0),
	}
	if len(logbookIDs) == 0 {
		for _, spec := range allAwardSpecs {
			resp.Cards = append(resp.Cards, AwardCard{
				Code:   spec.code,
				Name:   spec.name,
				Target: spec.target,
				Unit:   spec.unit,
			})
		}
		return resp, nil
	}

	var qsos []model.QSO
	if err := s.db.WithContext(ctx).
		Where("logbook_id IN ?", logbookIDs).
		Find(&qsos).Error; err != nil {
		return resp, fmt.Errorf("analysis: query award QSOs: %w", err)
	}

	dxccMap := s.loadDXCCMap(ctx)

	accs := make(map[string]*awardAccumulator, len(allAwardSpecs))
	for _, spec := range allAwardSpecs {
		accs[spec.id] = newAwardAccumulator()
	}

	for _, q := range qsos {
		confirmed := isConfirmed(q)
		band := adif.NormalizeBand(q.Band)
		cc := strings.ToLower(strings.TrimSpace(q.CountryCode))
		if cc == "" && q.DXCC > 0 {
			cc = refdata.DXCCCountryCode(q.DXCC)
		}
		if cc == "" && s.refdata != nil {
			if ent, ok := s.refdata.LookupDXCC(ctx, q.Call, q.QSOStart); ok {
				cc = strings.ToLower(ent.CountryCode)
			}
		}

		// 1. DXCC
		if q.DXCC > 0 {
			name := strings.TrimSpace(q.Country)
			if name == "" {
				if ent, ok := dxccMap[q.DXCC]; ok {
					name = ent.Name
				}
			}
			if name == "" {
				name = fmt.Sprintf("DXCC %d", q.DXCC)
			}
			key := strconv.Itoa(q.DXCC)
			accs["dxcc"].record(key, name, q.DXCC, cc, band, confirmed)
			// 11. CQ DX Marathon (entities component)
			accs["cq"].record("dxcc:"+key, name, q.DXCC, cc, band, confirmed)
		}

		// 2. WAS (50 US states)
		if q.DXCC == 291 || q.DXCC == 6 || q.DXCC == 110 || strings.EqualFold(cc, "us") {
			st := strings.ToUpper(strings.TrimSpace(q.State))
			if fullName, ok := usStates[st]; ok {
				accs["was"].record(st, fmt.Sprintf("%s (%s)", fullName, st), 0, "us", band, confirmed)
			}
		}

		// 3. VUCC (VHF/UHF 4-char grids)
		if _, isVHF := vuccBands[band]; isVHF {
			if g4 := normalizeGrid4(q.Grid); g4 != "" {
				accs["vucc"].record(g4, g4, 0, cc, band, confirmed)
			}
		}

		// 4. IOTA
		if iotaRef := strings.ToUpper(strings.TrimSpace(q.IOTA)); iotaRef != "" {
			accs["iota"].record(iotaRef, iotaRef, q.DXCC, cc, band, confirmed)
		}

		// 5. SOTA
		if sotaRef := strings.ToUpper(strings.TrimSpace(q.SOTARef)); sotaRef != "" {
			accs["sota"].record(sotaRef, sotaRef, q.DXCC, cc, band, confirmed)
		}

		// 6. POTA (may contain comma-separated park references)
		if rawPOTA := strings.TrimSpace(q.POTARef); rawPOTA != "" {
			for _, part := range strings.Split(rawPOTA, ",") {
				if park := strings.ToUpper(strings.TrimSpace(part)); park != "" {
					accs["pota"].record(park, park, q.DXCC, cc, band, confirmed)
				}
			}
		}

		// 7. WAZ (CQ Zones 1..40) + CQ DX Marathon (zones component)
		if q.CQZone >= 1 && q.CQZone <= 40 {
			zKey := fmt.Sprintf("%02d", q.CQZone)
			zLabel := fmt.Sprintf("CQ Zone %d", q.CQZone)
			accs["waz"].record(zKey, zLabel, 0, "", band, confirmed)
			accs["cq"].record("zone:"+zKey, zLabel, 0, "", band, confirmed)
		}

		// 8. WPX
		if prefix := extractWPXPrefix(q.Call); prefix != "" {
			accs["wpx"].record(prefix, prefix, q.DXCC, cc, band, confirmed)
		}

		// 9. DOK
		if dok := strings.ToUpper(strings.TrimSpace(q.DOK)); dok != "" {
			accs["dok"].record(dok, dok, q.DXCC, "de", band, confirmed)
		}

		// 10. WWFF
		if wwff := strings.ToUpper(strings.TrimSpace(q.WWFFRef)); wwff != "" {
			accs["wwff"].record(wwff, wwff, q.DXCC, cc, band, confirmed)
		}

		// 12. RDA (Russian Districts Award)
		if rdaCode, ok := normalizeRDACode(q.County); ok {
			if q.DXCC == 0 || q.DXCC == 15 || q.DXCC == 54 || q.DXCC == 126 {
				accs["rda"].record(rdaCode, rdaCode, q.DXCC, "ru", band, confirmed)
			}
		}

		// 13. AMSAT Rover (unique 4-char grids via satellite propagation)
		if strings.EqualFold(strings.TrimSpace(q.PropMode), "SAT") {
			if g4 := normalizeGrid4(q.Grid); g4 != "" {
				accs["amsat_rover"].record(g4, g4, 0, cc, band, confirmed)
			}
		}
	}

	for _, spec := range allAwardSpecs {
		worked, confirmed := accs[spec.id].counts()
		resp.Cards = append(resp.Cards, AwardCard{
			Code:      spec.code,
			Name:      spec.name,
			Worked:    worked,
			Confirmed: confirmed,
			Target:    spec.target,
			Unit:      spec.unit,
		})
	}

	activeAcc := accs[selected]
	if activeAcc == nil {
		activeAcc = accs["dxcc"]
	}

	if len(activeAcc.bands) > 0 {
		bands := make([]string, 0, len(activeAcc.bands))
		for b := range activeAcc.bands {
			bands = append(bands, b)
		}
		sort.Slice(bands, func(i, j int) bool {
			ri, rj := bandRank(bands[i]), bandRank(bands[j])
			if ri != rj {
				return ri < rj
			}
			return bands[i] < bands[j]
		})
		resp.Bands = bands
	}

	rows := make([]AwardMatrixRow, 0, len(activeAcc.entities))
	for _, ep := range activeAcc.entities {
		bandMap := make(map[string]string, len(resp.Bands))
		cellMap := make(map[string]string, len(resp.Bands))
		for _, b := range resp.Bands {
			if conf, worked := ep.bandState[b]; worked {
				if conf {
					bandMap[b] = "confirmed"
					cellMap[b] = "C"
				} else {
					bandMap[b] = "worked"
					cellMap[b] = "W"
				}
			} else {
				bandMap[b] = "none"
				cellMap[b] = "-"
			}
		}
		rows = append(rows, AwardMatrixRow{
			Entity:      ep.label,
			Key:         ep.key,
			DXCC:        ep.dxcc,
			CountryCode: ep.countryCode,
			Bands:       bandMap,
			Cells:       cellMap,
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		return rows[i].Entity < rows[j].Entity
	})
	resp.Matrix = rows

	return resp, nil
}

func normalizeAwardProgram(program string) string {
	p := strings.ToLower(strings.TrimSpace(program))
	if p == "" {
		return "dxcc"
	}
	for _, spec := range allAwardSpecs {
		if p == spec.id || strings.EqualFold(p, spec.code) {
			return spec.id
		}
	}
	return "dxcc"
}

// normalizeRDACode parses and normalizes Russian Districts Award county codes
// matching ^[A-Z]{2}-?\d{2,3}$ into canonical "XX-NN" format.
func normalizeRDACode(county string) (string, bool) {
	c := strings.ToUpper(strings.TrimSpace(county))
	if c == "" {
		return "", false
	}
	matches := rdaPattern.FindStringSubmatch(c)
	if len(matches) != 3 {
		return "", false
	}
	return matches[1] + "-" + matches[2], true
}

// extractWPXPrefix derives the CQ WPX prefix from an amateur callsign.
func extractWPXPrefix(call string) string {
	parsed := callsign.ParseCallsign(call)
	target := parsed.PrefixOverride
	if target == "" {
		target = parsed.Base
	}
	if target == "" {
		return ""
	}

	// Find the last digit in target; if none, append "0" per WPX rules.
	lastDigit := -1
	for i := 0; i < len(target); i++ {
		if target[i] >= '0' && target[i] <= '9' {
			lastDigit = i
		}
	}
	if lastDigit < 0 {
		return target + "0"
	}
	return target[:lastDigit+1]
}
