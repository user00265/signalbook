package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0010Radio struct {
	ID            string    `gorm:"type:char(36);primaryKey"`
	OwnerType     string    `gorm:"column:owner_type;type:varchar(16);not null;index:idx_radios_owner,priority:1"`
	OwnerID       string    `gorm:"column:owner_id;type:char(36);not null;index:idx_radios_owner,priority:2"`
	Name          string    `gorm:"column:name;type:varchar(128);not null"`
	Manufacturer  string    `gorm:"column:manufacturer;type:varchar(64);not null;default:''"`
	Model         string    `gorm:"column:model;type:varchar(64);not null;default:''"`
	MaxPowerWatts int       `gorm:"column:max_power_watts;type:int;not null;default:0"`
	Notes         string    `gorm:"column:notes;type:text"`
	CreatedAt     time.Time `gorm:"column:created_at;not null"`
	UpdatedAt     time.Time `gorm:"column:updated_at;not null"`
}

func (v0010Radio) TableName() string { return "radios" }

type v0010Antenna struct {
	ID          string    `gorm:"type:char(36);primaryKey"`
	OwnerType   string    `gorm:"column:owner_type;type:varchar(16);not null;index:idx_antennas_owner,priority:1"`
	OwnerID     string    `gorm:"column:owner_id;type:char(36);not null;index:idx_antennas_owner,priority:2"`
	Name        string    `gorm:"column:name;type:varchar(128);not null"`
	AntennaType string    `gorm:"column:antenna_type;type:varchar(64);not null;default:''"`
	Bands       string    `gorm:"column:bands;type:varchar(128);not null;default:''"`
	Notes       string    `gorm:"column:notes;type:text"`
	CreatedAt   time.Time `gorm:"column:created_at;not null"`
	UpdatedAt   time.Time `gorm:"column:updated_at;not null"`
}

func (v0010Antenna) TableName() string { return "antennas" }

type v0010StationLocationAlter struct {
	DefaultRadioID   *string `gorm:"column:default_radio_id;type:char(36);index"`
	DefaultAntennaID *string `gorm:"column:default_antenna_id;type:char(36);index"`
}

func (v0010StationLocationAlter) TableName() string { return "station_locations" }

type v0010QSOAlter struct {
	RadioID   *string `gorm:"column:radio_id;type:char(36);index"`
	AntennaID *string `gorm:"column:antenna_id;type:char(36);index"`
	MyRig     string  `gorm:"column:my_rig;type:varchar(128);not null;default:''"`
	MyAntenna string  `gorm:"column:my_antenna;type:varchar(128);not null;default:''"`
	TXPwr     float64 `gorm:"column:tx_pwr;not null;default:0"`
}

func (v0010QSOAlter) TableName() string { return "qsos" }

func v0010RadiosAntennasMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()

			if !m.HasTable(&v0010Radio{}) {
				if err := m.CreateTable(&v0010Radio{}); err != nil {
					return err
				}
			}
			if !m.HasTable(&v0010Antenna{}) {
				if err := m.CreateTable(&v0010Antenna{}); err != nil {
					return err
				}
			}

			for _, col := range []string{"DefaultRadioID", "DefaultAntennaID"} {
				if !m.HasColumn(&v0010StationLocationAlter{}, col) {
					if err := m.AddColumn(&v0010StationLocationAlter{}, col); err != nil {
						return err
					}
				}
				if !m.HasIndex(&v0010StationLocationAlter{}, col) {
					if err := m.CreateIndex(&v0010StationLocationAlter{}, col); err != nil {
						return err
					}
				}
			}

			for _, col := range []string{"RadioID", "AntennaID", "MyRig", "MyAntenna", "TXPwr"} {
				if !m.HasColumn(&v0010QSOAlter{}, col) {
					if err := m.AddColumn(&v0010QSOAlter{}, col); err != nil {
						return err
					}
				}
			}
			for _, col := range []string{"RadioID", "AntennaID"} {
				if !m.HasIndex(&v0010QSOAlter{}, col) {
					if err := m.CreateIndex(&v0010QSOAlter{}, col); err != nil {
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

			for _, col := range []string{"AntennaID", "RadioID"} {
				if m.HasIndex(&v0010QSOAlter{}, col) {
					if err := m.DropIndex(&v0010QSOAlter{}, col); err != nil {
						return err
					}
				}
			}
			for _, col := range []string{"TXPwr", "MyAntenna", "MyRig", "AntennaID", "RadioID"} {
				if m.HasColumn(&v0010QSOAlter{}, col) {
					if err := m.DropColumn(&v0010QSOAlter{}, col); err != nil {
						return err
					}
				}
			}

			for _, col := range []string{"DefaultAntennaID", "DefaultRadioID"} {
				if m.HasIndex(&v0010StationLocationAlter{}, col) {
					if err := m.DropIndex(&v0010StationLocationAlter{}, col); err != nil {
						return err
					}
				}
				if m.HasColumn(&v0010StationLocationAlter{}, col) {
					if err := m.DropColumn(&v0010StationLocationAlter{}, col); err != nil {
						return err
					}
				}
			}

			if m.HasTable(&v0010Antenna{}) {
				if err := m.DropTable(&v0010Antenna{}); err != nil {
					return err
				}
			}
			if m.HasTable(&v0010Radio{}) {
				if err := m.DropTable(&v0010Radio{}); err != nil {
					return err
				}
			}

			return nil
		},
	}

	return goose.NewGoMigration(10, up, down)
}
