package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0007InstanceSecret struct {
	ID        string    `gorm:"type:char(36);primaryKey"`
	Key       string    `gorm:"type:varchar(64);not null;uniqueIndex"`
	Value     string    `gorm:"type:text;not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (v0007InstanceSecret) TableName() string { return "instance_secrets" }

type v0007UserToken struct {
	ID        string     `gorm:"type:char(36);primaryKey"`
	UserID    string     `gorm:"type:char(36);not null;index"`
	Purpose   string     `gorm:"type:varchar(32);not null;index"`
	TokenHash string     `gorm:"type:char(64);not null;uniqueIndex"`
	ExpiresAt time.Time  `gorm:"not null;index"`
	UsedAt    *time.Time `gorm:""`
	CreatedAt time.Time  `gorm:"not null"`
}

func (v0007UserToken) TableName() string { return "user_tokens" }

type v0007AppMode struct {
	Mode      string    `gorm:"type:varchar(32);primaryKey"`
	Submode   string    `gorm:"type:varchar(32);primaryKey"`
	Enabled   bool      `gorm:"not null;default:true"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (v0007AppMode) TableName() string { return "app_modes" }

type v0007AppContest struct {
	ID        string    `gorm:"type:char(36);primaryKey"`
	ADIFID    string    `gorm:"type:varchar(64);not null;uniqueIndex"`
	Name      string    `gorm:"type:varchar(128);not null"`
	Enabled   bool      `gorm:"not null;default:true"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (v0007AppContest) TableName() string { return "app_contests" }

type v0007UserAlter struct {
	FailedLoginCount int        `gorm:"not null;default:0"`
	LockedUntil      *time.Time `gorm:""`
	InvitePending    bool       `gorm:"not null;default:false"`
	PreferencesJSON  string     `gorm:"type:text"`
}

func (v0007UserAlter) TableName() string { return "users" }

type v0007LogbookAlter struct {
	OQRSEnabled     bool   `gorm:"not null;default:false"`
	OQRSNote        string `gorm:"type:text"`
	OQRSNotifyEmail bool   `gorm:"not null;default:true"`
}

func (v0007LogbookAlter) TableName() string { return "logbooks" }

func v0007SettingsMailerMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			m := gormDB.WithContext(ctx).Migrator()
			if err := m.CreateTable(
				&v0007InstanceSecret{},
				&v0007UserToken{},
				&v0007AppMode{},
				&v0007AppContest{},
			); err != nil {
				return err
			}

			for _, col := range []string{"FailedLoginCount", "LockedUntil", "InvitePending", "PreferencesJSON"} {
				if !m.HasColumn(&v0007UserAlter{}, col) {
					if err := m.AddColumn(&v0007UserAlter{}, col); err != nil {
						return err
					}
				}
			}

			for _, col := range []string{"OQRSEnabled", "OQRSNote", "OQRSNotifyEmail"} {
				if !m.HasColumn(&v0007LogbookAlter{}, col) {
					if err := m.AddColumn(&v0007LogbookAlter{}, col); err != nil {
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
			for _, col := range []string{"OQRSNotifyEmail", "OQRSNote", "OQRSEnabled"} {
				if m.HasColumn(&v0007LogbookAlter{}, col) {
					if err := m.DropColumn(&v0007LogbookAlter{}, col); err != nil {
						return err
					}
				}
			}
			for _, col := range []string{"PreferencesJSON", "InvitePending", "LockedUntil", "FailedLoginCount"} {
				if m.HasColumn(&v0007UserAlter{}, col) {
					if err := m.DropColumn(&v0007UserAlter{}, col); err != nil {
						return err
					}
				}
			}
			return m.DropTable(
				&v0007AppContest{},
				&v0007AppMode{},
				&v0007UserToken{},
				&v0007InstanceSecret{},
			)
		},
	}

	return goose.NewGoMigration(7, up, down)
}
