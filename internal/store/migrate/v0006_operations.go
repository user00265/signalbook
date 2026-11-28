package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0006OIDCIdentity struct {
	ID             string     `gorm:"type:char(36);primaryKey"`
	UserID         string     `gorm:"type:char(36);not null;index"`
	Issuer         string     `gorm:"type:varchar(255);not null;uniqueIndex:idx_oidc_iss_sub,priority:1"`
	Subject        string     `gorm:"type:varchar(255);not null;uniqueIndex:idx_oidc_iss_sub,priority:2"`
	Email          string     `gorm:"type:text"`
	RefreshToken   string     `gorm:"type:text"`
	TokenExpiresAt *time.Time `gorm:""`
	CreatedAt      time.Time  `gorm:"not null"`
	UpdatedAt      time.Time  `gorm:"not null"`
}

func (v0006OIDCIdentity) TableName() string { return "oidc_identities" }

type v0006SyncSchedule struct {
	ID              string     `gorm:"type:char(36);primaryKey"`
	UserID          string     `gorm:"type:char(36);not null;index"`
	LogbookID       string     `gorm:"type:char(36);not null;uniqueIndex:idx_ss_lb_prov,priority:1"`
	Provider        string     `gorm:"type:varchar(32);not null;uniqueIndex:idx_ss_lb_prov,priority:2"`
	Enabled         bool       `gorm:"not null;default:false"`
	IntervalMinutes int        `gorm:"not null;default:60"`
	Direction       string     `gorm:"type:varchar(16);not null;default:'upload'"`
	LastRunAt       *time.Time `gorm:""`
	LastResult      string     `gorm:"type:text"`
	CreatedAt       time.Time  `gorm:"not null"`
	UpdatedAt       time.Time  `gorm:"not null"`
}

func (v0006SyncSchedule) TableName() string { return "sync_schedules" }

func v0006OperationsMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().CreateTable(
				&v0006OIDCIdentity{},
				&v0006SyncSchedule{},
			)
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().DropTable(
				&v0006SyncSchedule{},
				&v0006OIDCIdentity{},
			)
		},
	}

	return goose.NewGoMigration(6, up, down)
}
