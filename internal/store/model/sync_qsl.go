package model

import "time"

// StationLocationCredential stores station-location-scoped credentials for external
// logbook services. Provider is one of qrz_logbook, hrdlog, eqsl_qth, webadif,
// potacat, dxqso, dcl, or hamqth.
type StationLocationCredential struct {
	ID                string    `gorm:"type:char(36);primaryKey" json:"id"`
	StationLocationID string    `gorm:"type:char(36);not null;uniqueIndex:idx_slc_loc_prov,priority:1" json:"station_location_id"`
	Provider          string    `gorm:"type:varchar(32);not null;uniqueIndex:idx_slc_loc_prov,priority:2" json:"provider"`
	Username          string    `gorm:"type:varchar(128)" json:"username"`
	Secret            string    `gorm:"type:text" encrypt:"true" json:"-"`
	EndpointURL       string     `gorm:"type:varchar(255)" json:"endpoint_url"`
	RealtimeEnabled   bool       `gorm:"not null;default:false" json:"realtime_enabled"`
	Disabled          bool       `gorm:"not null;default:false" json:"disabled"`
	DisabledReason    string     `gorm:"type:text" json:"disabled_reason"`
	DisabledAt        *time.Time `gorm:"" json:"disabled_at"`
	LastSyncAt        *time.Time `gorm:"" json:"last_sync_at"`
	LastSyncResult    string     `gorm:"type:text" json:"last_sync_result"`
	SyncCursor        string     `gorm:"type:varchar(255);not null;default:''" json:"sync_cursor"`
	CreatedAt         time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt         time.Time  `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for StationLocationCredential.
func (StationLocationCredential) TableName() string {
	return "station_location_credentials"
}

// QSLImage stores metadata for a QSL card image associated with a QSO.
// Source is "manual" or "eqsl".
type QSLImage struct {
	ID          string    `gorm:"type:char(36);primaryKey" json:"id"`
	QSOID       string    `gorm:"type:char(36);not null;index" json:"qso_id"`
	LogbookID   string    `gorm:"type:char(36);not null;index" json:"logbook_id"`
	Source      string    `gorm:"type:varchar(16);not null;default:'manual'" json:"source"`
	Side        string    `gorm:"type:varchar(16);not null;default:'front'" json:"side"`
	BlobKey     string    `gorm:"type:varchar(255);not null" json:"blob_key"`
	Filename    string    `gorm:"type:varchar(255);not null" json:"filename"`
	ContentType string    `gorm:"type:varchar(128);not null" json:"content_type"`
	Size        int64     `gorm:"type:bigint;not null" json:"size"`
	CreatedAt   time.Time `gorm:"not null" json:"created_at"`
}

// TableName returns the database table name for QSLImage.
func (QSLImage) TableName() string {
	return "qsl_images"
}
