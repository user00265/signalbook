package refdata

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/store/model"
)

const (
	contestCalendarURL = "https://www.contestcalendar.com/calendar.rss"
	dxpeditionsURL     = "https://www.ng3k.com/adxo.xml"
	amsatStatusURL     = "https://status.amsat.org/api/v1/reports.php?hours=24&limit=500"
	hamsatUpcomingURL  = "https://hams.at/api/alerts/upcoming"

	feedKeyContestCalendar = "contest_calendar"
	feedKeyDXpeditions     = "dxpeditions"
	feedKeyAMSATStatus     = "amsat_status"

	maxHamsatResponseBytes = 10 << 20
)

// ContestItem is a normalized entry from the WA7BNM Contest Calendar RSS feed.
type ContestItem struct {
	Title       string `json:"title"`
	Link        string `json:"link"`
	Description string `json:"description"`
	GUID        string `json:"guid,omitempty"`
	PubDate     string `json:"pub_date,omitempty"`
}

// DXpeditionItem is a normalized entry from the NG3K ADXO XML feed.
type DXpeditionItem struct {
	Title       string `json:"title"`
	Link        string `json:"link"`
	Description string `json:"description"`
	PubDate     string `json:"pub_date,omitempty"`
}

type rssFeed struct {
	Channel struct {
		Items []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			Description string `xml:"description"`
			GUID        string `xml:"guid"`
			PubDate     string `xml:"pubDate"`
		} `xml:"item"`
	} `xml:"channel"`
}

// SyncContestCalendar fetches the WA7BNM Contest Calendar RSS feed and caches normalized JSON.
func (s *Service) SyncContestCalendar(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, contestCalendarURL)
	if err != nil {
		s.markFeedStale(ctx, feedKeyContestCalendar, err)
		return "", fmt.Errorf("refdata: fetch contest calendar: %w", err)
	}

	var rss rssFeed
	if err := xml.Unmarshal(raw, &rss); err != nil {
		s.markFeedStale(ctx, feedKeyContestCalendar, err)
		return "", fmt.Errorf("refdata: parse contest calendar RSS: %w", err)
	}

	items := make([]ContestItem, 0, len(rss.Channel.Items))
	for _, it := range rss.Channel.Items {
		title := strings.TrimSpace(it.Title)
		if title == "" {
			continue
		}
		items = append(items, ContestItem{
			Title:       title,
			Link:        strings.TrimSpace(it.Link),
			Description: strings.Join(strings.Fields(it.Description), " "),
			GUID:        strings.TrimSpace(it.GUID),
			PubDate:     strings.TrimSpace(it.PubDate),
		})
	}

	payload, err := json.Marshal(items)
	if err != nil {
		return "", fmt.Errorf("refdata: marshal contest calendar JSON: %w", err)
	}

	if err := s.upsertFeedCache(ctx, feedKeyContestCalendar, string(payload), time.Now().UTC()); err != nil {
		return "", fmt.Errorf("refdata: cache contest calendar: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced contest calendar", "count", len(items))
	}
	return fmt.Sprintf("synced %d contest calendar items", len(items)), nil
}

// SyncDXpeditions fetches the NG3K ADXO XML feed and caches normalized JSON.
func (s *Service) SyncDXpeditions(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, dxpeditionsURL)
	if err != nil {
		s.markFeedStale(ctx, feedKeyDXpeditions, err)
		return "", fmt.Errorf("refdata: fetch DXpeditions: %w", err)
	}

	var rss rssFeed
	if err := xml.Unmarshal(raw, &rss); err != nil {
		s.markFeedStale(ctx, feedKeyDXpeditions, err)
		return "", fmt.Errorf("refdata: parse ADXO XML: %w", err)
	}

	items := make([]DXpeditionItem, 0, len(rss.Channel.Items))
	for _, it := range rss.Channel.Items {
		title := strings.TrimSpace(it.Title)
		if title == "" {
			continue
		}
		items = append(items, DXpeditionItem{
			Title:       title,
			Link:        strings.TrimSpace(it.Link),
			Description: strings.Join(strings.Fields(it.Description), " "),
			PubDate:     strings.TrimSpace(it.PubDate),
		})
	}

	payload, err := json.Marshal(items)
	if err != nil {
		return "", fmt.Errorf("refdata: marshal DXpeditions JSON: %w", err)
	}

	if err := s.upsertFeedCache(ctx, feedKeyDXpeditions, string(payload), time.Now().UTC()); err != nil {
		return "", fmt.Errorf("refdata: cache DXpeditions: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced DXpeditions", "count", len(items))
	}
	return fmt.Sprintf("synced %d DXpedition announcements", len(items)), nil
}

// SyncAMSATStatus fetches recent AMSAT satellite status reports, validates JSON, and caches them.
func (s *Service) SyncAMSATStatus(ctx context.Context) (string, error) {
	raw, err := s.fetchBytes(ctx, amsatStatusURL)
	if err != nil {
		s.markFeedStale(ctx, feedKeyAMSATStatus, err)
		return "", fmt.Errorf("refdata: fetch AMSAT status: %w", err)
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		parseErr := errors.New("invalid JSON payload from AMSAT status")
		s.markFeedStale(ctx, feedKeyAMSATStatus, parseErr)
		return "", fmt.Errorf("refdata: %w", parseErr)
	}

	if err := s.upsertFeedCache(ctx, feedKeyAMSATStatus, string(trimmed), time.Now().UTC()); err != nil {
		return "", fmt.Errorf("refdata: cache AMSAT status: %w", err)
	}

	if s.logger != nil {
		s.logger.InfoContext(ctx, "synced AMSAT status", "bytes", len(trimmed))
	}
	return fmt.Sprintf("synced AMSAT status (%d bytes)", len(trimmed)), nil
}

// FetchHamsatUpcoming fetches upcoming satellite activation alerts from Hamsat.
// If bearerToken is non-empty, it is sent as an Authorization Bearer header.
func (s *Service) FetchHamsatUpcoming(ctx context.Context, bearerToken string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, hamsatUpcomingURL, nil)
	if err != nil {
		return nil, fmt.Errorf("refdata: build Hamsat request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if token := strings.TrimSpace(bearerToken); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("refdata: request Hamsat upcoming: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("refdata: Hamsat returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxHamsatResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("refdata: read Hamsat response: %w", err)
	}
	if len(body) > maxHamsatResponseBytes {
		return nil, errors.New("refdata: Hamsat response exceeds size limit")
	}

	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return nil, errors.New("refdata: invalid JSON response from Hamsat")
	}
	return trimmed, nil
}

// GetFeedCache retrieves a cached reference feed by its key.
func (s *Service) GetFeedCache(ctx context.Context, key string) (model.FeedCache, error) {
	var row model.FeedCache
	if err := s.db.WithContext(ctx).Where("feed_key = ?", key).First(&row).Error; err != nil {
		return model.FeedCache{}, err
	}
	return row, nil
}

func (s *Service) upsertFeedCache(ctx context.Context, key, payload string, fetchedAt time.Time) error {
	row := model.FeedCache{
		FeedKey:   key,
		Payload:   payload,
		FetchedAt: fetchedAt,
		Stale:     false,
		LastError: "",
	}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "feed_key"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"payload",
			"fetched_at",
			"stale",
			"last_error",
		}),
	}).Create(&row).Error
}

func (s *Service) markFeedStale(ctx context.Context, key string, fetchErr error) {
	if fetchErr == nil {
		return
	}
	_ = s.db.WithContext(ctx).Model(&model.FeedCache{}).
		Where("feed_key = ?", key).
		Updates(map[string]any{
			"stale":      true,
			"last_error": fetchErr.Error(),
		}).Error
}
