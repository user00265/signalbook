package model

import (
	"encoding/json"
	"strings"
	"time"
)

// InstanceSecret stores an envelope-encrypted instance-wide secret (such as SMTP password).
type InstanceSecret struct {
	ID        string    `gorm:"type:char(36);primaryKey" json:"id"`
	Key       string    `gorm:"type:varchar(64);not null;uniqueIndex" json:"key"`
	Value     string    `gorm:"type:text;not null" encrypt:"true" json:"-"`
	UpdatedAt time.Time `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for InstanceSecret.
func (InstanceSecret) TableName() string {
	return "instance_secrets"
}

// UserTokenPurpose identifies the flow a single-use user token authorizes.
const (
	TokenPurposeInvite        = "invite"
	TokenPurposePasswordReset = "password_reset"
)

// UserToken stores a hashed single-use token for user invites or password resets.
type UserToken struct {
	ID        string     `gorm:"type:char(36);primaryKey" json:"id"`
	UserID    string     `gorm:"type:char(36);not null;index" json:"user_id"`
	Purpose   string     `gorm:"type:varchar(32);not null;index" json:"purpose"`
	TokenHash string     `gorm:"type:char(64);not null;uniqueIndex" json:"-"`
	ExpiresAt time.Time  `gorm:"not null;index" json:"expires_at"`
	UsedAt    *time.Time `gorm:"" json:"used_at,omitempty"`
	CreatedAt time.Time  `gorm:"not null" json:"created_at"`
}

// TableName returns the database table name for UserToken.
func (UserToken) TableName() string {
	return "user_tokens"
}

// AppMode controls whether an ADIF mode or submode is enabled for logging on this instance.
type AppMode struct {
	Mode      string    `gorm:"type:varchar(32);primaryKey" json:"mode"`
	Submode   string    `gorm:"type:varchar(32);primaryKey" json:"submode"`
	Enabled   bool      `gorm:"not null;default:true" json:"enabled"`
	UpdatedAt time.Time `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for AppMode.
func (AppMode) TableName() string {
	return "app_modes"
}

// AppContest defines a contest available for logging and upcoming contest reminders.
type AppContest struct {
	ID        string    `gorm:"type:char(36);primaryKey" json:"id"`
	ADIFID    string    `gorm:"type:varchar(64);not null;uniqueIndex" json:"adif_id"`
	Name      string    `gorm:"type:varchar(128);not null" json:"name"`
	Enabled   bool      `gorm:"not null;default:true" json:"enabled"`
	UpdatedAt time.Time `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for AppContest.
func (AppContest) TableName() string {
	return "app_contests"
}

// UserPreferences holds per-user UI, radio, callbook, and email notification preferences.
// Empty string or nil overrides fall back to the instance defaults.
type UserPreferences struct {
	Palette               string   `json:"palette,omitempty"`
	Units                 string   `json:"units,omitempty"`
	DateFormat            string   `json:"date_format,omitempty"`
	CallbookOrder         []string `json:"callbook_order,omitempty"`
	RadioTimeoutSec       int      `json:"radio_timeout_sec,omitempty"`
	ShowDashboardMap      *bool    `json:"show_dashboard_map,omitempty"`
	EmailFailedLogin      *bool    `json:"email_failed_login,omitempty"`
	EmailQSLDigest        bool     `json:"email_qsl_digest"`
	EmailContestReminders bool     `json:"email_contest_reminders"`
	WatchedContests       []string `json:"watched_contests,omitempty"`
}

// ParseUserPreferences decodes a user's JSON preferences column, returning zero defaults on empty/invalid JSON.
func ParseUserPreferences(raw string) UserPreferences {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return UserPreferences{}
	}
	var p UserPreferences
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return UserPreferences{}
	}
	return p
}

// EmailFailedLoginEnabled reports whether failed-login alert emails are enabled for this user (default true).
func (p UserPreferences) EmailFailedLoginEnabled() bool {
	if p.EmailFailedLogin == nil {
		return true
	}
	return *p.EmailFailedLogin
}
