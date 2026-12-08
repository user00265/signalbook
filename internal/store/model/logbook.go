package model

import "time"

// InstanceSetting stores an instance-wide configuration key-value pair.
type InstanceSetting struct {
	Key       string    `gorm:"type:varchar(64);primaryKey" json:"key"`
	Value     string    `gorm:"type:text;not null" json:"value"`
	UpdatedAt time.Time `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for InstanceSetting.
func (InstanceSetting) TableName() string {
	return "instance_settings"
}

// User represents a local or federated Signal Book user account.
type User struct {
	ID               string     `gorm:"type:char(36);primaryKey" json:"id"`
	Username         string     `gorm:"type:varchar(64);not null;uniqueIndex" json:"username"`
	Email            string     `gorm:"type:text;not null" encrypt:"true" json:"email"`
	EmailBlindIndex  string     `gorm:"type:char(32);index" json:"-"`
	PasswordHash     string     `gorm:"type:varchar(255);not null" json:"-"`
	OperatorName     string     `gorm:"type:varchar(128);not null;default:''" json:"operator_name"`
	Nickname         string     `gorm:"type:varchar(64);not null;default:''" json:"nickname"`
	ActiveCallsign   string     `gorm:"type:varchar(32);not null;index" json:"active_callsign"`
	Timezone         string     `gorm:"type:varchar(64);not null;default:'UTC'" json:"timezone"`
	IsAdmin          bool       `gorm:"not null;default:false" json:"is_admin"`
	Disabled         bool       `gorm:"not null;default:false" json:"disabled"`
	InvitePending    bool       `gorm:"not null;default:false" json:"invite_pending"`
	FailedLoginCount int        `gorm:"not null;default:0" json:"failed_login_count"`
	LockedUntil      *time.Time `gorm:"" json:"locked_until,omitempty"`
	PreferencesJSON  string     `gorm:"type:text" json:"-"`
	CreatedAt        time.Time  `gorm:"not null" json:"created_at"`
	UpdatedAt        time.Time  `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for User.
func (User) TableName() string {
	return "users"
}

// UserCallsign records a personal callsign held by a user, including prior history.
type UserCallsign struct {
	ID        string     `gorm:"type:char(36);primaryKey" json:"id"`
	UserID    string     `gorm:"type:char(36);not null;index" json:"user_id"`
	Callsign  string     `gorm:"type:varchar(32);not null" json:"callsign"`
	IsActive  bool       `gorm:"not null;default:false" json:"is_active"`
	StartDate *time.Time `gorm:"" json:"start_date"`
	EndDate   *time.Time `gorm:"" json:"end_date"`
	CreatedAt time.Time  `gorm:"not null" json:"created_at"`
}

// TableName returns the database table name for UserCallsign.
func (UserCallsign) TableName() string {
	return "user_callsigns"
}

// APIKey stores a scoped, hashed bearer token for non-browser API clients.
type APIKey struct {
	ID         string     `gorm:"type:char(36);primaryKey" json:"id"`
	UserID     string     `gorm:"type:char(36);not null;index" json:"user_id"`
	Name       string     `gorm:"type:varchar(128);not null" json:"name"`
	KeyHash    string     `gorm:"type:char(64);not null;uniqueIndex" json:"-"`
	Scopes     string     `gorm:"type:varchar(255);not null" json:"scopes"`
	LastUsedAt *time.Time `gorm:"" json:"last_used_at"`
	ExpiresAt  *time.Time `gorm:"" json:"expires_at"`
	CreatedAt  time.Time  `gorm:"not null" json:"created_at"`
}

// TableName returns the database table name for APIKey.
func (APIKey) TableName() string {
	return "api_keys"
}

// Logbook represents a personal or club station logbook tied to a callsign.
type Logbook struct {
	ID                  string    `gorm:"type:char(36);primaryKey" json:"id"`
	Name                string    `gorm:"type:varchar(128);not null" json:"name"`
	Callsign            string    `gorm:"type:varchar(32);not null;index" json:"callsign"`
	IsClub              bool      `gorm:"not null;default:false" json:"is_club"`
	Description         string    `gorm:"type:text" json:"description"`
	OQRSEnabled         bool      `gorm:"not null;default:false" json:"oqrs_enabled"`
	OQRSNote            string    `gorm:"type:text" json:"oqrs_note"`
	OQRSNotifyEmail     bool      `gorm:"not null;default:true" json:"oqrs_notify_email"`
	OQRSAllowBureau     bool      `gorm:"column:oqrs_allow_bureau;not null;default:true" json:"oqrs_allow_bureau"`
	OQRSAllowDirect     bool      `gorm:"column:oqrs_allow_direct;not null;default:true" json:"oqrs_allow_direct"`
	OQRSAllowElectronic bool      `gorm:"column:oqrs_allow_electronic;not null;default:false" json:"oqrs_allow_electronic"`
	OQRSAutoMatch       bool      `gorm:"column:oqrs_auto_match;not null;default:true" json:"oqrs_auto_match"`
	OQRSAutoMatchDirect bool      `gorm:"column:oqrs_auto_match_direct;not null;default:true" json:"oqrs_auto_match_direct"`
	CreatedBy           string    `gorm:"type:char(36);not null;index" json:"created_by"`
	CreatedAt           time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt           time.Time `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for Logbook.
func (Logbook) TableName() string {
	return "logbooks"
}

// LogbookMember grants a user a role within a logbook.
type LogbookMember struct {
	ID        string    `gorm:"type:char(36);primaryKey" json:"id"`
	LogbookID string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_member,priority:1" json:"logbook_id"`
	UserID    string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_member,priority:2" json:"user_id"`
	Role      string    `gorm:"type:varchar(24);not null" json:"role"`
	CreatedAt time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt time.Time `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for LogbookMember.
func (LogbookMember) TableName() string {
	return "logbook_members"
}

// StationLocation stores operating site metadata snapshotted onto QSOs at log time.
// Personal locations (owner_type = "user") can be linked to multiple personal logbooks
// via logbook_station_locations; club locations (owner_type = "logbook") belong to their club logbook.
type StationLocation struct {
	ID                string    `gorm:"type:char(36);primaryKey" json:"id"`
	LogbookID         string    `gorm:"type:char(36);not null;index" json:"logbook_id"`
	OwnerType         string    `gorm:"column:owner_type;type:varchar(16);not null;default:'user';index:idx_loc_owner,priority:1" json:"owner_type"`
	OwnerID           string    `gorm:"column:owner_id;type:char(36);not null;default:'';index:idx_loc_owner,priority:2" json:"owner_id"`
	Name              string    `gorm:"type:varchar(128);not null" json:"name"`
	StationCallsign   string    `gorm:"type:varchar(32);not null" json:"station_callsign"`
	Gridsquare        string    `gorm:"type:varchar(12)" json:"gridsquare"`
	DXCC              int       `gorm:"" json:"dxcc"`
	CQZone            int       `gorm:"" json:"cq_zone"`
	ITUZone           int       `gorm:"" json:"itu_zone"`
	State             string    `gorm:"type:varchar(32)" json:"state"`
	County            string    `gorm:"type:varchar(64)" json:"county"`
	IOTA              string    `gorm:"type:varchar(16)" json:"iota"`
	SOTARef           string    `gorm:"type:varchar(32)" json:"sota_ref"`
	POTARef           string    `gorm:"type:varchar(64)" json:"pota_ref"`
	WWFFRef           string    `gorm:"type:varchar(32)" json:"wwff_ref"`
	SIG               string    `gorm:"type:varchar(32)" json:"sig"`
	SIGInfo           string    `gorm:"type:varchar(64)" json:"sig_info"`
	EQSLQTHNickname   string    `gorm:"column:eqsl_qth_nickname;type:varchar(128);not null;default:''" json:"eqsl_qth_nickname"`
	PowerWatts        int       `gorm:"" json:"power_watts"`
	DefaultRadioID    *string   `gorm:"column:default_radio_id;type:char(36);index" json:"default_radio_id"`
	DefaultAntennaID  *string   `gorm:"column:default_antenna_id;type:char(36);index" json:"default_antenna_id"`
	IsDefault         bool      `gorm:"not null;default:false" json:"is_default"`
	LogbookIDs        []string  `gorm:"-" json:"logbook_ids,omitempty"`
	DefaultLogbookIDs []string  `gorm:"-" json:"default_logbook_ids,omitempty"`
	CreatedAt         time.Time `gorm:"not null" json:"created_at"`
	UpdatedAt         time.Time `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for StationLocation.
func (StationLocation) TableName() string {
	return "station_locations"
}

// LogbookStationLocation links a StationLocation to a Logbook with a per-logbook default flag.
type LogbookStationLocation struct {
	ID                string    `gorm:"type:char(36);primaryKey" json:"id"`
	LogbookID         string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_station_loc,priority:1" json:"logbook_id"`
	StationLocationID string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_station_loc,priority:2;index" json:"station_location_id"`
	IsDefault         bool      `gorm:"not null;default:false" json:"is_default"`
	CreatedAt         time.Time `gorm:"not null" json:"created_at"`
}

// TableName returns the database table name for LogbookStationLocation.
func (LogbookStationLocation) TableName() string {
	return "logbook_station_locations"
}

// QSOActivity holds computed LoTW and eQSL user activity timestamps attached
// to QSO API responses from the user_activities reference table.
type QSOActivity struct {
	LoTWLastUpload string `json:"lotw_last_upload"`
	EQSLLastUpload string `json:"eqsl_last_upload"`
	EQSLAG         bool   `json:"eqsl_ag"`
}

// QSO represents a logged amateur radio contact with station location snapshots and QSL tracking.
type QSO struct {
	ID                  string     `gorm:"type:char(36);primaryKey" json:"id"`
	LogbookID           string     `gorm:"type:char(36);not null;index:idx_qso_keyset,priority:1;index:idx_qso_dedupe,priority:1" json:"logbook_id"`
	StationLocationID   string     `gorm:"type:char(36);not null;index" json:"station_location_id"`
	Call                string     `gorm:"type:varchar(32);not null;index:idx_qso_dedupe,priority:2" json:"call"`
	QSOStart            time.Time  `gorm:"not null;index:idx_qso_keyset,priority:2;index:idx_qso_dedupe,priority:3" json:"qso_start"`
	QSOEnd              *time.Time `gorm:"" json:"qso_end"`
	Band                string     `gorm:"type:varchar(16);not null;index:idx_qso_dedupe,priority:4" json:"band"`
	FreqHz              int64      `gorm:"type:bigint" json:"freq_hz"`
	RXBand              string     `gorm:"type:varchar(16)" json:"rx_band"`
	RXFreqHz            int64      `gorm:"type:bigint" json:"rx_freq_hz"`
	Mode                string     `gorm:"type:varchar(32);not null" json:"mode"`
	Submode             string     `gorm:"type:varchar(32)" json:"submode"`
	MainMode            string     `gorm:"type:varchar(32);not null;index:idx_qso_dedupe,priority:5" json:"main_mode"`
	RSTSent             string     `gorm:"type:varchar(16)" json:"rst_sent"`
	RSTRcvd             string     `gorm:"type:varchar(16)" json:"rst_rcvd"`
	Name                string     `gorm:"type:varchar(128)" json:"name"`
	QTH                 string     `gorm:"type:varchar(128)" json:"qth"`
	Grid                string     `gorm:"type:varchar(12)" json:"grid"`
	DXCC                int        `gorm:"index" json:"dxcc"`
	Country             string     `gorm:"type:varchar(128)" json:"country"`
	CountryCode         string     `gorm:"type:varchar(8)" json:"country_code"`
	CQZone              int        `gorm:"" json:"cq_zone"`
	ITUZone             int        `gorm:"" json:"itu_zone"`
	State               string     `gorm:"type:varchar(32)" json:"state"`
	County              string     `gorm:"type:varchar(64)" json:"county"`
	IOTA                string     `gorm:"type:varchar(16)" json:"iota"`
	SOTARef             string     `gorm:"type:varchar(32)" json:"sota_ref"`
	POTARef             string     `gorm:"type:varchar(64)" json:"pota_ref"`
	WWFFRef             string     `gorm:"type:varchar(32)" json:"wwff_ref"`
	DOK                 string     `gorm:"type:varchar(32)" json:"dok"`
	PropMode            string     `gorm:"type:varchar(16)" json:"prop_mode"`
	SatName             string     `gorm:"type:varchar(32)" json:"sat_name"`
	SatMode             string     `gorm:"type:varchar(16)" json:"sat_mode"`
	DistanceKm          int        `gorm:"" json:"distance_km"`
	Comment             string     `gorm:"type:text" json:"comment"`
	Notes               string     `gorm:"type:text" json:"notes"`
	StationCallsign     string     `gorm:"type:varchar(32);not null;index" json:"station_callsign"`
	Operator            string     `gorm:"type:varchar(32)" json:"operator"`
	MyGridsquare        string     `gorm:"type:varchar(12)" json:"my_gridsquare"`
	MyDXCC              int        `gorm:"" json:"my_dxcc"`
	MyState             string     `gorm:"type:varchar(32)" json:"my_state"`
	MyCounty            string     `gorm:"type:varchar(64)" json:"my_county"`
	MyIOTA              string     `gorm:"type:varchar(16)" json:"my_iota"`
	MySOTARef           string     `gorm:"type:varchar(32)" json:"my_sota_ref"`
	MyPOTARef           string     `gorm:"type:varchar(64)" json:"my_pota_ref"`
	MyWWFFRef           string     `gorm:"type:varchar(32)" json:"my_wwff_ref"`
	EQSLQTHNickname     string     `gorm:"column:eqsl_qth_nickname;type:varchar(128);not null;default:''" json:"eqsl_qth_nickname"`
	RadioID             *string    `gorm:"column:radio_id;type:char(36);index" json:"radio_id"`
	AntennaID           *string    `gorm:"column:antenna_id;type:char(36);index" json:"antenna_id"`
	MyRig               string     `gorm:"column:my_rig;type:varchar(128);not null;default:''" json:"my_rig"`
	MyAntenna           string     `gorm:"column:my_antenna;type:varchar(128);not null;default:''" json:"my_antenna"`
	TXPwr               float64    `gorm:"column:tx_pwr;not null;default:0" json:"tx_pwr"`
	QSLSent             string     `gorm:"type:varchar(4);not null;default:'N'" json:"qsl_sent"`
	QSLSentVia          string     `gorm:"column:qsl_sent_via;type:varchar(4);not null;default:''" json:"qsl_sent_via"`
	QSLRcvd             string     `gorm:"type:varchar(4);not null;default:'N'" json:"qsl_rcvd"`
	QSLSentDate         *time.Time `gorm:"" json:"qsl_sent_date"`
	QSLRcvdDate         *time.Time `gorm:"" json:"qsl_rcvd_date"`
	QSLMsgSent          string     `gorm:"type:text" json:"qsl_msg_sent"`
	QSLMsgRcvd          string     `gorm:"type:text" json:"qsl_msg_rcvd"`
	LoTWQSLSent         string     `gorm:"column:lotw_qsl_sent;type:varchar(4);not null;default:'N'" json:"lotw_qsl_sent"`
	LoTWQSLRcvd         string     `gorm:"column:lotw_qsl_rcvd;type:varchar(4);not null;default:'N'" json:"lotw_qsl_rcvd"`
	LoTWQSLSentDate     *time.Time `gorm:"column:lotw_qsl_sent_date" json:"lotw_qsl_sent_date"`
	LoTWQSLRcvdDate     *time.Time `gorm:"column:lotw_qsl_rcvd_date" json:"lotw_qsl_rcvd_date"`
	EQSLQSLSent         string     `gorm:"column:eqsl_qsl_sent;type:varchar(4);not null;default:'N'" json:"eqsl_qsl_sent"`
	EQSLQSLRcvd         string     `gorm:"column:eqsl_qsl_rcvd;type:varchar(4);not null;default:'N'" json:"eqsl_qsl_rcvd"`
	EQSLQSLSentDate     *time.Time `gorm:"column:eqsl_qsl_sent_date" json:"eqsl_qsl_sent_date"`
	EQSLQSLRcvdDate     *time.Time `gorm:"column:eqsl_qsl_rcvd_date" json:"eqsl_qsl_rcvd_date"`
	QRZUploadStatus     string     `gorm:"column:qrz_upload_status;type:varchar(4);not null;default:'N'" json:"qrz_upload_status"`
	QRZUploadDate       *time.Time `gorm:"column:qrz_upload_date" json:"qrz_upload_date"`
	QRZQSLRcvd          string     `gorm:"column:qrz_qsl_rcvd;type:varchar(4);not null;default:'N'" json:"qrz_qsl_rcvd"`
	QRZQSLRcvdDate      *time.Time `gorm:"column:qrz_qsl_rcvd_date" json:"qrz_qsl_rcvd_date"`
	QRZLogID            string     `gorm:"column:qrz_log_id;type:varchar(64);not null;default:''" json:"qrz_log_id"`
	ClubLogUploadStatus string     `gorm:"column:clublog_upload_status;type:varchar(4);not null;default:'N'" json:"clublog_upload_status"`
	ClubLogUploadDate   *time.Time `gorm:"column:clublog_upload_date" json:"clublog_upload_date"`
	ClubLogQSLRcvd      string     `gorm:"column:clublog_qsl_rcvd;type:varchar(4);not null;default:'N'" json:"clublog_qsl_rcvd"`
	ClubLogQSLRcvdDate  *time.Time `gorm:"column:clublog_qsl_rcvd_date" json:"clublog_qsl_rcvd_date"`
	ClubLogQSOID        string     `gorm:"column:clublog_qso_id;type:varchar(64);not null;default:''" json:"clublog_qso_id"`
	DxQSOQSOID          string     `gorm:"column:dxqso_qso_id;type:varchar(64);not null;default:''" json:"dxqso_qso_id"`
	HRDLogUploadStatus  string     `gorm:"column:hrdlog_upload_status;type:varchar(4);not null;default:'N'" json:"hrdlog_upload_status"`
	HRDLogUploadDate    *time.Time `gorm:"column:hrdlog_upload_date" json:"hrdlog_upload_date"`
	DCLQSLSent          string     `gorm:"column:dcl_qsl_sent;type:varchar(4);not null;default:'N'" json:"dcl_qsl_sent"`
	DCLQSLRcvd          string     `gorm:"column:dcl_qsl_rcvd;type:varchar(4);not null;default:'N'" json:"dcl_qsl_rcvd"`
	DCLQSLSentDate      *time.Time `gorm:"column:dcl_qsl_sent_date" json:"dcl_qsl_sent_date"`
	DCLQSLRcvdDate      *time.Time `gorm:"column:dcl_qsl_rcvd_date" json:"dcl_qsl_rcvd_date"`
	ExtraADIF           string       `gorm:"type:text" json:"extra_adif"`
	Activity            *QSOActivity `gorm:"-" json:"activity,omitempty"`
	CreatedAt           time.Time    `gorm:"not null" json:"created_at"`
	UpdatedAt           time.Time    `gorm:"not null" json:"updated_at"`
}

// TableName returns the database table name for QSO.
func (QSO) TableName() string {
	return "qsos"
}

// QSOScope defines shared filter criteria for QSO exports and analysis views.
// Time bounds are half-open: Start is inclusive and End is exclusive.
type QSOScope struct {
	LogbookIDs        []string
	StationLocationID string
	StationCallsign   string
	Start             *time.Time
	End               *time.Time
}
