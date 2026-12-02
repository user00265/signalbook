package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0015ProviderAccount struct {
	Disabled       bool       `gorm:"not null;default:false"`
	DisabledReason string     `gorm:"type:text"`
	DisabledAt     *time.Time `gorm:""`
	BlockedUntil   *time.Time `gorm:""`
}

func (v0015ProviderAccount) TableName() string { return "provider_accounts" }

func v0015ProviderAccountHealthMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			for _, col := range []string{"disabled", "disabled_reason", "disabled_at", "blocked_until"} {
				if !m.HasColumn(&v0015ProviderAccount{}, col) {
					if err := m.AddColumn(&v0015ProviderAccount{}, col); err != nil {
						return fmt.Errorf("v0015 up add provider_accounts.%s: %w", col, err)
					}
				}
			}
			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			for _, col := range []string{"blocked_until", "disabled_at", "disabled_reason", "disabled"} {
				if m.HasColumn(&v0015ProviderAccount{}, col) {
					if err := m.DropColumn(&v0015ProviderAccount{}, col); err != nil {
						return fmt.Errorf("v0015 down drop provider_accounts.%s: %w", col, err)
					}
				}
			}
			return nil
		},
	}

	return goose.NewGoMigration(15, up, down)
}
