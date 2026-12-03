package model

import "time"

// ProviderAccount stores credentials for an external logbook or callbook service.
// OwnerType is "user" or "logbook".
type ProviderAccount struct {
	ID        string    `gorm:"type:char(36);primaryKey" json:"id"`
	OwnerType string    `gorm:"type:varchar(16);not null;index:idx_pa_owner,priority:1" json:"owner_type"`
	OwnerID   string    `gorm:"type:char(36);not null;index:idx_pa_owner,priority:2" json:"owner_id"`
	Provider  string    `gorm:"type:varchar(32);not null;index" json:"provider"`
	Label     string    `gorm:"type:varchar(128);not null" json:"label"`
	Username  string    `gorm:"type:varchar(128)" json:"username"`
	Secret         string     `gorm:"type:text" encrypt:"true" json:"-"`
	ExtraJSON      string     `gorm:"type:text" encrypt:"true" json:"-"`
	Disabled       bool       `gorm:"not null;default:false" json:"disabled"`
	DisabledReason string     `gorm:"type:text" json:"disabled_reason"`
	DisabledAt     *time.Time `gorm:"" json:"disabled_at"`
	BlockedUntil   *time.Time `gorm:"" json:"blocked_until"`
	CreatedAt      time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for ProviderAccount.
func (ProviderAccount) TableName() string {
	return "provider_accounts"
}

// LogbookProviderLink binds a logbook to a ProviderAccount for sync operations.
type LogbookProviderLink struct {
	ID                string     `gorm:"type:char(36);primaryKey" json:"id"`
	LogbookID         string     `gorm:"type:char(36);not null;uniqueIndex:idx_lpl_lb_prov,priority:1" json:"logbook_id"`
	Provider          string     `gorm:"type:varchar(32);not null;uniqueIndex:idx_lpl_lb_prov,priority:2" json:"provider"`
	ProviderAccountID string     `gorm:"type:char(36);not null;index" json:"provider_account_id"`
	UploadEnabled     bool       `gorm:"not null;default:false" json:"upload_enabled"`
	DownloadEnabled   bool       `gorm:"not null;default:false" json:"download_enabled"`
	RealtimeEnabled   bool       `gorm:"not null;default:false" json:"realtime_enabled"`
	LastSyncAt        *time.Time `gorm:"" json:"last_sync_at"`
	LastUploadAt      *time.Time `gorm:"" json:"last_upload_at"`
	LastDownloadAt    *time.Time `gorm:"" json:"last_download_at"`
	LastSyncResult    string     `gorm:"type:text" json:"last_sync_result"`
	SyncCursor        string     `gorm:"type:varchar(255);not null;default:''" json:"sync_cursor"`
	CreatedAt         time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt         time.Time  `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for LogbookProviderLink.
func (LogbookProviderLink) TableName() string {
	return "logbook_provider_links"
}

// LoTWCert stores an encrypted ARRL LoTW callsign certificate (.p12) and its metadata.
type LoTWCert struct {
	ID               string     `gorm:"type:char(36);primaryKey" json:"id"`
	OwnerType        string     `gorm:"type:varchar(16);not null;index:idx_lc_owner,priority:1" json:"owner_type"`
	OwnerID          string     `gorm:"type:char(36);not null;index:idx_lc_owner,priority:2" json:"owner_id"`
	Callsign         string     `gorm:"type:varchar(32);not null;index" json:"callsign"`
	DXCC             int        `gorm:"" json:"dxcc"`
	Serial           string     `gorm:"type:varchar(64)" json:"serial"`
	Status           string     `gorm:"type:varchar(24);not null;default:'active'" json:"status"`
	QSOStartDate     *time.Time `gorm:"" json:"qso_start_date"`
	QSOEndDate       *time.Time `gorm:"" json:"qso_end_date"`
	NotBefore        time.Time  `gorm:"" json:"not_before"`
	NotAfter         time.Time  `gorm:"index" json:"not_after"`
	P12Data          []byte     `gorm:"not null" encrypt:"true" json:"-"`
	P12Password      string     `gorm:"type:text" encrypt:"true" json:"-"`
	LastUploadAt     *time.Time `gorm:"" json:"last_upload_at"`
	LastUploadStatus string     `gorm:"type:text" json:"last_upload_status"`
	CreatedAt        time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt        time.Time  `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for LoTWCert.
func (LoTWCert) TableName() string {
	return "lotw_certs"
}

// LoTWPendingRenewal holds the encrypted private key for an in-flight LoTW renewal (.tq5)
// until the signed .tq6 certificate is uploaded and paired.
type LoTWPendingRenewal struct {
	ID            string    `gorm:"type:char(36);primaryKey" json:"id"`
	OwnerType     string    `gorm:"type:varchar(16);not null;index:idx_lpr_owner,priority:1" json:"owner_type"`
	OwnerID       string    `gorm:"type:char(36);not null;index:idx_lpr_owner,priority:2" json:"owner_id"`
	Callsign      string    `gorm:"type:varchar(32);not null;index" json:"callsign"`
	DXCC          int       `gorm:"" json:"dxcc"`
	SourceCertID  string    `gorm:"type:char(36)" json:"source_cert_id"`
	PrivateKeyPEM string    `gorm:"type:text;not null" encrypt:"true" json:"-"`
	CreatedAt     time.Time `gorm:"not null" json:"created_at"`
}

// TableName returns the database table name for LoTWPendingRenewal.
func (LoTWPendingRenewal) TableName() string {
	return "lotw_pending_renewals"
}

// LoTWDupe records QSOs already signed and uploaded to LoTW to prevent duplicate submissions.
type LoTWDupe struct {
	DupeKey        string    `gorm:"type:varchar(128);primaryKey" json:"dupe_key"`
	CertID         string    `gorm:"type:char(36);not null;index" json:"cert_id"`
	SignedAt       time.Time `gorm:"not null" json:"signed_at"`
	StationDetails string    `gorm:"type:text" json:"station_details"`
}

// TableName returns the database table name for LoTWDupe.
func (LoTWDupe) TableName() string {
	return "lotw_dupes"
}
