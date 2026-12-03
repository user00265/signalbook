package refdata

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/httpx"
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
	feedKeyHamsatUpcoming  = "hamsat_upcoming"

	hamsatCacheTTL         = 10 * time.Minute
	hamsatLeasePrefix      = "refdata:hamsat:"
	hamsatLeaseTTL         = 30 * time.Second
	maxHamsatResponseBytes = 10 << 20
)

// ContestItem is a normalized entry from the WA7BNM Contest Calendar RSS feed.
type ContestItem struct {
	Title       string     `json:"title"`
	Link        string     `json:"link"`
	Description string     `json:"description"`
	GUID        string     `json:"guid,omitempty"`
	PubDate     string     `json:"pub_date,omitempty"`
	StartUTC    *time.Time `json:"start_utc,omitempty"`
	EndUTC      *time.Time `json:"end_utc,omitempty"`
	InProgress  bool       `json:"in_progress,omitempty"`
}

var (
	// Matches single-day WA7BNM format: "0200Z-0330Z, Dec 2"
	reContestSameDay = regexp.MustCompile(`(?i)(\d{4})Z\s*-\s*(\d{4})Z,\s*([A-Za-z]{3})\s+(\d{1,2})`)
	// Matches multi-day WA7BNM format: "0000Z, Dec 5 to 2359Z, Dec 6"
	reContestMultiDay = regexp.MustCompile(`(?i)(\d{4})Z,\s*([A-Za-z]{3})\s+(\d{1,2})\s+to\s+(\d{4})Z,\s*([A-Za-z]{3})\s+(\d{1,2})`)
)

// EnrichContestWindow parses WA7BNM's human-readable UTC window description into
// StartUTC, EndUTC, and InProgress relative to now.
func EnrichContestWindow(item *ContestItem, now time.Time) {
	if item == nil {
		return
	}
	now = now.UTC()
	if item.StartUTC != nil && item.EndUTC != nil {
		item.InProgress = !now.Before(*item.StartUTC) && now.Before(*item.EndUTC)
		return
	}
	desc := strings.TrimSpace(item.Description)
	if desc == "" {
		return
	}

	parseMonthDayTime := func(hhmm, monStr, dayStr string, refYear int) (time.Time, bool) {
		t, err := time.Parse("Jan 2 1504 2006", fmt.Sprintf("%s %s %s %d", monStr, dayStr, hhmm, refYear))
		if err != nil {
			return time.Time{}, false
		}
		return t.UTC(), true
	}

	year := now.Year()
	if m := reContestMultiDay.FindStringSubmatch(desc); len(m) == 7 {
		start, ok1 := parseMonthDayTime(m[1], m[2], m[3], year)
		end, ok2 := parseMonthDayTime(m[4], m[5], m[6], year)
		if ok1 && ok2 {
			// Handle year rollover (e.g. Dec -> Jan or viewing Jan contests in Dec).
			if start.Sub(now) < -180*24*time.Hour {
				start = start.AddDate(1, 0, 0)
				end = end.AddDate(1, 0, 0)
			}
			if end.Before(start) {
				end = end.AddDate(1, 0, 0)
			}
			item.StartUTC = &start
			item.EndUTC = &end
			item.InProgress = !now.Before(start) && now.Before(end)
		}
		return
	}

	if m := reContestSameDay.FindStringSubmatch(desc); len(m) == 5 {
		start, ok1 := parseMonthDayTime(m[1], m[3], m[4], year)
		end, ok2 := parseMonthDayTime(m[2], m[3], m[4], year)
		if ok1 && ok2 {
			if start.Sub(now) < -180*24*time.Hour {
				start = start.AddDate(1, 0, 0)
				end = end.AddDate(1, 0, 0)
			}
			if end.Before(start) {
				end = end.AddDate(0, 0, 1)
			}
			item.StartUTC = &start
			item.EndUTC = &end
			item.InProgress = !now.Before(start) && now.Before(end)
		}
	}
}

// DXpeditionItem is a normalized entry from the NG3K ADXO XML feed.
type DXpeditionItem struct {
	Title       string `json:"title"`
	Link        string `json:"link"`
	Description string `json:"description"`
	PubDate     string `json:"pub_date,omitempty"`
	StartDate   string `json:"start_date,omitempty"`
	EndDate     string `json:"end_date,omitempty"`
	InProgress  bool   `json:"in_progress,omitempty"`
	Ended       bool   `json:"-"`
}

var (
	// Cross-year: "Nov 26, 2026-Jan 6, 2027"
	reDXPCrossYear = regexp.MustCompile(`(?i)\b([A-Za-z]{3}\s+\d{1,2},\s*\d{4})\s*-\s*([A-Za-z]{3}\s+\d{1,2},\s*\d{4})\b`)
	// Cross-month: "Oct 22-Dec 2, 2026"
	reDXPCrossMonth = regexp.MustCompile(`(?i)\b([A-Za-z]{3})\s+(\d{1,2})\s*-\s*([A-Za-z]{3})\s+(\d{1,2}),\s*(\d{4})\b`)
	// Same-month: "Dec 5-15, 2026"
	reDXPSameMonth = regexp.MustCompile(`(?i)\b([A-Za-z]{3})\s+(\d{1,2})\s*-\s*(\d{1,2}),\s*(\d{4})\b`)
	// Single-day: "Dec 5, 2026"
	reDXPSingleDay = regexp.MustCompile(`(?i)\b([A-Za-z]{3}\s+\d{1,2},\s*\d{4})\b`)
)

// EnrichDXpeditionWindow parses NG3K ADXO date ranges into StartDate, EndDate,
// InProgress, and Ended relative to today's UTC date.
func EnrichDXpeditionWindow(item *DXpeditionItem, now time.Time) {
	if item == nil {
		return
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)

	var startTime, endTime *time.Time
	if item.StartDate != "" && item.EndDate != "" {
		startTime = ParseFlexibleTime(item.StartDate)
		endTime = ParseFlexibleTime(item.EndDate)
	}
	if startTime == nil || endTime == nil {
		text := item.Title + " " + item.Description
		switch {
		case reDXPCrossYear.MatchString(text):
			m := reDXPCrossYear.FindStringSubmatch(text)
			startTime = ParseFlexibleTime(m[1])
			endTime = ParseFlexibleTime(m[2])
		case reDXPCrossMonth.MatchString(text):
			m := reDXPCrossMonth.FindStringSubmatch(text)
			startTime = ParseFlexibleTime(fmt.Sprintf("%s %s, %s", m[1], m[2], m[5]))
			endTime = ParseFlexibleTime(fmt.Sprintf("%s %s, %s", m[3], m[4], m[5]))
		case reDXPSameMonth.MatchString(text):
			m := reDXPSameMonth.FindStringSubmatch(text)
			startTime = ParseFlexibleTime(fmt.Sprintf("%s %s, %s", m[1], m[2], m[4]))
			endTime = ParseFlexibleTime(fmt.Sprintf("%s %s, %s", m[1], m[3], m[4]))
		case reDXPSingleDay.MatchString(text):
			m := reDXPSingleDay.FindStringSubmatch(text)
			startTime = ParseFlexibleTime(m[1])
			endTime = startTime
		}
	}

	if startTime == nil || endTime == nil {
		return
	}
	startDay := time.Date(startTime.Year(), startTime.Month(), startTime.Day(), 0, 0, 0, 0, time.UTC)
	endDay := time.Date(endTime.Year(), endTime.Month(), endTime.Day(), 0, 0, 0, 0, time.UTC)
	item.StartDate = startDay.Format("2006-01-02")
	item.EndDate = endDay.Format("2006-01-02")
	item.InProgress = !today.Before(startDay) && !today.After(endDay)
	item.Ended = today.After(endDay)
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

// FetchHamsatUpcoming returns upcoming satellite activation alerts from Hamsat,
// backed by a 10-minute feed_caches entry and a short distributed lease.
// If bearerToken is non-empty, it is sent as an Authorization Bearer header and
// cached under a token-scoped key. On upstream failure, any cached stale payload
// is returned instead of failing.
func (s *Service) FetchHamsatUpcoming(ctx context.Context, bearerToken string) ([]byte, error) {
	token := strings.TrimSpace(bearerToken)
	cacheKey := feedKeyHamsatUpcoming
	if token != "" {
		sum := sha256.Sum256([]byte(token))
		cacheKey = feedKeyHamsatUpcoming + ":" + hex.EncodeToString(sum[:8])
	}

	var stalePayload []byte
	if s.db != nil {
		if cached, err := s.GetFeedCache(ctx, cacheKey); err == nil {
			if payload := strings.TrimSpace(cached.Payload); payload != "" {
				stalePayload = []byte(payload)
				if !cached.Stale && time.Since(cached.FetchedAt) < hamsatCacheTTL {
					return stalePayload, nil
				}
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) && s.logger != nil {
			s.logger.WarnContext(ctx, "failed to load Hamsat feed cache", "key", cacheKey, "err", err)
		}
	}

	if s.leases != nil {
		leaseName := hamsatLeasePrefix + cacheKey
		holderID := s.instanceID()
		acquired, leaseErr := s.leases.Acquire(ctx, leaseName, holderID, hamsatLeaseTTL)
		if leaseErr != nil {
			if s.logger != nil {
				s.logger.WarnContext(ctx, "failed to acquire Hamsat lease", "lease", leaseName, "err", leaseErr)
			}
			if len(stalePayload) > 0 {
				return stalePayload, nil
			}
		} else if !acquired {
			if len(stalePayload) > 0 {
				return stalePayload, nil
			}
			return nil, errors.New("refdata: Hamsat fetch already in progress")
		} else {
			defer func() {
				if relErr := s.leases.Release(context.WithoutCancel(ctx), leaseName, holderID); relErr != nil && s.logger != nil {
					s.logger.WarnContext(ctx, "failed to release Hamsat lease", "lease", leaseName, "err", relErr)
				}
			}()

			// Re-check cache after acquiring the lease in case another replica just refreshed it.
			if s.db != nil {
				if cached, err := s.GetFeedCache(ctx, cacheKey); err == nil {
					if payload := strings.TrimSpace(cached.Payload); payload != "" {
						stalePayload = []byte(payload)
						if !cached.Stale && time.Since(cached.FetchedAt) < hamsatCacheTTL {
							return stalePayload, nil
						}
					}
				}
			}
		}
	}

	trimmed, fetchErr := s.fetchHamsatUpcomingHTTP(ctx, token)
	if fetchErr != nil {
		if s.db != nil {
			s.markFeedStale(ctx, cacheKey, fetchErr)
		}
		if len(stalePayload) > 0 {
			if s.logger != nil {
				s.logger.WarnContext(ctx, "serving stale Hamsat cache after upstream error", "key", cacheKey, "err", fetchErr)
			}
			return stalePayload, nil
		}
		return nil, fetchErr
	}

	if s.db != nil {
		if cacheErr := s.upsertFeedCache(ctx, cacheKey, string(trimmed), time.Now().UTC()); cacheErr != nil && s.logger != nil {
			s.logger.WarnContext(ctx, "failed to cache Hamsat upcoming feed", "key", cacheKey, "err", cacheErr)
		}
	}
	return trimmed, nil
}

func (s *Service) fetchHamsatUpcomingHTTP(ctx context.Context, token string) ([]byte, error) {
	if s.httpClient == nil {
		return nil, errors.New("http client is required")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, hamsatUpcomingURL, nil)
	if err != nil {
		return nil, fmt.Errorf("refdata: build Hamsat request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("refdata: request Hamsat upcoming: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		ra, _ := httpx.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		return nil, &HTTPStatusError{
			URL:        hamsatUpcomingURL,
			StatusCode: resp.StatusCode,
			RetryAfter: ra,
		}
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
