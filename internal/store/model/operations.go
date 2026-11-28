package model

import "time"

// OIDCIdentity links an external OpenID Connect subject to a local Signal Book user.
type OIDCIdentity struct {
	ID             string     `gorm:"type:char(36);primaryKey" json:"id"`
	UserID         string     `gorm:"type:char(36);not null;index" json:"user_id"`
	Issuer         string     `gorm:"type:varchar(255);not null;uniqueIndex:idx_oidc_iss_sub,priority:1" json:"issuer"`
	Subject        string     `gorm:"type:varchar(255);not null;uniqueIndex:idx_oidc_iss_sub,priority:2" json:"subject"`
	Email          string     `gorm:"type:text" encrypt:"true" json:"email"`
	RefreshToken   string     `gorm:"type:text" encrypt:"true" json:"-"`
	TokenExpiresAt *time.Time `gorm:"" json:"token_expires_at"`
	CreatedAt      time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for OIDCIdentity.
func (OIDCIdentity) TableName() string {
	return "oidc_identities"
}

// SyncSchedule configures periodic logbook synchronization with an external provider.
type SyncSchedule struct {
	ID              string     `gorm:"type:char(36);primaryKey" json:"id"`
	UserID          string     `gorm:"type:char(36);not null;index" json:"user_id"`
	LogbookID       string     `gorm:"type:char(36);not null;uniqueIndex:idx_ss_lb_prov,priority:1" json:"logbook_id"`
	Provider        string     `gorm:"type:varchar(32);not null;uniqueIndex:idx_ss_lb_prov,priority:2" json:"provider"`
	Enabled         bool       `gorm:"not null;default:false" json:"enabled"`
	IntervalMinutes int        `gorm:"not null;default:60" json:"interval_minutes"`
	Direction       string     `gorm:"type:varchar(16);not null;default:'upload'" json:"direction"`
	LastRunAt       *time.Time `gorm:"" json:"last_run_at"`
	LastResult      string     `gorm:"type:text" json:"last_result"`
	CreatedAt       time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt       time.Time  `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for SyncSchedule.
func (SyncSchedule) TableName() string {
	return "sync_schedules"
}
