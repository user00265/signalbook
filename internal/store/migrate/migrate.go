// Package migrate runs DB-agnostic Goose migrations using GORM's Migrator.
package migrate

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

// NewProvider constructs a Goose migration provider for the given GORM handle and SQL driver.
func NewProvider(gormDB *gorm.DB, driver string) (*goose.Provider, error) {
	if gormDB == nil {
		return nil, errors.New("migrate: gormDB is required")
	}

	var dialect goose.Dialect
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "postgres":
		dialect = goose.DialectPostgres
	case "mysql", "mariadb":
		dialect = goose.DialectMySQL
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
	}

	provider, err := goose.NewProvider(dialect, sqlDB, nil, goose.WithGoMigrations(migrations...))
	if err != nil {
		return nil, fmt.Errorf("migrate: create goose provider: %w", err)
	}

	return provider, nil
}
