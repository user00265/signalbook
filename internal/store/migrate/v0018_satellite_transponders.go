package migrate

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0018Satellite struct {
	Mode       string `gorm:"column:mode;type:varchar(64);not null;default:''"`
	UplinkHz   int64  `gorm:"column:uplink_hz;not null;default:0"`
	DownlinkHz int64  `gorm:"column:downlink_hz;not null;default:0"`
}

func (v0018Satellite) TableName() string { return "satellites" }

func v0018SatelliteTranspondersMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			for _, col := range []string{"mode", "uplink_hz", "downlink_hz"} {
				if !m.HasColumn(&v0018Satellite{}, col) {
					if err := m.AddColumn(&v0018Satellite{}, col); err != nil {
						return fmt.Errorf("v0018 up add satellites.%s: %w", col, err)
					}
				}
			}
			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			for _, col := range []string{"downlink_hz", "uplink_hz", "mode"} {
				if m.HasColumn(&v0018Satellite{}, col) {
					if err := m.DropColumn(&v0018Satellite{}, col); err != nil {
						return fmt.Errorf("v0018 down drop satellites.%s: %w", col, err)
					}
				}
			}
			return nil
		},
	}

	return goose.NewGoMigration(18, up, down)
}
