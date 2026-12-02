package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0016StationLocationCredential struct {
	Disabled       bool       `gorm:"not null;default:false"`
	DisabledReason string     `gorm:"type:text"`
	DisabledAt     *time.Time `gorm:""`
}

func (v0016StationLocationCredential) TableName() string { return "station_location_credentials" }

func v0016LocationCredentialHealthMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			for _, col := range []string{"disabled", "disabled_reason", "disabled_at"} {
				if !m.HasColumn(&v0016StationLocationCredential{}, col) {
					if err := m.AddColumn(&v0016StationLocationCredential{}, col); err != nil {
						return fmt.Errorf("v0016 up add station_location_credentials.%s: %w", col, err)
					}
				}
			}
			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			for _, col := range []string{"disabled_at", "disabled_reason", "disabled"} {
				if m.HasColumn(&v0016StationLocationCredential{}, col) {
					if err := m.DropColumn(&v0016StationLocationCredential{}, col); err != nil {
						return fmt.Errorf("v0016 down drop station_location_credentials.%s: %w", col, err)
					}
				}
			}
			return nil
		},
	}

	return goose.NewGoMigration(16, up, down)
}
