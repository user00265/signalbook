package refdata

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"

	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/callsign"
	"github.com/user00265/signalbook/internal/store/model"
)

const (
	lotwActivityURL   = "https://lotw.arrl.org/lotw-user-activity.csv"
	eqslActivityURL   = "https://www.eqsl.cc/DownloadedFiles/eQSLMemberList.csv"
	activityBatchSize = 1000
	serviceLoTW       = "lotw"
	serviceEQSL       = "eqsl"
)

// SyncLoTWActivity fetches the ARRL LoTW user activity CSV and upserts rows into user_activities.
func (s *Service) SyncLoTWActivity(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, lotwActivityURL)
	if err != nil {
		return "", err
	}

	now := time.Now().UTC()
	byCall := make(map[string]model.UserActivity)

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			continue
		}
		call := strings.ToUpper(strings.TrimSpace(parts[0]))
		if call == "" || call == "CALLSIGN" || len(call) > 32 {
			continue
		}

		datePart := strings.TrimSpace(parts[1])
		timePart := ""
		if len(parts) >= 3 {
			timePart = strings.TrimSpace(parts[2])
		}

		tsStr := datePart
		if timePart != "" {
			tsStr = datePart + " " + timePart
		}
		lastAct := ParseFlexibleTime(tsStr)

		entry := model.UserActivity{
			Service:        serviceLoTW,
			Callsign:       call,
			LastActivityAt: lastAct,
			UpdatedAt:      now,
		}
		if prev, exists := byCall[call]; !exists || isNewerActivity(entry.LastActivityAt, prev.LastActivityAt) {
			byCall[call] = entry
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("scan lotw activity csv: %w", err)
	}

	rows := make([]model.UserActivity, 0, len(byCall))
	for _, row := range byCall {
		rows = append(rows, row)
	}

	if err := s.upsertUserActivities(ctx, rows); err != nil {
		return "", err
	}

	summary := fmt.Sprintf("synced %d LoTW user activity records", len(rows))
	s.logger.InfoContext(ctx, "synced lotw user activity", "records", len(rows))
	return summary, nil
}

// SyncEQSLActivity fetches the eQSL member list CSV and upserts rows into user_activities.
func (s *Service) SyncEQSLActivity(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, eqslActivityURL)
	if err != nil {
		return "", err
	}

	reader := csv.NewReader(bytes.NewReader(raw))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true

	callIdx, gridIdx, agIdx, dateIdx := 0, 1, 2, 3
	headerChecked := false
	now := time.Now().UTC()
	byCall := make(map[string]model.UserActivity)

	for {
		rec, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", fmt.Errorf("parse eqsl activity csv: %w", readErr)
		}
		if len(rec) == 0 {
			continue
		}

		if !headerChecked {
			headerChecked = true
			if isEQSLHeader(rec) {
				callIdx, gridIdx, agIdx, dateIdx = mapEQSLColumns(rec)
				continue
			}
		}

		call := strings.ToUpper(strings.TrimSpace(fieldAt(rec, callIdx)))
		if call == "" || len(call) > 32 {
			continue
		}

		grid := truncateString(strings.ToUpper(strings.TrimSpace(fieldAt(rec, gridIdx))), 12)
		ag := parseAGFlag(fieldAt(rec, agIdx))
		lastAct := ParseFlexibleTime(fieldAt(rec, dateIdx))

		entry := model.UserActivity{
			Service:        serviceEQSL,
			Callsign:       call,
			LastActivityAt: lastAct,
			Grid:           grid,
			EQSLAG:         ag,
			UpdatedAt:      now,
		}
		if prev, exists := byCall[call]; !exists || isNewerActivity(entry.LastActivityAt, prev.LastActivityAt) || (entry.EQSLAG && !prev.EQSLAG) {
			byCall[call] = entry
		}
	}

	rows := make([]model.UserActivity, 0, len(byCall))
	for _, row := range byCall {
		rows = append(rows, row)
	}

	if err := s.upsertUserActivities(ctx, rows); err != nil {
		return "", err
	}

	summary := fmt.Sprintf("synced %d eQSL user activity records", len(rows))
	s.logger.InfoContext(ctx, "synced eqsl user activity", "records", len(rows))
	return summary, nil
}

// LookupActivity returns all known service activity records for a callsign keyed by service name.
// If an exact portable/prefixed callsign is not found for a service, it falls back to the base callsign.
func (s *Service) LookupActivity(ctx context.Context, rawCall string) (map[string]model.UserActivity, error) {
	call := strings.ToUpper(strings.TrimSpace(rawCall))
	result := make(map[string]model.UserActivity)
	if call == "" {
		return result, nil
	}

	base := callsign.ParseCallsign(call).Base
	candidates := []string{call}
	if base != "" && base != call {
		candidates = append(candidates, base)
	}

	var rows []model.UserActivity
	if err := s.db.WithContext(ctx).Where("callsign IN ?", candidates).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("lookup user activity for %s: %w", call, err)
	}
	// Apply base callsign first so exact callsign matches always take precedence.
	for _, row := range rows {
		if row.Callsign == base && base != call {
			result[row.Service] = row
		}
	}
	for _, row := range rows {
		if row.Callsign == call {
			result[row.Service] = row
		}
	}
	return result, nil
}

// LookupActivities batch-loads LoTW and eQSL activity for a slice of callsigns
// in a single query, falling back to each callsign's base callsign when an exact
// portable/prefixed callsign is not present.
func (s *Service) LookupActivities(ctx context.Context, callsigns []string) (map[string]*model.QSOActivity, error) {
	out := make(map[string]*model.QSOActivity)
	if len(callsigns) == 0 {
		return out, nil
	}

	seen := make(map[string]struct{}, len(callsigns)*2)
	lookupSet := make([]string, 0, len(callsigns)*2)
	bases := make(map[string]string, len(callsigns))

	for _, raw := range callsigns {
		call := strings.ToUpper(strings.TrimSpace(raw))
		if call == "" {
			continue
		}
		if _, ok := seen[call]; !ok {
			seen[call] = struct{}{}
			lookupSet = append(lookupSet, call)
		}
		base := callsign.ParseCallsign(call).Base
		bases[call] = base
		if base != "" && base != call {
			if _, ok := seen[base]; !ok {
				seen[base] = struct{}{}
				lookupSet = append(lookupSet, base)
			}
		}
	}
	if len(lookupSet) == 0 {
		return out, nil
	}

	var rows []model.UserActivity
	if err := s.db.WithContext(ctx).Where("callsign IN ?", lookupSet).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("batch lookup user activities: %w", err)
	}

	byCallSvc := make(map[string]map[string]model.UserActivity, len(rows))
	for _, row := range rows {
		m, ok := byCallSvc[row.Callsign]
		if !ok {
			m = make(map[string]model.UserActivity, 2)
			byCallSvc[row.Callsign] = m
		}
		m[row.Service] = row
	}

	for call, base := range bases {
		exact := byCallSvc[call]
		fallback := byCallSvc[base]

		act := &model.QSOActivity{}
		if rec, ok := exact[serviceLoTW]; ok && rec.LastActivityAt != nil {
			act.LoTWLastUpload = rec.LastActivityAt.UTC().Format(time.RFC3339)
		} else if rec, ok := fallback[serviceLoTW]; ok && rec.LastActivityAt != nil {
			act.LoTWLastUpload = rec.LastActivityAt.UTC().Format(time.RFC3339)
		}

		if rec, ok := exact[serviceEQSL]; ok {
			act.EQSLAG = rec.EQSLAG
			if rec.LastActivityAt != nil {
				act.EQSLLastUpload = rec.LastActivityAt.UTC().Format(time.RFC3339)
			}
		} else if rec, ok := fallback[serviceEQSL]; ok {
			act.EQSLAG = rec.EQSLAG
			if rec.LastActivityAt != nil {
				act.EQSLLastUpload = rec.LastActivityAt.UTC().Format(time.RFC3339)
			}
		}

		if act.LoTWLastUpload != "" || act.EQSLLastUpload != "" || act.EQSLAG {
			out[call] = act
		}
	}
	return out, nil
}

func (s *Service) upsertUserActivities(ctx context.Context, rows []model.UserActivity) error {
	if len(rows) == 0 {
		return nil
	}

	for start := 0; start < len(rows); start += activityBatchSize {
		end := start + activityBatchSize
		if end > len(rows) {
			end = len(rows)
		}
		batch := rows[start:end]
		if err := s.db.WithContext(ctx).
			Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "service"}, {Name: "callsign"}},
				UpdateAll: true,
			}).
			Create(&batch).Error; err != nil {
			return fmt.Errorf("upsert user activities: %w", err)
		}
	}
	return nil
}

func isNewerActivity(candidate, existing *time.Time) bool {
	if candidate == nil {
		return false
	}
	if existing == nil {
		return true
	}
	return candidate.After(*existing)
}

func isEQSLHeader(rec []string) bool {
	first := strings.ToLower(strings.TrimSpace(rec[0]))
	return strings.Contains(first, "call")
}

func mapEQSLColumns(header []string) (callIdx, gridIdx, agIdx, dateIdx int) {
	callIdx, gridIdx, agIdx, dateIdx = 0, -1, -1, -1
	for i, col := range header {
		name := strings.ToLower(strings.TrimSpace(col))
		switch {
		case strings.Contains(name, "call"):
			callIdx = i
		case strings.Contains(name, "grid"):
			gridIdx = i
		case name == "ag" || strings.Contains(name, "authenticity"):
			agIdx = i
		case strings.Contains(name, "date") || strings.Contains(name, "upload") || strings.Contains(name, "update") || strings.Contains(name, "last"):
			dateIdx = i
		}
	}
	return callIdx, gridIdx, agIdx, dateIdx
}

func fieldAt(rec []string, idx int) string {
	if idx < 0 || idx >= len(rec) {
		return ""
	}
	return rec[idx]
}

func parseAGFlag(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "y", "yes", "1", "true", "ag":
		return true
	default:
		return false
	}
}
