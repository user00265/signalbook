package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0017LoTWDupe struct {
	StationDetails string `gorm:"column:station_details;type:text"`
}

func (v0017LoTWDupe) TableName() string { return "lotw_dupes" }

type v0017LogbookProviderLink struct {
	LastUploadAt   *time.Time `gorm:"column:last_upload_at"`
	LastDownloadAt *time.Time `gorm:"column:last_download_at"`
	SyncCursor     string     `gorm:"column:sync_cursor;type:varchar(255);not null;default:''"`
}

func (v0017LogbookProviderLink) TableName() string { return "logbook_provider_links" }

type v0017StationLocationCredential struct {
	LastSyncAt     *time.Time `gorm:"column:last_sync_at"`
	LastSyncResult string     `gorm:"column:last_sync_result;type:text"`
	SyncCursor     string     `gorm:"column:sync_cursor;type:varchar(255);not null;default:''"`
}

func (v0017StationLocationCredential) TableName() string { return "station_location_credentials" }

type v0017QSO struct {
	QRZLogID     string `gorm:"column:qrz_log_id;type:varchar(64);not null;default:''"`
	ClubLogQSOID string `gorm:"column:clublog_qso_id;type:varchar(64);not null;default:''"`
}

func (v0017QSO) TableName() string { return "qsos" }

func v0017SpecCleanupSyncStateMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			if !m.HasColumn(&v0017LoTWDupe{}, "station_details") {
				if err := m.AddColumn(&v0017LoTWDupe{}, "station_details"); err != nil {
					return fmt.Errorf("v0017 up add lotw_dupes.station_details: %w", err)
				}
			}

			for _, col := range []string{"last_upload_at", "last_download_at", "sync_cursor"} {
				if !m.HasColumn(&v0017LogbookProviderLink{}, col) {
					if err := m.AddColumn(&v0017LogbookProviderLink{}, col); err != nil {
						return fmt.Errorf("v0017 up add logbook_provider_links.%s: %w", col, err)
					}
				}
			}

			if err := gormDB.WithContext(ctx).Exec(
				"UPDATE logbook_provider_links SET last_download_at = last_sync_at WHERE last_sync_at IS NOT NULL AND last_download_at IS NULL",
			).Error; err != nil {
				return fmt.Errorf("v0017 up backfill logbook_provider_links.last_download_at: %w", err)
			}

			for _, col := range []string{"last_sync_at", "last_sync_result", "sync_cursor"} {
				if !m.HasColumn(&v0017StationLocationCredential{}, col) {
					if err := m.AddColumn(&v0017StationLocationCredential{}, col); err != nil {
						return fmt.Errorf("v0017 up add station_location_credentials.%s: %w", col, err)
					}
				}
			}

			for _, col := range []string{"qrz_log_id", "clublog_qso_id"} {
				if !m.HasColumn(&v0017QSO{}, col) {
					if err := m.AddColumn(&v0017QSO{}, col); err != nil {
						return fmt.Errorf("v0017 up add qsos.%s: %w", col, err)
					}
				}
			}

			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			for _, col := range []string{"clublog_qso_id", "qrz_log_id"} {
				if m.HasColumn(&v0017QSO{}, col) {
					if err := m.DropColumn(&v0017QSO{}, col); err != nil {
						return fmt.Errorf("v0017 down drop qsos.%s: %w", col, err)
					}
				}
			}

			for _, col := range []string{"sync_cursor", "last_sync_result", "last_sync_at"} {
				if m.HasColumn(&v0017StationLocationCredential{}, col) {
					if err := m.DropColumn(&v0017StationLocationCredential{}, col); err != nil {
						return fmt.Errorf("v0017 down drop station_location_credentials.%s: %w", col, err)
					}
				}
			}

			for _, col := range []string{"sync_cursor", "last_download_at", "last_upload_at"} {
				if m.HasColumn(&v0017LogbookProviderLink{}, col) {
					if err := m.DropColumn(&v0017LogbookProviderLink{}, col); err != nil {
						return fmt.Errorf("v0017 down drop logbook_provider_links.%s: %w", col, err)
					}
				}
			}

			if m.HasColumn(&v0017LoTWDupe{}, "station_details") {
				if err := m.DropColumn(&v0017LoTWDupe{}, "station_details"); err != nil {
					return fmt.Errorf("v0017 down drop lotw_dupes.station_details: %w", err)
				}
			}

			return nil
		},
	}

	return goose.NewGoMigration(17, up, down)
}
