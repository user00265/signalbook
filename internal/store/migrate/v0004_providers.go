package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0004ProviderAccount struct {
	ID        string    `gorm:"type:char(36);primaryKey"`
	OwnerType string    `gorm:"type:varchar(16);not null;index:idx_pa_owner,priority:1"`
	OwnerID   string    `gorm:"type:char(36);not null;index:idx_pa_owner,priority:2"`
	Provider  string    `gorm:"type:varchar(32);not null;index"`
	Label     string    `gorm:"type:varchar(128);not null"`
	Username  string    `gorm:"type:varchar(128)"`
	Secret    string    `gorm:"type:text"`
	ExtraJSON string    `gorm:"type:text"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (v0004ProviderAccount) TableName() string { return "provider_accounts" }

type v0004LogbookProviderLink struct {
	ID                string     `gorm:"type:char(36);primaryKey"`
	LogbookID         string     `gorm:"type:char(36);not null;uniqueIndex:idx_lpl_lb_prov,priority:1"`
	Provider          string     `gorm:"type:varchar(32);not null;uniqueIndex:idx_lpl_lb_prov,priority:2"`
	ProviderAccountID string     `gorm:"type:char(36);not null;index"`
	UploadEnabled     bool       `gorm:"not null;default:false"`
	DownloadEnabled   bool       `gorm:"not null;default:false"`
	LastSyncAt        *time.Time `gorm:""`
	LastSyncResult    string     `gorm:"type:text"`
	CreatedAt         time.Time  `gorm:"not null"`
	UpdatedAt         time.Time  `gorm:"not null"`
}

func (v0004LogbookProviderLink) TableName() string { return "logbook_provider_links" }

type v0004LoTWCert struct {
	ID               string     `gorm:"type:char(36);primaryKey"`
	OwnerType        string     `gorm:"type:varchar(16);not null;index:idx_lc_owner,priority:1"`
	OwnerID          string     `gorm:"type:char(36);not null;index:idx_lc_owner,priority:2"`
	Callsign         string     `gorm:"type:varchar(32);not null;index"`
	DXCC             int        `gorm:""`
	Serial           string     `gorm:"type:varchar(64)"`
	Status           string     `gorm:"type:varchar(24);not null;default:'active'"`
	QSOStartDate     *time.Time `gorm:""`
	QSOEndDate       *time.Time `gorm:""`
	NotBefore        time.Time  `gorm:""`
	NotAfter         time.Time  `gorm:"index"`
	P12Data          []byte     `gorm:"not null"`
	P12Password      string     `gorm:"type:text"`
	LastUploadAt     *time.Time `gorm:""`
	LastUploadStatus string     `gorm:"type:text"`
	CreatedAt        time.Time  `gorm:"not null"`
	UpdatedAt        time.Time  `gorm:"not null"`
}

func (v0004LoTWCert) TableName() string { return "lotw_certs" }

type v0004LoTWPendingRenewal struct {
	ID            string    `gorm:"type:char(36);primaryKey"`
	OwnerType     string    `gorm:"type:varchar(16);not null;index:idx_lpr_owner,priority:1"`
	OwnerID       string    `gorm:"type:char(36);not null;index:idx_lpr_owner,priority:2"`
	Callsign      string    `gorm:"type:varchar(32);not null;index"`
	DXCC          int       `gorm:""`
	SourceCertID  string    `gorm:"type:char(36)"`
	PrivateKeyPEM string    `gorm:"type:text;not null"`
	CreatedAt     time.Time `gorm:"not null"`
}

func (v0004LoTWPendingRenewal) TableName() string { return "lotw_pending_renewals" }

type v0004LoTWDupe struct {
	DupeKey  string    `gorm:"type:varchar(128);primaryKey"`
	CertID   string    `gorm:"type:char(36);not null;index"`
	SignedAt time.Time `gorm:"not null"`
}

func (v0004LoTWDupe) TableName() string { return "lotw_dupes" }

func v0004ProvidersMigration(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().CreateTable(
				&v0004ProviderAccount{},
				&v0004LogbookProviderLink{},
				&v0004LoTWCert{},
				&v0004LoTWPendingRenewal{},
				&v0004LoTWDupe{},
			)
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().DropTable(
				&v0004LoTWDupe{},
				&v0004LoTWPendingRenewal{},
				&v0004LoTWCert{},
				&v0004LogbookProviderLink{},
				&v0004ProviderAccount{},
			)
		},
	}

	return goose.NewGoMigration(4, up, down)
}
