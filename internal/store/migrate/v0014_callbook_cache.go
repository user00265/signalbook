package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0014CallbookCache struct {
	CacheKey    string    `gorm:"column:cache_key;type:varchar(128);primaryKey"`
	PayloadJSON string    `gorm:"column:payload_json;type:text;not null"`
	ExpiresAt   time.Time `gorm:"column:expires_at;not null;index"`
	UpdatedAt   time.Time `gorm:"column:updated_at;not null"`
}

func (v0014CallbookCache) TableName() string { return "callbook_cache" }

func v0014CallbookCacheMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			if !m.HasTable(&v0014CallbookCache{}) {
				if err := m.CreateTable(&v0014CallbookCache{}); err != nil {
					return err
				}
			}
			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			if m.HasTable(&v0014CallbookCache{}) {
				if err := m.DropTable(&v0014CallbookCache{}); err != nil {
					return err
				}
			}
			return nil
		},
	}

	return goose.NewGoMigration(14, up, down)
}
