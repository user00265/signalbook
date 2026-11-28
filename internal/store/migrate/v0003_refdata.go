package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0003DXCCEntity struct {
	ADIF      int        `gorm:"primaryKey;autoIncrement:false"`
	Name      string     `gorm:"type:varchar(128);not null"`
	Prefix    string     `gorm:"type:varchar(32);index"`
	Continent string     `gorm:"type:varchar(8)"`
	CQZone    int        `gorm:""`
	ITUZone   int        `gorm:""`
	Lat       float64    `gorm:""`
	Lon       float64    `gorm:""`
	StartDate *time.Time `gorm:""`
	EndDate   *time.Time `gorm:""`
}

func (v0003DXCCEntity) TableName() string { return "dxcc_entities" }

type v0003DXCCPrefix struct {
	RecordID  int        `gorm:"primaryKey;autoIncrement:false"`
	Call      string     `gorm:"type:varchar(32);not null;index"`
	Entity    string     `gorm:"type:varchar(128)"`
	ADIF      int        `gorm:"not null;index"`
	CQZone    int        `gorm:""`
	Continent string     `gorm:"type:varchar(8)"`
	Lat       float64    `gorm:""`
	Lon       float64    `gorm:""`
	StartDate *time.Time `gorm:""`
	EndDate   *time.Time `gorm:""`
}

func (v0003DXCCPrefix) TableName() string { return "dxcc_prefixes" }

type v0003DXCCException struct {
	RecordID  int        `gorm:"primaryKey;autoIncrement:false"`
	Call      string     `gorm:"type:varchar(32);not null;index"`
	Entity    string     `gorm:"type:varchar(128)"`
	ADIF      int        `gorm:"not null;index"`
	CQZone    int        `gorm:""`
	Continent string     `gorm:"type:varchar(8)"`
	Lat       float64    `gorm:""`
	Lon       float64    `gorm:""`
	StartDate *time.Time `gorm:""`
	EndDate   *time.Time `gorm:""`
}

func (v0003DXCCException) TableName() string { return "dxcc_exceptions" }

type v0003SolarSnapshot struct {
	ID               int       `gorm:"primaryKey;autoIncrement:false"`
	RawXML           string    `gorm:"type:text;not null"`
	SFI              int       `gorm:""`
	Sunspots         int       `gorm:""`
	AIndex           int       `gorm:""`
	KIndex           int       `gorm:""`
	XRay             string    `gorm:"type:varchar(16)"`
	SolarWind        string    `gorm:"type:varchar(32)"`
	GeomagneticField string    `gorm:"type:varchar(32)"`
	SignalNoise      string    `gorm:"type:varchar(32)"`
	ConditionsJSON   string    `gorm:"type:text"`
	SourceUpdated    string    `gorm:"type:varchar(64)"`
	FetchedAt        time.Time `gorm:"not null"`
	Stale            bool      `gorm:"not null;default:false"`
	LastError        string    `gorm:"type:text"`
}

func (v0003SolarSnapshot) TableName() string { return "solar_snapshots" }

type v0003UserActivity struct {
	Service        string     `gorm:"type:varchar(16);primaryKey"`
	Callsign       string     `gorm:"type:varchar(32);primaryKey"`
	LastActivityAt *time.Time `gorm:"index"`
	Grid           string     `gorm:"type:varchar(12)"`
	EQSLAG         bool       `gorm:"not null;default:false"`
	UpdatedAt      time.Time  `gorm:"not null"`
}

func (v0003UserActivity) TableName() string { return "user_activities" }

type v0003Satellite struct {
	Name         string     `gorm:"type:varchar(64);primaryKey"`
	DisplayName  string     `gorm:"type:varchar(128)"`
	NoradID      int        `gorm:"index"`
	LoTW         bool       `gorm:"not null;default:false"`
	TLELine1     string     `gorm:"type:varchar(128)"`
	TLELine2     string     `gorm:"type:varchar(128)"`
	OMMJSON      string     `gorm:"type:text"`
	TLEUpdatedAt *time.Time `gorm:""`
	UpdatedAt    time.Time  `gorm:""`
}

func (v0003Satellite) TableName() string { return "satellites" }

type v0003AwardReference struct {
	Program      string     `gorm:"type:varchar(16);primaryKey"`
	Reference    string     `gorm:"type:varchar(64);primaryKey"`
	Name         string     `gorm:"type:varchar(255)"`
	EntityADIF   int        `gorm:"index"`
	LocationDesc string     `gorm:"type:varchar(128)"`
	Grid         string     `gorm:"type:varchar(12)"`
	Lat          *float64   `gorm:""`
	Lon          *float64   `gorm:""`
	AltitudeM    *int       `gorm:""`
	Active       bool       `gorm:"not null;default:true"`
	ValidFrom    *time.Time `gorm:""`
	ValidTill    *time.Time `gorm:""`
	UpdatedAt    time.Time  `gorm:""`
}

func (v0003AwardReference) TableName() string { return "award_references" }

type v0003VUCCGrid struct {
	ADIF       int    `gorm:"primaryKey;autoIncrement:false"`
	Gridsquare string `gorm:"type:varchar(8);primaryKey"`
}

func (v0003VUCCGrid) TableName() string { return "vucc_grids" }

type v0003SCPCallsign struct {
	Callsign string `gorm:"type:varchar(32);primaryKey"`
	Source   string `gorm:"type:varchar(16);not null"`
}

func (v0003SCPCallsign) TableName() string { return "scp_callsigns" }

type v0003HamOfNote struct {
	Callsign    string `gorm:"type:varchar(32);primaryKey"`
	Description string `gorm:"type:varchar(256)"`
	LinkName    string `gorm:"type:varchar(256)"`
	LinkURL     string `gorm:"type:varchar(256)"`
}

func (v0003HamOfNote) TableName() string { return "hams_of_note" }

type v0003FeedCache struct {
	FeedKey   string    `gorm:"type:varchar(64);primaryKey"`
	Payload   string    `gorm:"type:text;not null"`
	FetchedAt time.Time `gorm:"not null"`
	Stale     bool      `gorm:"not null;default:false"`
	LastError string    `gorm:"type:text"`
}

func (v0003FeedCache) TableName() string { return "feed_caches" }

type v0003RefTaskState struct {
	TaskName      string     `gorm:"type:varchar(64);primaryKey"`
	Enabled       bool       `gorm:"not null;default:true"`
	Cadence       string     `gorm:"type:varchar(32);not null"`
	LastRunAt     *time.Time `gorm:""`
	LastSuccessAt *time.Time `gorm:""`
	LastResult    string     `gorm:"type:text"`
	LastError     string     `gorm:"type:text"`
	UpdatedAt     time.Time  `gorm:""`
}

func (v0003RefTaskState) TableName() string { return "ref_task_states" }

func v0003RefDataMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().CreateTable(
				&v0003DXCCEntity{},
				&v0003DXCCPrefix{},
				&v0003DXCCException{},
				&v0003SolarSnapshot{},
				&v0003UserActivity{},
				&v0003Satellite{},
				&v0003AwardReference{},
				&v0003VUCCGrid{},
				&v0003SCPCallsign{},
				&v0003HamOfNote{},
				&v0003FeedCache{},
				&v0003RefTaskState{},
			)
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().DropTable(
				&v0003RefTaskState{},
				&v0003FeedCache{},
				&v0003HamOfNote{},
				&v0003SCPCallsign{},
				&v0003VUCCGrid{},
				&v0003AwardReference{},
				&v0003Satellite{},
				&v0003UserActivity{},
				&v0003SolarSnapshot{},
				&v0003DXCCException{},
				&v0003DXCCPrefix{},
				&v0003DXCCEntity{},
			)
		},
	}

	return goose.NewGoMigration(3, up, down)
}
