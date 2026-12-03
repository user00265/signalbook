package migrate

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0019LogbookProviderLink struct {
	RealtimeEnabled bool `gorm:"column:realtime_enabled;not null;default:false"`
}

func (v0019LogbookProviderLink) TableName() string { return "logbook_provider_links" }

type v0019QSO struct {
	DxQSOQSOID string `gorm:"column:dxqso_qso_id;type:varchar(64);not null;default:''"`
}

func (v0019QSO) TableName() string { return "qsos" }

func v0019RealtimeSyncAndDxQSOIDMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			if !m.HasColumn(&v0019LogbookProviderLink{}, "realtime_enabled") {
				if err := m.AddColumn(&v0019LogbookProviderLink{}, "realtime_enabled"); err != nil {
					return fmt.Errorf("v0019 up add logbook_provider_links.realtime_enabled: %w", err)
				}
			}

			if !m.HasColumn(&v0019QSO{}, "dxqso_qso_id") {
				if err := m.AddColumn(&v0019QSO{}, "dxqso_qso_id"); err != nil {
					return fmt.Errorf("v0019 up add qsos.dxqso_qso_id: %w", err)
				}
			}

			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			if m.HasColumn(&v0019QSO{}, "dxqso_qso_id") {
				if err := m.DropColumn(&v0019QSO{}, "dxqso_qso_id"); err != nil {
					return fmt.Errorf("v0019 down drop qsos.dxqso_qso_id: %w", err)
				}
			}

			if m.HasColumn(&v0019LogbookProviderLink{}, "realtime_enabled") {
				if err := m.DropColumn(&v0019LogbookProviderLink{}, "realtime_enabled"); err != nil {
					return fmt.Errorf("v0019 down drop logbook_provider_links.realtime_enabled: %w", err)
				}
			}

			return nil
		},
	}

	return goose.NewGoMigration(19, up, down)
}
