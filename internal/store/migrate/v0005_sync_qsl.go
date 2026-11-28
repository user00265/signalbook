package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0005StationLocationCredential struct {
	ID                string    `gorm:"type:char(36);primaryKey"`
	StationLocationID string    `gorm:"type:char(36);not null;uniqueIndex:idx_slc_loc_prov,priority:1"`
	Provider          string    `gorm:"type:varchar(32);not null;uniqueIndex:idx_slc_loc_prov,priority:2"`
	Username          string    `gorm:"type:varchar(128)"`
	Secret            string    `gorm:"type:text"`
	EndpointURL       string    `gorm:"type:varchar(255)"`
	RealtimeEnabled   bool      `gorm:"not null;default:false"`
	CreatedAt         time.Time `gorm:"not null"`
	UpdatedAt         time.Time `gorm:"not null"`
}

func (v0005StationLocationCredential) TableName() string { return "station_location_credentials" }

type v0005QSLImage struct {
	ID          string    `gorm:"type:char(36);primaryKey"`
	QSOID       string    `gorm:"type:char(36);not null;index"`
	LogbookID   string    `gorm:"type:char(36);not null;index"`
	Source      string    `gorm:"type:varchar(16);not null;default:'manual'"`
	Side        string    `gorm:"type:varchar(16);not null;default:'front'"`
	BlobKey     string    `gorm:"type:varchar(255);not null"`
	Filename    string    `gorm:"type:varchar(255);not null"`
	ContentType string    `gorm:"type:varchar(128);not null"`
	Size        int64     `gorm:"type:bigint;not null"`
	CreatedAt   time.Time `gorm:"not null"`
}

func (v0005QSLImage) TableName() string { return "qsl_images" }

func v0005SyncQSLMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().CreateTable(
				&v0005StationLocationCredential{},
				&v0005QSLImage{},
			)
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().DropTable(
				&v0005QSLImage{},
				&v0005StationLocationCredential{},
			)
		},
	}

	return goose.NewGoMigration(5, up, down)
}
