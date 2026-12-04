package migrate

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0020StationLocation struct {
	EQSLQTHNickname string `gorm:"column:eqsl_qth_nickname;type:varchar(128);not null;default:''"`
}

func (v0020StationLocation) TableName() string { return "station_locations" }

type v0020QSO struct {
	EQSLQTHNickname string `gorm:"column:eqsl_qth_nickname;type:varchar(128);not null;default:''"`
}

func (v0020QSO) TableName() string { return "qsos" }

func v0020EQSLQTHNicknameMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			if !m.HasColumn(&v0020StationLocation{}, "eqsl_qth_nickname") {
				if err := m.AddColumn(&v0020StationLocation{}, "eqsl_qth_nickname"); err != nil {
					return fmt.Errorf("v0020 up add station_locations.eqsl_qth_nickname: %w", err)
				}
			}

			if !m.HasColumn(&v0020QSO{}, "eqsl_qth_nickname") {
				if err := m.AddColumn(&v0020QSO{}, "eqsl_qth_nickname"); err != nil {
					return fmt.Errorf("v0020 up add qsos.eqsl_qth_nickname: %w", err)
				}
			}

			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			if m.HasColumn(&v0020QSO{}, "eqsl_qth_nickname") {
				if err := m.DropColumn(&v0020QSO{}, "eqsl_qth_nickname"); err != nil {
					return fmt.Errorf("v0020 down drop qsos.eqsl_qth_nickname: %w", err)
				}
			}

			if m.HasColumn(&v0020StationLocation{}, "eqsl_qth_nickname") {
				if err := m.DropColumn(&v0020StationLocation{}, "eqsl_qth_nickname"); err != nil {
					return fmt.Errorf("v0020 down drop station_locations.eqsl_qth_nickname: %w", err)
				}
			}

			return nil
		},
	}

	return goose.NewGoMigration(20, up, down)
}
