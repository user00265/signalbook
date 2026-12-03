package model

import "time"

// DXCCEntity represents an ADIF DXCC entity loaded from ClubLog or fallback reference data.
type DXCCEntity struct {
	ADIF      int        `gorm:"primaryKey;autoIncrement:false" json:"adif"`
	Name      string     `gorm:"type:varchar(128);not null" json:"name"`
	Prefix    string     `gorm:"type:varchar(32);index" json:"prefix"`
	Continent string     `gorm:"type:varchar(8)" json:"continent"`
	CQZone    int        `gorm:"" json:"cq_zone"`
	ITUZone   int        `gorm:"" json:"itu_zone"`
	Lat       float64    `gorm:"" json:"lat"`
	Lon       float64    `gorm:"" json:"lon"`
	StartDate *time.Time `gorm:"" json:"start_date"`
	EndDate   *time.Time `gorm:"" json:"end_date"`
}

// TableName returns the database table name for DXCCEntity.
func (DXCCEntity) TableName() string {
	return "dxcc_entities"
}

// DXCCPrefix represents a callsign prefix mapping to a DXCC entity with optional validity dates.
type DXCCPrefix struct {
	RecordID  int        `gorm:"primaryKey;autoIncrement:false" json:"record_id"`
	Call      string     `gorm:"type:varchar(32);not null;index" json:"call"`
	Entity    string     `gorm:"type:varchar(128)" json:"entity"`
	ADIF      int        `gorm:"not null;index" json:"adif"`
	CQZone    int        `gorm:"" json:"cq_zone"`
	Continent string     `gorm:"type:varchar(8)" json:"continent"`
	Lat       float64    `gorm:"" json:"lat"`
	Lon       float64    `gorm:"" json:"lon"`
	StartDate *time.Time `gorm:"" json:"start_date"`
	EndDate   *time.Time `gorm:"" json:"end_date"`
}

// TableName returns the database table name for DXCCPrefix.
func (DXCCPrefix) TableName() string {
	return "dxcc_prefixes"
}

// DXCCException represents an exact callsign override mapping to a DXCC entity with optional validity dates.
type DXCCException struct {
	RecordID  int        `gorm:"primaryKey;autoIncrement:false" json:"record_id"`
	Call      string     `gorm:"type:varchar(32);not null;index" json:"call"`
	Entity    string     `gorm:"type:varchar(128)" json:"entity"`
	ADIF      int        `gorm:"not null;index" json:"adif"`
	CQZone    int        `gorm:"" json:"cq_zone"`
	Continent string     `gorm:"type:varchar(8)" json:"continent"`
	Lat       float64    `gorm:"" json:"lat"`
	Lon       float64    `gorm:"" json:"lon"`
	StartDate *time.Time `gorm:"" json:"start_date"`
	EndDate   *time.Time `gorm:"" json:"end_date"`
}

// TableName returns the database table name for DXCCException.
func (DXCCException) TableName() string {
	return "dxcc_exceptions"
}

// SolarSnapshot caches the latest HamQSL solar and band condition feed.
type SolarSnapshot struct {
	ID               int       `gorm:"primaryKey;autoIncrement:false" json:"id"`
	RawXML           string    `gorm:"type:text;not null" json:"raw_xml"`
	SFI              int       `gorm:"" json:"sfi"`
	Sunspots         int       `gorm:"" json:"sunspots"`
	AIndex           int       `gorm:"" json:"a_index"`
	KIndex           int       `gorm:"" json:"k_index"`
	XRay             string    `gorm:"type:varchar(16)" json:"xray"`
	SolarWind        string    `gorm:"type:varchar(32)" json:"solar_wind"`
	GeomagneticField string    `gorm:"type:varchar(32)" json:"geomagnetic_field"`
	SignalNoise      string    `gorm:"type:varchar(32)" json:"signal_noise"`
	ConditionsJSON   string    `gorm:"type:text" json:"conditions_json"`
	SourceUpdated    string    `gorm:"type:varchar(64)" json:"source_updated"`
	FetchedAt        time.Time `gorm:"not null" json:"fetched_at"`
	Stale            bool      `gorm:"not null;default:false" json:"stale"`
	LastError        string    `gorm:"type:text" json:"last_error"`
}

// TableName returns the database table name for SolarSnapshot.
func (SolarSnapshot) TableName() string {
	return "solar_snapshots"
}

// UserActivity tracks last-seen activity dates for external QSL services such as LoTW and eQSL.
type UserActivity struct {
	Service        string     `gorm:"type:varchar(16);primaryKey" json:"service"`
	Callsign       string     `gorm:"type:varchar(32);primaryKey" json:"callsign"`
	LastActivityAt *time.Time `gorm:"index" json:"last_activity_at"`
	Grid           string     `gorm:"type:varchar(12)" json:"grid"`
	EQSLAG         bool       `gorm:"not null;default:false" json:"eqsl_ag"`
	UpdatedAt      time.Time  `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for UserActivity.
func (UserActivity) TableName() string {
	return "user_activities"
}

// Satellite stores amateur satellite metadata, NORAD identifiers, transponder info, and orbital elements.
type Satellite struct {
	Name         string     `gorm:"type:varchar(64);primaryKey" json:"name"`
	DisplayName  string     `gorm:"type:varchar(128)" json:"display_name"`
	NoradID      int        `gorm:"index" json:"norad_id"`
	LoTW         bool       `gorm:"not null;default:false" json:"lotw"`
	Mode         string     `gorm:"type:varchar(64);not null;default:''" json:"mode"`
	UplinkHz     int64      `gorm:"not null;default:0" json:"uplink_hz"`
	DownlinkHz   int64      `gorm:"not null;default:0" json:"downlink_hz"`
	TLELine1     string     `gorm:"type:varchar(128)" json:"tle_line1"`
	TLELine2     string     `gorm:"type:varchar(128)" json:"tle_line2"`
	OMMJSON      string     `gorm:"type:text" json:"omm_json"`
	TLEUpdatedAt *time.Time `gorm:"" json:"tle_updated_at"`
	UpdatedAt    time.Time  `gorm:"" json:"updated_at"`
}

// TableName returns the database table name for Satellite.
func (Satellite) TableName() string {
	return "satellites"
}

// AwardReference stores reference entries for operating awards (sota, wwff, pota, iota, dok, rda).
type AwardReference struct {
	Program      string     `gorm:"type:varchar(16);primaryKey" json:"program"`
	Reference    string     `gorm:"type:varchar(64);primaryKey" json:"reference"`
	Name         string     `gorm:"type:varchar(255)" json:"name"`
	EntityADIF   int        `gorm:"index" json:"entity_adif"`
	LocationDesc string     `gorm:"type:varchar(128)" json:"location_desc"`
	Grid         string     `gorm:"type:varchar(12)" json:"grid"`
	Lat          *float64   `gorm:"" json:"lat"`
	Lon          *float64   `gorm:"" json:"lon"`
	AltitudeM    *int       `gorm:"" json:"altitude_m"`
	Active       bool       `gorm:"not null;default:true" json:"active"`
	ValidFrom    *time.Time `gorm:"" json:"valid_from"`
	ValidTill    *time.Time `gorm:"" json:"valid_till"`
	UpdatedAt    time.Time  `gorm:"" json:"updated_at"`
}

// TableName returns the database table name for AwardReference.
func (AwardReference) TableName() string {
	return "award_references"
}

// VUCCGrid maps a DXCC ADIF entity to a valid Maidenhead gridsquare for VUCC checks.
type VUCCGrid struct {
	ADIF       int    `gorm:"primaryKey;autoIncrement:false" json:"adif"`
	Gridsquare string `gorm:"type:varchar(8);primaryKey" json:"gridsquare"`
}

// TableName returns the database table name for VUCCGrid.
func (VUCCGrid) TableName() string {
	return "vucc_grids"
}

// SCPCallsign stores a known callsign from Super Check Partial reference lists.
type SCPCallsign struct {
	Callsign string `gorm:"type:varchar(32);primaryKey" json:"callsign"`
	Source   string `gorm:"type:varchar(16);not null" json:"source"`
}

// TableName returns the database table name for SCPCallsign.
func (SCPCallsign) TableName() string {
	return "scp_callsigns"
}

// HamOfNote stores notable amateur radio callsigns with descriptive metadata.
type HamOfNote struct {
	Callsign    string `gorm:"type:varchar(32);primaryKey" json:"callsign"`
	Description string `gorm:"type:varchar(256)" json:"description"`
	LinkName    string `gorm:"type:varchar(256)" json:"link_name"`
	LinkURL     string `gorm:"type:varchar(256)" json:"link_url"`
}

// TableName returns the database table name for HamOfNote.
func (HamOfNote) TableName() string {
	return "hams_of_note"
}

// FeedCache caches fetched external reference feeds such as contests, DXpeditions, and AMSAT reports.
type FeedCache struct {
	FeedKey   string    `gorm:"type:varchar(64);primaryKey" json:"feed_key"`
	Payload   string    `gorm:"type:text;not null" json:"payload"`
	FetchedAt time.Time `gorm:"not null" json:"fetched_at"`
	Stale     bool      `gorm:"not null;default:false" json:"stale"`
	LastError string    `gorm:"type:text" json:"last_error"`
}

// TableName returns the database table name for FeedCache.
func (FeedCache) TableName() string {
	return "feed_caches"
}

// RefTaskState tracks schedule configuration and execution status for reference data refresh tasks.
type RefTaskState struct {
	TaskName      string     `gorm:"type:varchar(64);primaryKey" json:"task_name"`
	Enabled       bool       `gorm:"not null;default:true" json:"enabled"`
	Cadence       string     `gorm:"type:varchar(32);not null" json:"cadence"`
	LastRunAt     *time.Time `gorm:"" json:"last_run_at"`
	LastSuccessAt *time.Time `gorm:"" json:"last_success_at"`
	LastResult    string     `gorm:"type:text" json:"last_result"`
	LastError     string     `gorm:"type:text" json:"last_error"`
	UpdatedAt     time.Time  `gorm:"" json:"updated_at"`
}

// TableName returns the database table name for RefTaskState.
func (RefTaskState) TableName() string {
	return "ref_task_states"
}

// CallbookCache stores cached callbook lookup results when Redis/Valkey is not configured.
type CallbookCache struct {
	CacheKey    string    `gorm:"column:cache_key;type:varchar(128);primaryKey" json:"cache_key"`
	PayloadJSON string    `gorm:"column:payload_json;type:text;not null" json:"payload_json"`
	ExpiresAt   time.Time `gorm:"column:expires_at;not null;index" json:"expires_at"`
	UpdatedAt   time.Time `gorm:"column:updated_at;not null" json:"updated_at"`
}

// TableName returns the database table name for CallbookCache.
func (CallbookCache) TableName() string {
	return "callbook_cache"
}
