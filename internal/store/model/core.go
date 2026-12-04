// Package model defines dialect-neutral GORM models shared by the frontend and worker.
package model

import "time"

// KeyringEntry stores a wrapped data encryption key version in the keyring table.
type KeyringEntry struct {
	Version    int        `gorm:"primaryKey;autoIncrement:false"`
	WrappedDEK []byte     `gorm:"not null"`
	Status     string     `gorm:"type:varchar(16);not null;index"`
	CreatedAt  time.Time  `gorm:"not null"`
	RotatedAt  *time.Time `gorm:""`
}

// TableName returns the database table name for KeyringEntry.
func (KeyringEntry) TableName() string {
	return "keyring"
}

// Job represents a persistent background task in the database queue adapter.
type Job struct {
	ID          string     `gorm:"type:char(36);primaryKey"`
	TaskType    string     `gorm:"type:varchar(128);not null;index"`
	Queue       string     `gorm:"type:varchar(32);not null;default:'default';index" json:"queue"`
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

// TableName returns the database table name for Job.
func (Job) TableName() string {
	return "jobs"
}

// Session stores an authenticated browser or token session.
type Session struct {
	ID         string    `gorm:"type:char(36);primaryKey"`
	UserID     string    `gorm:"type:char(36);not null;index"`
	TokenHash  string    `gorm:"type:char(64);not null;uniqueIndex"`
	ExpiresAt  time.Time `gorm:"not null;index"`
	CreatedAt  time.Time `gorm:"not null"`
	LastSeenAt time.Time `gorm:"not null"`
	UserAgent  string    `gorm:"type:varchar(255)"`
	IPAddress  string    `gorm:"type:varchar(64)"`
}

// TableName returns the database table name for Session.
func (Session) TableName() string {
	return "sessions"
}

// Lease coordinates exclusive execution of scheduled tasks across replicas.
type Lease struct {
	Name      string    `gorm:"type:varchar(128);primaryKey"`
	HolderID  string    `gorm:"type:varchar(64);not null"`
	ExpiresAt time.Time `gorm:"not null;index"`
	UpdatedAt time.Time `gorm:"not null"`
}

// TableName returns the database table name for Lease.
func (Lease) TableName() string {
	return "leases"
}

// InstanceHeartbeat records liveness metadata for a frontend or worker replica.
type InstanceHeartbeat struct {
	InstanceID string    `gorm:"type:varchar(64);primaryKey" json:"instance_id"`
	Role       string    `gorm:"type:varchar(32);not null;index" json:"role"`
	Version    string    `gorm:"type:varchar(64);not null" json:"version"`
	Hostname   string    `gorm:"type:varchar(255)" json:"hostname"`
	LastSeenAt time.Time `gorm:"not null;index" json:"last_seen_at"`
	ExpiresAt  time.Time `gorm:"not null;index" json:"expires_at"`
}

// TableName returns the database table name for InstanceHeartbeat.
func (InstanceHeartbeat) TableName() string {
	return "instance_heartbeats"
}

// Blob stores binary objects for the database blobstore adapter.
type Blob struct {
	ID          string     `gorm:"type:char(36);primaryKey"`
	Namespace   string     `gorm:"type:varchar(32);not null;uniqueIndex:idx_blobs_ns_key,priority:1"`
	ObjectKey   string     `gorm:"type:varchar(255);not null;uniqueIndex:idx_blobs_ns_key,priority:2"`
	ContentType string     `gorm:"type:varchar(128)"`
	Size        int64      `gorm:"not null"`
	Data        []byte     `gorm:"not null"`
	ExpiresAt   *time.Time `gorm:"index"`
	CreatedAt   time.Time  `gorm:"not null"`
}

// TableName returns the database table name for Blob.
func (Blob) TableName() string {
	return "blobs"
}
