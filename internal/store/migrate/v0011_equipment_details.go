package migrate

import (
	"context"
	"database/sql"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0011RadioAlter struct {
	Bands        string `gorm:"column:bands;type:text"`
	SerialNumber string `gorm:"column:serial_number;type:varchar(128);not null;default:''"`
	PurchaseDate string `gorm:"column:purchase_date;type:varchar(10);not null;default:''"`
	Enabled      bool   `gorm:"column:enabled;not null;default:true"`
}

func (v0011RadioAlter) TableName() string { return "radios" }

type v0011AntennaAlter struct {
	MaxPowerWatts int    `gorm:"column:max_power_watts;type:int;not null;default:0"`
	PurchaseDate  string `gorm:"column:purchase_date;type:varchar(10);not null;default:''"`
	Enabled       bool   `gorm:"column:enabled;not null;default:true"`
}

func (v0011AntennaAlter) TableName() string { return "antennas" }

func v0011EquipmentDetailsMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			for _, col := range []string{"Bands", "SerialNumber", "PurchaseDate", "Enabled"} {
				if !m.HasColumn(&v0011RadioAlter{}, col) {
					if err := m.AddColumn(&v0011RadioAlter{}, col); err != nil {
						return err
					}
				}
			}

			for _, col := range []string{"MaxPowerWatts", "PurchaseDate", "Enabled"} {
				if !m.HasColumn(&v0011AntennaAlter{}, col) {
					if err := m.AddColumn(&v0011AntennaAlter{}, col); err != nil {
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

			for _, col := range []string{"Enabled", "PurchaseDate", "MaxPowerWatts"} {
				if m.HasColumn(&v0011AntennaAlter{}, col) {
					if err := m.DropColumn(&v0011AntennaAlter{}, col); err != nil {
						return err
					}
				}
			}

			for _, col := range []string{"Enabled", "PurchaseDate", "SerialNumber", "Bands"} {
				if m.HasColumn(&v0011RadioAlter{}, col) {
					if err := m.DropColumn(&v0011RadioAlter{}, col); err != nil {
						return err
					}
				}
			}

			return nil
		},
	}

	return goose.NewGoMigration(11, up, down)
}
