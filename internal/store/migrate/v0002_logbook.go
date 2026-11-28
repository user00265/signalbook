package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0002InstanceSetting struct {
	Key       string    `gorm:"type:varchar(64);primaryKey"`
	Value     string    `gorm:"type:text;not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (v0002InstanceSetting) TableName() string { return "instance_settings" }

type v0002User struct {
	ID              string    `gorm:"type:char(36);primaryKey"`
	Username        string    `gorm:"type:varchar(64);not null;uniqueIndex"`
	Email           string    `gorm:"type:text;not null"`
	EmailBlindIndex string    `gorm:"type:char(32);index"`
	PasswordHash    string    `gorm:"type:varchar(255);not null"`
	ActiveCallsign  string    `gorm:"type:varchar(32);not null;index"`
	Timezone        string    `gorm:"type:varchar(64);not null;default:'UTC'"`
	IsAdmin         bool      `gorm:"not null;default:false"`
	Disabled        bool      `gorm:"not null;default:false"`
	CreatedAt       time.Time `gorm:"not null"`
	UpdatedAt       time.Time `gorm:"not null"`
}

func (v0002User) TableName() string { return "users" }

type v0002UserCallsign struct {
	ID        string     `gorm:"type:char(36);primaryKey"`
	UserID    string     `gorm:"type:char(36);not null;index"`
	Callsign  string     `gorm:"type:varchar(32);not null"`
	IsActive  bool       `gorm:"not null;default:false"`
	StartDate *time.Time `gorm:""`
	EndDate   *time.Time `gorm:""`
	CreatedAt time.Time  `gorm:"not null"`
}

func (v0002UserCallsign) TableName() string { return "user_callsigns" }

type v0002APIKey struct {
	ID         string     `gorm:"type:char(36);primaryKey"`
	UserID     string     `gorm:"type:char(36);not null;index"`
	Name       string     `gorm:"type:varchar(128);not null"`
	KeyHash    string     `gorm:"type:char(64);not null;uniqueIndex"`
	Scopes     string     `gorm:"type:varchar(255);not null"`
	LastUsedAt *time.Time `gorm:""`
	ExpiresAt  *time.Time `gorm:""`
	CreatedAt  time.Time  `gorm:"not null"`
}

func (v0002APIKey) TableName() string { return "api_keys" }

type v0002Logbook struct {
	ID          string    `gorm:"type:char(36);primaryKey"`
	Name        string    `gorm:"type:varchar(128);not null"`
	Callsign    string    `gorm:"type:varchar(32);not null;index"`
	IsClub      bool      `gorm:"not null;default:false"`
	Description string    `gorm:"type:text"`
	CreatedBy   string    `gorm:"type:char(36);not null;index"`
	CreatedAt   time.Time `gorm:"not null"`
	UpdatedAt   time.Time `gorm:"not null"`
}

func (v0002Logbook) TableName() string { return "logbooks" }

type v0002LogbookMember struct {
	ID        string    `gorm:"type:char(36);primaryKey"`
	LogbookID string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_member,priority:1"`
	UserID    string    `gorm:"type:char(36);not null;uniqueIndex:idx_lb_member,priority:2"`
	Role      string    `gorm:"type:varchar(24);not null"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (v0002LogbookMember) TableName() string { return "logbook_members" }

type v0002StationLocation struct {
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

func (v0002StationLocation) TableName() string { return "station_locations" }

type v0002QSO struct {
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
	LoTWQSLSent         string     `gorm:"column:lotw_qsl_sent;type:varchar(4);not null;default:'N'"`
	LoTWQSLRcvd         string     `gorm:"column:lotw_qsl_rcvd;type:varchar(4);not null;default:'N'"`
	LoTWQSLSentDate     *time.Time `gorm:"column:lotw_qsl_sent_date"`
	LoTWQSLRcvdDate     *time.Time `gorm:"column:lotw_qsl_rcvd_date"`
	EQSLQSLSent         string     `gorm:"column:eqsl_qsl_sent;type:varchar(4);not null;default:'N'"`
	EQSLQSLRcvd         string     `gorm:"column:eqsl_qsl_rcvd;type:varchar(4);not null;default:'N'"`
	EQSLQSLSentDate     *time.Time `gorm:"column:eqsl_qsl_sent_date"`
	EQSLQSLRcvdDate     *time.Time `gorm:"column:eqsl_qsl_rcvd_date"`
	QRZUploadStatus     string     `gorm:"column:qrz_upload_status;type:varchar(4);not null;default:'N'"`
	QRZUploadDate       *time.Time `gorm:"column:qrz_upload_date"`
	QRZQSLRcvd          string     `gorm:"column:qrz_qsl_rcvd;type:varchar(4);not null;default:'N'"`
	QRZQSLRcvdDate      *time.Time `gorm:"column:qrz_qsl_rcvd_date"`
	ClubLogUploadStatus string     `gorm:"column:clublog_upload_status;type:varchar(4);not null;default:'N'"`
	ClubLogUploadDate   *time.Time `gorm:"column:clublog_upload_date"`
	ClubLogQSLRcvd      string     `gorm:"column:clublog_qsl_rcvd;type:varchar(4);not null;default:'N'"`
	ClubLogQSLRcvdDate  *time.Time `gorm:"column:clublog_qsl_rcvd_date"`
	HRDLogUploadStatus  string     `gorm:"column:hrdlog_upload_status;type:varchar(4);not null;default:'N'"`
	HRDLogUploadDate    *time.Time `gorm:"column:hrdlog_upload_date"`
	DCLQSLSent          string     `gorm:"column:dcl_qsl_sent;type:varchar(4);not null;default:'N'"`
	DCLQSLRcvd          string     `gorm:"column:dcl_qsl_rcvd;type:varchar(4);not null;default:'N'"`
	DCLQSLSentDate      *time.Time `gorm:"column:dcl_qsl_sent_date"`
	DCLQSLRcvdDate      *time.Time `gorm:"column:dcl_qsl_rcvd_date"`
	ExtraADIF           string     `gorm:"type:text"`
	CreatedAt           time.Time  `gorm:"not null"`
	UpdatedAt           time.Time  `gorm:"not null"`
}

func (v0002QSO) TableName() string { return "qsos" }

func v0002LogbookMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().CreateTable(
				&v0002InstanceSetting{},
				&v0002User{},
				&v0002UserCallsign{},
				&v0002APIKey{},
				&v0002Logbook{},
				&v0002LogbookMember{},
				&v0002StationLocation{},
				&v0002QSO{},
			)
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().DropTable(
				&v0002QSO{},
				&v0002StationLocation{},
				&v0002LogbookMember{},
				&v0002Logbook{},
				&v0002APIKey{},
				&v0002UserCallsign{},
				&v0002User{},
				&v0002InstanceSetting{},
			)
		},
	}

	return goose.NewGoMigration(2, up, down)
}
