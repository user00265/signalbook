package migrate

import (
	"context"
	"database/sql"
	"time"

	"github.com/pressly/goose/v3"
	"gorm.io/gorm"
)

type v0001KeyringEntry struct {
	Version    int        `gorm:"primaryKey;autoIncrement:false"`
	WrappedDEK []byte     `gorm:"not null"`
	Status     string     `gorm:"type:varchar(16);not null;index"`
	CreatedAt  time.Time  `gorm:"not null"`
	RotatedAt  *time.Time `gorm:""`
}

func (v0001KeyringEntry) TableName() string { return "keyring" }

type v0001Job struct {
	ID          string     `gorm:"type:char(36);primaryKey"`
	TaskType    string     `gorm:"type:varchar(128);not null;index"`
	Payload     []byte     `gorm:"not null"`
	Status      string     `gorm:"type:varchar(24);not null;index:idx_jobs_claim,priority:1"`
	RunAt       time.Time  `gorm:"not null;index:idx_jobs_claim,priority:2"`
	Attempts    int        `gorm:"not null;default:0"`
	MaxAttempts int        `gorm:"not null;default:5"`
	LastError   string     `gorm:"type:text"`
	LockedBy    string     `gorm:"type:varchar(64)"`
	LockedAt    *time.Time `gorm:""`
	CreatedAt   time.Time  `gorm:"not null"`
	UpdatedAt   time.Time  `gorm:"not null"`
	CompletedAt *time.Time `gorm:""`
}

func (v0001Job) TableName() string { return "jobs" }

type v0001Session struct {
	ID         string    `gorm:"type:char(36);primaryKey"`
	UserID     string    `gorm:"type:char(36);not null;index"`
	TokenHash  string    `gorm:"type:char(64);not null;uniqueIndex"`
	ExpiresAt  time.Time `gorm:"not null;index"`
	CreatedAt  time.Time `gorm:"not null"`
	LastSeenAt time.Time `gorm:"not null"`
	UserAgent  string    `gorm:"type:varchar(255)"`
	IPAddress  string    `gorm:"type:varchar(64)"`
}

func (v0001Session) TableName() string { return "sessions" }

type v0001Lease struct {
	Name      string    `gorm:"type:varchar(128);primaryKey"`
	HolderID  string    `gorm:"type:varchar(64);not null"`
	ExpiresAt time.Time `gorm:"not null;index"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (v0001Lease) TableName() string { return "leases" }

type v0001InstanceHeartbeat struct {
	InstanceID string    `gorm:"type:varchar(64);primaryKey"`
	Role       string    `gorm:"type:varchar(32);not null;index"`
	Version    string    `gorm:"type:varchar(64);not null"`
	Hostname   string    `gorm:"type:varchar(255)"`
	LastSeenAt time.Time `gorm:"not null;index"`
	ExpiresAt  time.Time `gorm:"not null;index"`
}

func (v0001InstanceHeartbeat) TableName() string { return "instance_heartbeats" }

type v0001Blob struct {
	ID          string     `gorm:"type:char(36);primaryKey"`
	Namespace   string     `gorm:"type:varchar(32);not null;uniqueIndex:idx_blobs_ns_key,priority:1"`
	ObjectKey   string     `gorm:"type:varchar(255);not null;uniqueIndex:idx_blobs_ns_key,priority:2"`
	ContentType string     `gorm:"type:varchar(128)"`
	Size        int64      `gorm:"not null"`
	Data        []byte     `gorm:"not null"`
	ExpiresAt   *time.Time `gorm:"index"`
	CreatedAt   time.Time  `gorm:"not null"`
}

func (v0001Blob) TableName() string { return "blobs" }

func v0001Initial(gormDB *gorm.DB) *goose.Migration {
	up := &goose.GoFunc{
		// Use RunDB rather than RunTx because MySQL/MariaDB DDL issues implicit commits.
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().CreateTable(
				&v0001KeyringEntry{},
				&v0001Job{},
				&v0001Session{},
				&v0001Lease{},
				&v0001InstanceHeartbeat{},
				&v0001Blob{},
			)
		},
	}

	down := &goose.GoFunc{
		RunDB: func(ctx context.Context, _ *sql.DB) error {
			return gormDB.WithContext(ctx).Migrator().DropTable(
				&v0001Blob{},
				&v0001InstanceHeartbeat{},
				&v0001Lease{},
				&v0001Session{},
				&v0001Job{},
				&v0001KeyringEntry{},
			)
		},
	}

	return goose.NewGoMigration(1, up, down)
}
