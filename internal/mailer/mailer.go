// Package mailer sends transactional and notification emails over SMTP using
// live instance settings and envelope-encrypted credentials.
package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/config"
	"github.com/user00265/signalbook/internal/settings"
	"github.com/user00265/signalbook/internal/store/model"
)

const dialTimeout = 15 * time.Second

// Service sends SMTP emails configured through internal/settings.
type Service struct {
	settings *settings.Service
	db       *gorm.DB
	cfg      *config.Config
	logger   *slog.Logger
}

// NewService constructs a mailer service.
func NewService(settingsSvc *settings.Service, db *gorm.DB, cfg *config.Config, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		settings: settingsSvc,
		db:       db,
		cfg:      cfg,
		logger:   logger,
	}
}

func (s *Service) baseURL() string {
	if s.cfg == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(s.cfg.Server.BaseURL), "/")
}

// Send delivers a single plain-text email. If force is false and email is disabled,
// Send returns nil silently.
func (s *Service) Send(ctx context.Context, to, subject, body string, force bool) error {
	if s == nil || s.settings == nil {
		if force {
			return errors.New("mailer: settings service is not available")
		}
		return nil
	}
	to = strings.TrimSpace(to)
	if to == "" {
		return nil
	}

	appCfg, err := s.settings.Load(ctx)
	if err != nil {
		return fmt.Errorf("mailer: load settings: %w", err)
	}
	if !appCfg.EmailEnabled && !force {
		return nil
	}
	if strings.TrimSpace(appCfg.SMTPHost) == "" {
		return errors.New("mailer: SMTP host is not configured")
	}
	fromAddr := strings.TrimSpace(appCfg.EmailFromAddr)
	if fromAddr == "" {
		return errors.New("mailer: sender email address is not configured")
	}
	fromName := strings.TrimSpace(appCfg.EmailFromName)
	if fromName == "" {
		fromName = "Signal Book"
	}

	password, err := s.settings.SMTPPassword(ctx)
	if err != nil {
		return fmt.Errorf("mailer: load SMTP password: %w", err)
	}

	addr := net.JoinHostPort(appCfg.SMTPHost, strconv.Itoa(appCfg.SMTPPort))
	dialer := &net.Dialer{Timeout: dialTimeout}
	tlsCfg := &tls.Config{
		ServerName: appCfg.SMTPHost,
		MinVersion: tls.VersionTLS12,
	}

	var conn net.Conn
	if appCfg.SMTPEncryption == "tls" {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("mailer: dial %s: %w", addr, err)
	}

	client, err := smtp.NewClient(conn, appCfg.SMTPHost)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("mailer: smtp client: %w", err)
	}
	defer func() {
		_ = client.Close()
	}()

	if appCfg.SMTPEncryption == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("mailer: starttls: %w", err)
			}
		}
	}

	if appCfg.SMTPUsername != "" {
		auth := smtp.PlainAuth("", appCfg.SMTPUsername, password, appCfg.SMTPHost)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("mailer: smtp auth: %w", err)
		}
	}

	if err := client.Mail(fromAddr); err != nil {
		return fmt.Errorf("mailer: MAIL FROM: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("mailer: RCPT TO: %w", err)
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("mailer: DATA: %w", err)
	}

	msg := buildMessage(fromName, fromAddr, to, subject, body)
	if _, err := w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return fmt.Errorf("mailer: write body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mailer: finish DATA: %w", err)
	}
	if err := client.Quit(); err != nil {
		return fmt.Errorf("mailer: quit: %w", err)
	}
	return nil
}

func buildMessage(fromName, fromAddr, to, subject, body string) string {
	cleanHeader := func(s string) string {
		return strings.NewReplacer("\r", "", "\n", "").Replace(s)
	}
	var b strings.Builder
	b.WriteString("From: ")
	b.WriteString(cleanHeader(fromName))
	b.WriteString(" <")
	b.WriteString(cleanHeader(fromAddr))
	b.WriteString(">\r\n")
	b.WriteString("To: ")
	b.WriteString(cleanHeader(to))
	b.WriteString("\r\n")
	b.WriteString("Subject: ")
	b.WriteString(cleanHeader(subject))
	b.WriteString("\r\n")
	b.WriteString("Date: ")
	b.WriteString(time.Now().UTC().Format(time.RFC1123Z))
	b.WriteString("\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	return b.String()
}

func (s *Service) adminEmails(ctx context.Context) []string {
	if s == nil || s.db == nil {
		return nil
	}
	var admins []model.User
	if err := s.db.WithContext(ctx).
		Where("is_admin = ? AND disabled = ?", true, false).
		Find(&admins).Error; err != nil {
		s.logger.WarnContext(ctx, "failed to load admin emails", "error", err)
		return nil
	}
	emails := make([]string, 0, len(admins))
	for _, u := range admins {
		if e := strings.TrimSpace(u.Email); e != "" {
			emails = append(emails, e)
		}
	}
	return emails
}

func (s *Service) sendBestEffort(ctx context.Context, to, subject, body string) {
	if err := s.Send(ctx, to, subject, body, false); err != nil {
		s.logger.WarnContext(ctx, "failed to send notification email", "to", to, "subject", subject, "error", err)
	}
}

// SendTest sends a forced test email to verify SMTP configuration.
func (s *Service) SendTest(ctx context.Context, to string) error {
	body := fmt.Sprintf(
		"This is a test email from Signal Book.\n\nSent at %s UTC.\n",
		time.Now().UTC().Format("2006-01-02 15:04:05"),
	)
	return s.Send(ctx, to, "[Signal Book] SMTP test email", body, true)
}

// SendWelcome sends a welcome email to a newly registered user.
func (s *Service) SendWelcome(ctx context.Context, user model.User) {
	body := fmt.Sprintf(
		"Welcome to Signal Book, %s (%s).\n\nYour account is ready. Sign in at: %s\n",
		user.Username, user.ActiveCallsign, s.baseURL(),
	)
	s.sendBestEffort(ctx, user.Email, "[Signal Book] Welcome to Signal Book", body)
}

// SendInvite sends an invitation link to an admin-created user.
func (s *Service) SendInvite(ctx context.Context, user model.User, rawToken string) {
	link := s.baseURL() + "/?invite_token=" + rawToken
	body := fmt.Sprintf(
		"Hello %s,\n\nAn administrator created a Signal Book account for you (%s).\n"+
			"Set your password within 48 hours using this link:\n\n%s\n",
		user.Username, user.ActiveCallsign, link,
	)
	s.sendBestEffort(ctx, user.Email, "[Signal Book] You have been invited", body)
}

// SendPasswordReset sends a password reset link (only called when local auth is enabled).
func (s *Service) SendPasswordReset(ctx context.Context, user model.User, rawToken string) {
	link := s.baseURL() + "/?reset_token=" + rawToken
	body := fmt.Sprintf(
		"Hello %s,\n\nA password reset was requested for your Signal Book account.\n"+
			"Reset your password within 1 hour using this link:\n\n%s\n\n"+
			"If you did not request this, you can ignore this message.\n",
		user.Username, link,
	)
	s.sendBestEffort(ctx, user.Email, "[Signal Book] Password reset request", body)
}

// SendFailedLoginAlert notifies a user about a failed sign-in attempt on their account.
func (s *Service) SendFailedLoginAlert(ctx context.Context, user model.User, remoteIP string) {
	prefs := model.ParseUserPreferences(user.PreferencesJSON)
	if !prefs.EmailFailedLoginEnabled() {
		return
	}
	body := fmt.Sprintf(
		"Hello %s,\n\nA failed sign-in attempt was recorded for your Signal Book account.\n"+
			"Time: %s UTC\nSource IP: %s\n\n"+
			"You can toggle failed-login alerts in Settings > Preferences.\n",
		user.Username, time.Now().UTC().Format("2006-01-02 15:04:05"), remoteIP,
	)
	s.sendBestEffort(ctx, user.Email, "[Signal Book] Failed login attempt", body)
}

// SendAdminLockoutAlert notifies all active admins when a user account is locked out.
func (s *Service) SendAdminLockoutAlert(ctx context.Context, user model.User, attempts int, lockedUntil time.Time, remoteIP string) {
	body := fmt.Sprintf(
		"User account locked after %d failed login attempts.\n\n"+
			"Username: %s\nCallsign: %s\nSource IP: %s\nLocked until: %s UTC\n",
		attempts, user.Username, user.ActiveCallsign, remoteIP, lockedUntil.UTC().Format("2006-01-02 15:04:05"),
	)
	for _, adminEmail := range s.adminEmails(ctx) {
		s.sendBestEffort(ctx, adminEmail, fmt.Sprintf("[Signal Book] Account locked: %s", user.Username), body)
	}
}

// SendTaskErrorAlert notifies all active admins when a scheduled background task fails.
func (s *Service) SendTaskErrorAlert(ctx context.Context, taskName string, taskErr error) {
	if taskErr == nil {
		return
	}
	body := fmt.Sprintf(
		"Scheduled task %q failed at %s UTC.\n\nError: %s\n",
		taskName, time.Now().UTC().Format("2006-01-02 15:04:05"), taskErr.Error(),
	)
	for _, adminEmail := range s.adminEmails(ctx) {
		s.sendBestEffort(ctx, adminEmail, fmt.Sprintf("[Signal Book] Scheduled task failed: %s", taskName), body)
	}
}

// SendCredentialErrorAlert notifies a user when external service credentials fail during sync.
func (s *Service) SendCredentialErrorAlert(ctx context.Context, user model.User, provider, detail string) {
	body := fmt.Sprintf(
		"Hello %s,\n\nYour %s credentials failed during background sync at %s UTC.\n\n"+
			"Details: %s\n\nPlease verify or update your credentials in Settings > Sync & LoTW.\n",
		user.Username, provider, time.Now().UTC().Format("2006-01-02 15:04:05"), detail,
	)
	s.sendBestEffort(ctx, user.Email, fmt.Sprintf("[Signal Book] %s credentials failed", provider), body)
}

// SendDailyQSLDigest sends a daily summary of newly confirmed QSOs to an opted-in user.
func (s *Service) SendDailyQSLDigest(ctx context.Context, user model.User, lines []string) {
	if len(lines) == 0 {
		return
	}
	body := fmt.Sprintf(
		"Hello %s,\n\nYou received %d new QSL confirmation(s) in the last 24 hours:\n\n%s\n\n"+
			"Manage digest settings in Settings > Preferences.\n",
		user.Username, len(lines), strings.Join(lines, "\n"),
	)
	s.sendBestEffort(ctx, user.Email, fmt.Sprintf("[Signal Book] Daily QSL digest (%d new)", len(lines)), body)
}

// SendContestReminder notifies an opted-in user about upcoming watched contests.
func (s *Service) SendContestReminder(ctx context.Context, user model.User, lines []string) {
	if len(lines) == 0 {
		return
	}
	body := fmt.Sprintf(
		"Hello %s,\n\nUpcoming contests on your watch list:\n\n%s\n\n"+
			"Manage contest reminders in Settings > Preferences.\n",
		user.Username, strings.Join(lines, "\n"),
	)
	s.sendBestEffort(ctx, user.Email, "[Signal Book] Upcoming contest reminder", body)
}

// SendOQRSNotification notifies a logbook's operator(s) about a new OQRS QSL request.
func (s *Service) SendOQRSNotification(ctx context.Context, to, logbookCall, requesterCall, band, mode, note string) {
	body := fmt.Sprintf(
		"New OQRS request for logbook %s.\n\nRequester: %s\nBand/Mode: %s %s\nNote: %s\n",
		logbookCall, requesterCall, band, mode, note,
	)
	s.sendBestEffort(ctx, to, fmt.Sprintf("[Signal Book] New OQRS request for %s from %s", logbookCall, requesterCall), body)
}
