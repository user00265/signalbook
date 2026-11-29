// Package migrate runs DB-agnostic Goose migrations using GORM's Migrator.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

// Runner executes schema migrations via Goose over a GORM handle.
type Runner struct {
	provider *goose.Provider
}

// NewRunner constructs a migration runner for the given GORM handle and SQL driver.
func NewRunner(gormDB *gorm.DB, driver string) (*Runner, error) {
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

	return &Runner{provider: provider}, nil
}

// Up applies all pending migrations.
func (r *Runner) Up(ctx context.Context) ([]*goose.MigrationResult, error) {
	return r.provider.Up(ctx)
}

// Down rolls back the most recently applied migration.
func (r *Runner) Down(ctx context.Context) (*goose.MigrationResult, error) {
	return r.provider.Down(ctx)
}

// Clear rolls back all applied migrations down to version 0.
func (r *Runner) Clear(ctx context.Context) ([]*goose.MigrationResult, error) {
	return r.provider.DownTo(ctx, 0)
}

// Status returns the current state of every registered migration.
func (r *Runner) Status(ctx context.Context) ([]*goose.MigrationStatus, error) {
	return r.provider.Status(ctx)
}

// Close releases resources held by the underlying Goose provider.
func (r *Runner) Close() error {
	return r.provider.Close()
}
