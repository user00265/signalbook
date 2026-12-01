package model

import "time"

// Equipment owner scope constants for Radio and Antenna catalogs.
const (
	EquipmentOwnerUser    = "user"
	EquipmentOwnerLogbook = "logbook"
)

// Radio represents a user-owned or club-logbook-owned transceiver in the equipment catalog.
type Radio struct {
	ID            string    `gorm:"type:char(36);primaryKey" json:"id"`
	OwnerType     string    `gorm:"column:owner_type;type:varchar(16);not null;index:idx_radios_owner,priority:1" json:"owner_type"`
	OwnerID       string    `gorm:"column:owner_id;type:char(36);not null;index:idx_radios_owner,priority:2" json:"owner_id"`
	Name          string    `gorm:"column:name;type:varchar(128);not null" json:"name"`
	Manufacturer  string    `gorm:"column:manufacturer;type:varchar(64);not null;default:''" json:"manufacturer"`
	Model         string    `gorm:"column:model;type:varchar(64);not null;default:''" json:"model"`
	MaxPowerWatts int       `gorm:"column:max_power_watts;type:int;not null;default:0" json:"max_power_watts"`
	Notes         string    `gorm:"column:notes;type:text" json:"notes"`
	CreatedAt     time.Time `gorm:"column:created_at;not null" json:"created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at;not null" json:"updated_at"`
}

// TableName returns the database table name for Radio.
func (Radio) TableName() string {
	return "radios"
}

// Antenna represents a user-owned or club-logbook-owned antenna in the equipment catalog.
type Antenna struct {
	ID          string    `gorm:"type:char(36);primaryKey" json:"id"`
	OwnerType   string    `gorm:"column:owner_type;type:varchar(16);not null;index:idx_antennas_owner,priority:1" json:"owner_type"`
	OwnerID     string    `gorm:"column:owner_id;type:char(36);not null;index:idx_antennas_owner,priority:2" json:"owner_id"`
	Name        string    `gorm:"column:name;type:varchar(128);not null" json:"name"`
	AntennaType string    `gorm:"column:antenna_type;type:varchar(64);not null;default:''" json:"antenna_type"`
	Bands       string    `gorm:"column:bands;type:varchar(128);not null;default:''" json:"bands"`
	Notes       string    `gorm:"column:notes;type:text" json:"notes"`
	CreatedAt   time.Time `gorm:"column:created_at;not null" json:"created_at"`
	UpdatedAt   time.Time `gorm:"column:updated_at;not null" json:"updated_at"`
}

// TableName returns the database table name for Antenna.
func (Antenna) TableName() string {
	return "antennas"
}
