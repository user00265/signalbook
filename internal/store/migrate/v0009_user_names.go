package migrate

import (
	"context"
	"database/sql"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0009UserAlter struct {
	OperatorName string `gorm:"type:varchar(128);not null;default:''"`
	Nickname     string `gorm:"type:varchar(64);not null;default:''"`
}

func (v0009UserAlter) TableName() string { return "users" }

func v0009UserNamesMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			for _, col := range []string{"OperatorName", "Nickname"} {
				if !m.HasColumn(&v0009UserAlter{}, col) {
					if err := m.AddColumn(&v0009UserAlter{}, col); err != nil {
						return err
					}
				}
			}
			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			for _, col := range []string{"Nickname", "OperatorName"} {
				if m.HasColumn(&v0009UserAlter{}, col) {
					if err := m.DropColumn(&v0009UserAlter{}, col); err != nil {
						return err
					}
				}
			}
			return nil
		},
	}

	return goose.NewGoMigration(9, up, down)
}
