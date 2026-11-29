package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0008LogbookAlter struct {
	OQRSAllowBureau     bool `gorm:"column:oqrs_allow_bureau;not null;default:true"`
	OQRSAllowDirect     bool `gorm:"column:oqrs_allow_direct;not null;default:true"`
	OQRSAllowElectronic bool `gorm:"column:oqrs_allow_electronic;not null;default:false"`
	OQRSAutoMatch       bool `gorm:"column:oqrs_auto_match;not null;default:true"`
	OQRSAutoMatchDirect bool `gorm:"column:oqrs_auto_match_direct;not null;default:true"`
}

func (v0008LogbookAlter) TableName() string { return "logbooks" }

type v0008QSOAlter struct {
	QSLSentVia string `gorm:"column:qsl_sent_via;type:varchar(4);not null;default:''"`
}

func (v0008QSOAlter) TableName() string { return "qsos" }

type v0008OQRSRequest struct {
	ID                   string    `gorm:"type:char(36);primaryKey"`
	LogbookID            string    `gorm:"type:char(36);not null;index:idx_oqrs_logbook_status,priority:1"`
	QSOID                *string   `gorm:"type:char(36);index"`
	StationCallsign      string    `gorm:"type:varchar(32);not null;index"`
	RequesterCallsign    string    `gorm:"type:varchar(32);not null;index"`
	QSODate              string    `gorm:"type:varchar(10);not null"`
	QSOTime              string    `gorm:"type:varchar(5);not null"`
	Band                 string    `gorm:"type:varchar(16);not null"`
	Mode                 string    `gorm:"type:varchar(32);not null"`
	QSLRoute             string    `gorm:"type:varchar(4);not null;default:''"`
	Status               string    `gorm:"type:varchar(16);not null;index:idx_oqrs_logbook_status,priority:2"`
	RequesterEmail       string    `gorm:"type:text;not null"`
	MailingAddress       string    `gorm:"type:text;not null"`
	Note                 string    `gorm:"type:text;not null"`
	IsRerequest          bool      `gorm:"not null;default:false"`
	RerequestReason      string    `gorm:"type:text;not null"`
	AutoCompleteProvider string    `gorm:"type:varchar(16);not null;default:''"`
	CreatedAt            time.Time `gorm:"not null;index"`
	UpdatedAt            time.Time `gorm:"not null"`
}

func (v0008OQRSRequest) TableName() string { return "oqrs_requests" }

func v0008OQRSMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			if err := m.CreateTable(&v0008OQRSRequest{}); err != nil {
				return err
			}

			for _, col := range []string{
				"OQRSAllowBureau",
				"OQRSAllowDirect",
				"OQRSAllowElectronic",
				"OQRSAutoMatch",
				"OQRSAutoMatchDirect",
			} {
				if !m.HasColumn(&v0008LogbookAlter{}, col) {
					if err := m.AddColumn(&v0008LogbookAlter{}, col); err != nil {
						return err
					}
				}
			}

			if !m.HasColumn(&v0008QSOAlter{}, "QSLSentVia") {
				if err := m.AddColumn(&v0008QSOAlter{}, "QSLSentVia"); err != nil {
					return err
				}
			}

			return nil
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			if m.HasColumn(&v0008QSOAlter{}, "QSLSentVia") {
				if err := m.DropColumn(&v0008QSOAlter{}, "QSLSentVia"); err != nil {
					return err
				}
			}

			for _, col := range []string{
				"OQRSAutoMatchDirect",
				"OQRSAutoMatch",
				"OQRSAllowElectronic",
				"OQRSAllowDirect",
				"OQRSAllowBureau",
			} {
				if m.HasColumn(&v0008LogbookAlter{}, col) {
					if err := m.DropColumn(&v0008LogbookAlter{}, col); err != nil {
						return err
					}
				}
			}

			return m.DropTable(&v0008OQRSRequest{})
		},
	}

	return goose.NewGoMigration(8, up, down)
}
