package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/mailer"
	"github.com/user00265/signalbook/internal/queue"
	"github.com/user00265/signalbook/internal/store/model"
)

// Task type identifiers for daily notification email jobs.
const (
	TaskDailyQSLDigest   = "notifications.daily_qsl_digest"
	TaskContestReminders = "notifications.contest_reminders"
)

func looksLikeCredentialError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"401", "403", "unauthorized", "forbidden",
		"invalid api", "invalid key", "invalid password", "invalid credentials",
		"authentication failed", "login failed", "bad password", "expired",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// RegisterNotificationTasks registers the daily QSL digest and upcoming contest
// reminder background jobs on rt.
func RegisterNotificationTasks(rt *Runtime, db *gorm.DB, mail *mailer.Service, logger *slog.Logger) {
	if rt == nil || db == nil || mail == nil {
		return
	}
	if logger == nil {
		logger = slog.Default()
	}

	rt.Register(TaskDailyQSLDigest, func(ctx context.Context, _ queue.Job) error {
		return runDailyQSLDigest(ctx, db, mail, logger)
	})
	rt.RegisterSchedule(ScheduledTask{
		Name:     TaskDailyQSLDigest,
		TaskType: TaskDailyQSLDigest,
		Interval: 24 * time.Hour,
		LeaseTTL: 23 * time.Hour,
	})

	rt.Register(TaskContestReminders, func(ctx context.Context, _ queue.Job) error {
		return runContestReminders(ctx, db, mail, logger)
	})
	rt.RegisterSchedule(ScheduledTask{
		Name:     TaskContestReminders,
		TaskType: TaskContestReminders,
		Interval: 24 * time.Hour,
		LeaseTTL: 23 * time.Hour,
	})
}

func runDailyQSLDigest(ctx context.Context, db *gorm.DB, mail *mailer.Service, logger *slog.Logger) error {
	var users []model.User
	if err := db.WithContext(ctx).Where("disabled = ?", false).Find(&users).Error; err != nil {
		return fmt.Errorf("worker: load users for qsl digest: %w", err)
	}

	since := time.Now().UTC().Add(-24 * time.Hour)
	sent := 0
	for _, u := range users {
		prefs := model.ParseUserPreferences(u.PreferencesJSON)
		if !prefs.EmailQSLDigest || strings.TrimSpace(u.Email) == "" {
			continue
		}

		var memberships []model.LogbookMember
		if err := db.WithContext(ctx).Where("user_id = ?", u.ID).Find(&memberships).Error; err != nil || len(memberships) == 0 {
			continue
		}
		lbIDs := make([]string, 0, len(memberships))
		for _, m := range memberships {
			lbIDs = append(lbIDs, m.LogbookID)
		}

		var qsos []model.QSO
		err := db.WithContext(ctx).
			Where("logbook_id IN ? AND updated_at >= ? AND (qsl_rcvd IN ('Y', 'V') OR lotw_qsl_rcvd IN ('Y', 'V') OR eqsl_qsl_rcvd IN ('Y', 'V') OR qrz_qsl_rcvd IN ('Y', 'V') OR clublog_qsl_rcvd IN ('Y', 'V') OR dcl_qsl_rcvd IN ('Y', 'V'))", lbIDs, since).
			Order("qso_start DESC").
			Limit(50).
			Find(&qsos).Error
		if err != nil || len(qsos) == 0 {
			continue
		}

		lines := make([]string, 0, len(qsos))
		for _, q := range qsos {
			lines = append(lines, fmt.Sprintf("- %s  %s  %s  %s UTC", q.Call, q.Band, q.Mode, q.QSOStart.UTC().Format("2006-01-02 15:04")))
		}
		mail.SendDailyQSLDigest(ctx, u, lines)
		sent++
	}

	logger.InfoContext(ctx, "daily qsl digest completed", "recipients", sent)
	return nil
}

type cachedContestItem struct {
	Title       string `json:"title"`
	Link        string `json:"link"`
	Description string `json:"description"`
	PubDate     string `json:"pub_date"`
}

func runContestReminders(ctx context.Context, db *gorm.DB, mail *mailer.Service, logger *slog.Logger) error {
	var cache model.FeedCache
	if err := db.WithContext(ctx).Where("feed_key = ?", "contest_calendar").First(&cache).Error; err != nil {
		return nil
	}
	var events []cachedContestItem
	if err := json.Unmarshal([]byte(cache.Payload), &events); err != nil || len(events) == 0 {
		return nil
	}

	var users []model.User
	if err := db.WithContext(ctx).Where("disabled = ?", false).Find(&users).Error; err != nil {
		return fmt.Errorf("worker: load users for contest reminders: %w", err)
	}

	sent := 0
	for _, u := range users {
		prefs := model.ParseUserPreferences(u.PreferencesJSON)
		if !prefs.EmailContestReminders || len(prefs.WatchedContests) == 0 || strings.TrimSpace(u.Email) == "" {
			continue
		}

		var matched []string
		for _, ev := range events {
			haystack := strings.ToLower(ev.Title + " " + ev.Description)
			for _, watched := range prefs.WatchedContests {
				w := strings.ToLower(strings.TrimSpace(watched))
				if w != "" && strings.Contains(haystack, w) {
					line := "- " + ev.Title
					if ev.Description != "" {
						line += " (" + ev.Description + ")"
					}
					if ev.Link != "" {
						line += " " + ev.Link
					}
					matched = append(matched, line)
					break
				}
			}
		}
		if len(matched) > 0 {
			mail.SendContestReminder(ctx, u, matched)
			sent++
		}
	}

	logger.InfoContext(ctx, "contest reminders completed", "recipients", sent)
	return nil
}
