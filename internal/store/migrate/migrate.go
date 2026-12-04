// Package migrate runs DB-agnostic Goose migrations using GORM's Migrator.
package migrate

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"gorm.io/gorm"
)

// NewProvider constructs a Goose migration provider for the given GORM handle and SQL driver.
func NewProvider(gormDB *gorm.DB, driver string, logger *slog.Logger) (*goose.Provider, error) {
	if gormDB == nil {
		return nil, errors.New("migrate: gormDB is required")
	}

	var (
		dialect goose.Dialect
		lockOpt goose.ProviderOption
	)
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "postgres":
		dialect = goose.DialectPostgres
		locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(2, 30))
		if err != nil {
			return nil, fmt.Errorf("migrate: create postgres session locker: %w", err)
		}
		lockOpt = goose.WithSessionLocker(locker)
	case "mysql", "mariadb":
		dialect = goose.DialectMySQL
		locker, err := lock.NewMySQLTableLocker()
		if err != nil {
			return nil, fmt.Errorf("migrate: create mysql table locker: %w", err)
		}
		lockOpt = goose.WithLocker(locker)
	default:
		return nil, fmt.Errorf("migrate: unsupported driver %q", driver)
	}

	sqlDB, err := gormDB.DB()
	if err != nil {
		return nil, fmt.Errorf("migrate: get underlying sql.DB: %w", err)
	}

	migrations := []*goose.Migration{
		v0001Initial(gormDB),
		v0002LogbookMigration(gormDB),
		v0003RefDataMigration(gormDB),
		v0004ProvidersMigration(gormDB),
		v0005SyncQSLMigration(gormDB),
		v0006OperationsMigration(gormDB),
		v0007SettingsMailerMigration(gormDB),
		v0008OQRSMigration(gormDB),
		v0009UserNamesMigration(gormDB),
		v0010RadiosAntennasMigration(gormDB),
		v0011EquipmentDetailsMigration(gormDB),
		v0012LogbookStationLocationsMigration(gormDB),
		v0013BackfillStationLocationOwnerMigration(gormDB),
		v0014CallbookCacheMigration(gormDB),
		v0015ProviderAccountHealthMigration(gormDB),
		v0016LocationCredentialHealthMigration(gormDB),
		v0017SpecCleanupSyncStateMigration(gormDB),
		v0018SatelliteTranspondersMigration(gormDB),
		v0019RealtimeSyncAndDxQSOIDMigration(gormDB),
		v0020EQSLQTHNicknameMigration(gormDB),
		v0021JobQueueLaneMigration(gormDB),
	}

	opts := []goose.ProviderOption{
		goose.WithGoMigrations(migrations...),
		lockOpt,
	}
	if logger != nil {
		opts = append(opts, goose.WithSlog(logger.With("component", "migrate")))
	}

	provider, err := goose.NewProvider(dialect, sqlDB, nil, opts...)
	if err != nil {
		return nil, fmt.Errorf("migrate: create goose provider: %w", err)
	}

	return provider, nil
}
