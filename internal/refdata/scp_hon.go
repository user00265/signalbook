package refdata

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/store/model"
)

const (
	clubLogSCPURL     = "https://cdn.clublog.org/clublog.scp.gz"
	masterSCPFallback = "https://www.supercheckpartial.com/MASTER.SCP"
	hamsOfNoteURL     = "https://ham2k.com/data/hams-of-note.txt"
	scpBatchSize      = 1000
	honBatchSize      = 500
)

var markdownLinkPattern = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)

// SyncSCP fetches Super Check Partial callsigns from ClubLog (falling back to MASTER.SCP)
// and replaces scp_callsigns in batches.
func (s *Service) SyncSCP(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, clubLogSCPURL)
	source := "clublog"
	if err != nil {
		s.logger.WarnContext(ctx, "clublog scp fetch failed, falling back to master scp", "err", err)
		raw, err = s.fetchBytes(ctx, masterSCPFallback)
		if err != nil {
			return "", fmt.Errorf("fetch scp fallback: %w", err)
		}
		source = "supercheckpartial"
	}

	plain, err := gunzipIfNeeded(raw)
	if err != nil {
		return "", fmt.Errorf("decompress scp data: %w", err)
	}

	seen := make(map[string]struct{})
	rows := make([]model.SCPCallsign, 0)

	scanner := bufio.NewScanner(bytes.NewReader(plain))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		call := strings.ToUpper(line)
		if len(call) > 32 {
			continue
		}
		if _, dup := seen[call]; dup {
			continue
		}
		seen[call] = struct{}{}
		rows = append(rows, model.SCPCallsign{
			Callsign: call,
			Source:   source,
		})
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("scan scp data: %w", err)
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.SCPCallsign{}).Error; err != nil {
			return fmt.Errorf("clear scp_callsigns: %w", err)
		}
		if len(rows) > 0 {
			if err := tx.CreateInBatches(rows, scpBatchSize).Error; err != nil {
				return fmt.Errorf("insert scp_callsigns: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	summary := fmt.Sprintf("synced %d SCP callsigns from %s", len(rows), source)
	s.logger.InfoContext(ctx, "synced super check partial list", "source", source, "callsigns", len(rows))
	return summary, nil
}

// SyncHamsOfNote fetches the Ham2K Hams of Note list and replaces hams_of_note in batches.
func (s *Service) SyncHamsOfNote(ctx context.Context) (string, error) {
	feedURL := hamsOfNoteURL
	if s.cfg.Settings != nil {
		if appCfg, err := s.cfg.Settings.Load(ctx); err == nil && strings.TrimSpace(appCfg.HamsOfNoteURL) != "" {
			feedURL = strings.TrimSpace(appCfg.HamsOfNoteURL)
		}
	}
	raw, err := s.fetchBytes(ctx, feedURL)
	if err != nil {
		return "", err
	}

	seen := make(map[string]struct{})
	rows := make([]model.HamOfNote, 0)

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		call, rest, found := strings.Cut(line, " ")
		if !found {
			call = line
			rest = ""
		}
		call = strings.ToUpper(strings.TrimSpace(call))
		if call == "" || len(call) > 32 {
			continue
		}
		if _, dup := seen[call]; dup {
			continue
		}
		seen[call] = struct{}{}

		desc, linkName, linkURL := parseHamOfNoteDetails(rest)
		rows = append(rows, model.HamOfNote{
			Callsign:    call,
			Description: truncateString(desc, 256),
			LinkName:    truncateString(linkName, 256),
			LinkURL:     truncateString(linkURL, 256),
		})
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("scan hams of note data: %w", err)
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.HamOfNote{}).Error; err != nil {
			return fmt.Errorf("clear hams_of_note: %w", err)
		}
		if len(rows) > 0 {
			if err := tx.CreateInBatches(rows, honBatchSize).Error; err != nil {
				return fmt.Errorf("insert hams_of_note: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}

	summary := fmt.Sprintf("synced %d hams of note", len(rows))
	s.logger.InfoContext(ctx, "synced hams of note", "records", len(rows))
	return summary, nil
}

func parseHamOfNoteDetails(rest string) (description, linkName, linkURL string) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return "", "", ""
	}

	loc := markdownLinkPattern.FindStringSubmatchIndex(rest)
	if loc == nil {
		return rest, "", ""
	}

	linkName = strings.TrimSpace(rest[loc[2]:loc[3]])
	linkURL = strings.TrimSpace(rest[loc[4]:loc[5]])
	desc := strings.TrimSpace(rest[:loc[0]] + " " + rest[loc[1]:])
	desc = strings.Join(strings.Fields(desc), " ")
	return desc, linkName, linkURL
}
