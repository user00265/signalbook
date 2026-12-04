package migrate

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0021Job struct {
	Queue string `gorm:"column:queue;type:varchar(32);not null;default:'default';index"`
}

func (v0021Job) TableName() string { return "jobs" }

func v0021JobQueueLaneMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			if !m.HasColumn(&v0021Job{}, "queue") {
				if err := m.AddColumn(&v0021Job{}, "queue"); err != nil {
					return fmt.Errorf("v0021 up add jobs.queue: %w", err)
				}
			}
			if !m.HasIndex(&v0021Job{}, "Queue") {
				if err := m.CreateIndex(&v0021Job{}, "Queue"); err != nil {
					return fmt.Errorf("v0021 up create jobs.queue index: %w", err)
				}
			}

			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			if m.HasIndex(&v0021Job{}, "Queue") {
				if err := m.DropIndex(&v0021Job{}, "Queue"); err != nil {
					return fmt.Errorf("v0021 down drop jobs.queue index: %w", err)
				}
			}
			if m.HasColumn(&v0021Job{}, "queue") {
				if err := m.DropColumn(&v0021Job{}, "queue"); err != nil {
					return fmt.Errorf("v0021 down drop jobs.queue: %w", err)
				}
			}

			return nil
		},
	}

	return goose.NewGoMigration(21, up, down)
}
