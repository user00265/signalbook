package model

import "time"

// InstanceSetting stores an instance-wide configuration key-value pair.
type InstanceSetting struct {
	Key       string    `gorm:"type:varchar(64);primaryKey"`
	Value     string    `gorm:"type:text;not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

// TableName returns the database table name for InstanceSetting.
func (InstanceSetting) TableName() string {
	return "instance_settings"
}

// User represents a local or federated Signal Book user account.
type User struct {
	ID              string    `gorm:"type:char(36);primaryKey"`
	Username        string    `gorm:"type:varchar(64);not null;uniqueIndex"`
	Email           string    `gorm:"type:text;not null" encrypt:"true"`
	EmailBlindIndex string    `gorm:"type:char(32);index"`
	PasswordHash    string    `gorm:"type:varchar(255);not null"`
	ActiveCallsign  string    `gorm:"type:varchar(32);not null;index"`
	Timezone        string    `gorm:"type:varchar(64);not null;default:'UTC'"`
	IsAdmin         bool      `gorm:"not null;default:false"`
	Disabled        bool      `gorm:"not null;default:false"`
	CreatedAt       time.Time `gorm:"not null"`
	UpdatedAt       time.Time `gorm:"not null"`
}

// TableName returns the database table name for User.
func (User) TableName() string {
	return "users"
}

// UserCallsign records a personal callsign held by a user, including prior history.
type UserCallsign struct {
	ID        string     `gorm:"type:char(36);primaryKey"`
	UserID    string     `gorm:"type:char(36);not null;index"`
	Callsign  string     `gorm:"type:varchar(32);not null"`
	IsActive  bool       `gorm:"not null;default:false"`
	StartDate *time.Time `gorm:""`
	EndDate   *time.Time `gorm:""`
	CreatedAt time.Time  `gorm:"not null"`
}

// TableName returns the database table name for UserCallsign.
func (UserCallsign) TableName() string {
	return "user_callsigns"
}

// APIKey stores a scoped, hashed bearer token for non-browser API clients.
type APIKey struct {
	ID         string     `gorm:"type:char(36);primaryKey"`
	UserID     string     `gorm:"type:char(36);not null;index"`
	Name       string     `gorm:"type:varchar(128);not null"`
	KeyHash    string     `gorm:"type:char(64);not null;uniqueIndex"`
	Scopes     string     `gorm:"type:varchar(255);not null"`
	LastUsedAt *time.Time `gorm:""`
	ExpiresAt  *time.Time `gorm:""`
	CreatedAt  time.Time  `gorm:"not null"`
}

// TableName returns the database table name for APIKey.
func (APIKey) TableName() string {
	return "api_keys"
}

// Logbook represents a personal or club station logbook tied to a callsign.
type Logbook struct {
	ID          string    `gorm:"type:char(36);primaryKey"`
	Name        string    `gorm:"type:varchar(128);not null"`
	Callsign    string    `gorm:"type:varchar(32);not null;index"`
	IsClub      bool      `gorm:"not null;default:false"`
	Description string    `gorm:"type:text"`
	CreatedBy   string    `gorm:"type:char(36);not null;index"`
	CreatedAt   time.Time `gorm:"not null"`
	UpdatedAt   time.Time `gorm:"not null"`
}

// TableName returns the database table name for Logbook.
func (Logbook) TableName() string {
	return "logbooks"
}

// LogbookMember grants a user a role within a logbook.
type LogbookMember struct {
	ID        string    `gorm:"type:char(36);primaryKey"`
	LogbookID string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_member,priority:1"`
	UserID    string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_member,priority:2"`
	Role      string    `gorm:"type:varchar(24);not null"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

// TableName returns the database table name for LogbookMember.
func (LogbookMember) TableName() string {
	return "logbook_members"
}

// StationLocation stores operating site metadata snapshotted onto QSOs at log time.
type StationLocation struct {
	ID              string    `gorm:"type:char(36);primaryKey"`
	LogbookID       string    `gorm:"type:char(36);not null;index"`
	Name            string    `gorm:"type:varchar(128);not null"`
	StationCallsign string    `gorm:"type:varchar(32);not null"`
	Gridsquare      string    `gorm:"type:varchar(12)"`
	DXCC            int       `gorm:""`
	CQZone          int       `gorm:""`
	ITUZone         int       `gorm:""`
	State           string    `gorm:"type:varchar(32)"`
	County          string    `gorm:"type:varchar(64)"`
	IOTA            string    `gorm:"type:varchar(16)"`
	SOTARef         string    `gorm:"type:varchar(32)"`
	POTARef         string    `gorm:"type:varchar(64)"`
	WWFFRef         string    `gorm:"type:varchar(32)"`
	SIG             string    `gorm:"type:varchar(32)"`
	SIGInfo         string    `gorm:"type:varchar(64)"`
	PowerWatts      int       `gorm:""`
	IsDefault       bool      `gorm:"not null;default:false"`
	CreatedAt       time.Time `gorm:"not null"`
	UpdatedAt       time.Time `gorm:"not null"`
}

// TableName returns the database table name for StationLocation.
func (StationLocation) TableName() string {
	return "station_locations"
}

// QSO represents a logged amateur radio contact with station location snapshots and QSL tracking.
type QSO struct {
	ID                  string     `gorm:"type:char(36);primaryKey"`
	LogbookID           string     `gorm:"type:char(36);not null;index:idx_qso_keyset,priority:1;index:idx_qso_dedupe,priority:1"`
	StationLocationID   string     `gorm:"type:char(36);not null;index"`
	Call                string     `gorm:"type:varchar(32);not null;index:idx_qso_dedupe,priority:2"`
	QSOStart            time.Time  `gorm:"not null;index:idx_qso_keyset,priority:2;index:idx_qso_dedupe,priority:3"`
	QSOEnd              *time.Time `gorm:""`
	Band                string     `gorm:"type:varchar(16);not null;index:idx_qso_dedupe,priority:4"`
	FreqHz              int64      `gorm:"type:bigint"`
	RXBand              string     `gorm:"type:varchar(16)"`
	RXFreqHz            int64      `gorm:"type:bigint"`
	Mode                string     `gorm:"type:varchar(32);not null"`
	Submode             string     `gorm:"type:varchar(32)"`
	MainMode            string     `gorm:"type:varchar(32);not null;index:idx_qso_dedupe,priority:5"`
	RSTSent             string     `gorm:"type:varchar(16)"`
	RSTRcvd             string     `gorm:"type:varchar(16)"`
	Name                string     `gorm:"type:varchar(128)"`
	QTH                 string     `gorm:"type:varchar(128)"`
	Grid                string     `gorm:"type:varchar(12)"`
	DXCC                int        `gorm:"index"`
	Country             string     `gorm:"type:varchar(128)"`
	CountryCode         string     `gorm:"type:varchar(8)"`
	CQZone              int        `gorm:""`
	ITUZone             int        `gorm:""`
	State               string     `gorm:"type:varchar(32)"`
	County              string     `gorm:"type:varchar(64)"`
	IOTA                string     `gorm:"type:varchar(16)"`
	SOTARef             string     `gorm:"type:varchar(32)"`
	POTARef             string     `gorm:"type:varchar(64)"`
	WWFFRef             string     `gorm:"type:varchar(32)"`
	DOK                 string     `gorm:"type:varchar(32)"`
	PropMode            string     `gorm:"type:varchar(16)"`
	SatName             string     `gorm:"type:varchar(32)"`
	SatMode             string     `gorm:"type:varchar(16)"`
	DistanceKm          int        `gorm:""`
	Comment             string     `gorm:"type:text"`
	Notes               string     `gorm:"type:text"`
	StationCallsign     string     `gorm:"type:varchar(32);not null;index"`
	Operator            string     `gorm:"type:varchar(32)"`
	MyGridsquare        string     `gorm:"type:varchar(12)"`
	MyDXCC              int        `gorm:""`
	MyState             string     `gorm:"type:varchar(32)"`
	MyCounty            string     `gorm:"type:varchar(64)"`
	MyIOTA              string     `gorm:"type:varchar(16)"`
	MySOTARef           string     `gorm:"type:varchar(32)"`
	MyPOTARef           string     `gorm:"type:varchar(64)"`
	MyWWFFRef           string     `gorm:"type:varchar(32)"`
	QSLSent             string     `gorm:"type:varchar(4);not null;default:'N'"`
	QSLRcvd             string     `gorm:"type:varchar(4);not null;default:'N'"`
	QSLSentDate         *time.Time `gorm:""`
	QSLRcvdDate         *time.Time `gorm:""`
	QSLMsgSent          string     `gorm:"type:text"`
	QSLMsgRcvd          string     `gorm:"type:text"`
	LoTWQSLSent         string     `gorm:"type:varchar(4);not null;default:'N'"`
	LoTWQSLRcvd         string     `gorm:"type:varchar(4);not null;default:'N'"`
	LoTWQSLSentDate     *time.Time `gorm:""`
	LoTWQSLRcvdDate     *time.Time `gorm:""`
	EQSLQSLSent         string     `gorm:"type:varchar(4);not null;default:'N'"`
	EQSLQSLRcvd         string     `gorm:"type:varchar(4);not null;default:'N'"`
	EQSLQSLSentDate     *time.Time `gorm:""`
	EQSLQSLRcvdDate     *time.Time `gorm:""`
	QRZUploadStatus     string     `gorm:"type:varchar(4);not null;default:'N'"`
	QRZUploadDate       *time.Time `gorm:""`
	QRZQSLRcvd          string     `gorm:"type:varchar(4);not null;default:'N'"`
	QRZQSLRcvdDate      *time.Time `gorm:""`
	ClubLogUploadStatus string     `gorm:"type:varchar(4);not null;default:'N'"`
	ClubLogUploadDate   *time.Time `gorm:""`
	ClubLogQSLRcvd      string     `gorm:"type:varchar(4);not null;default:'N'"`
	ClubLogQSLRcvdDate  *time.Time `gorm:""`
	HRDLogUploadStatus  string     `gorm:"type:varchar(4);not null;default:'N'"`
	HRDLogUploadDate    *time.Time `gorm:""`
	DCLQSLSent          string     `gorm:"type:varchar(4);not null;default:'N'"`
	DCLQSLRcvd          string     `gorm:"type:varchar(4);not null;default:'N'"`
	DCLQSLSentDate      *time.Time `gorm:""`
	DCLQSLRcvdDate      *time.Time `gorm:""`
	ExtraADIF           string     `gorm:"type:text"`
	CreatedAt           time.Time  `gorm:"not null"`
	UpdatedAt           time.Time  `gorm:"not null"`
}

// TableName returns the database table name for QSO.
func (QSO) TableName() string {
	return "qsos"
}
