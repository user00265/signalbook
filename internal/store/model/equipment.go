package model

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Equipment owner scope constants for Radio and Antenna catalogs.
const (
	EquipmentOwnerUser    = "user"
	EquipmentOwnerLogbook = "logbook"
)

// BandList stores a list of canonical ADIF band names as a comma-separated string
// in SQL columns while marshaling as a JSON string array.
type BandList []string

// Value encodes BandList as a comma-separated string of normalized, unique band codes.
func (b BandList) Value() (driver.Value, error) {
	if len(b) == 0 {
		return "", nil
	}
	seen := make(map[string]struct{}, len(b))
	out := make([]string, 0, len(b))
	for _, raw := range b {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return strings.Join(out, ","), nil
}

// Scan decodes a comma-separated SQL string or byte slice into BandList.
func (b *BandList) Scan(value any) error {
	if value == nil {
		*b = make(BandList, 0)
		return nil
	}

	var raw string
	switch v := value.(type) {
	case string:
		raw = v
	case []byte:
		raw = string(v)
	default:
		return fmt.Errorf("model: cannot scan %T into BandList", value)
	}

	raw = strings.TrimSpace(raw)
	if raw == "" {
		*b = make(BandList, 0)
		return nil
	}

	parts := strings.Split(raw, ",")
	out := make(BandList, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	*b = out
	return nil
}

// MarshalJSON ensures an empty or nil BandList encodes as [] rather than null.
func (b BandList) MarshalJSON() ([]byte, error) {
	if b == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]string(b))
}

// Radio represents a user-owned or club-logbook-owned transceiver in the equipment catalog.
type Radio struct {
	ID            string    `gorm:"type:char(36);primaryKey" json:"id"`
	OwnerType     string    `gorm:"column:owner_type;type:varchar(16);not null;index:idx_radios_owner,priority:1" json:"owner_type"`
	OwnerID       string    `gorm:"column:owner_id;type:char(36);not null;index:idx_radios_owner,priority:2" json:"owner_id"`
	Name          string    `gorm:"column:name;type:varchar(128);not null" json:"name"`
	Manufacturer  string    `gorm:"column:manufacturer;type:varchar(64);not null;default:''" json:"manufacturer"`
	Model         string    `gorm:"column:model;type:varchar(64);not null;default:''" json:"model"`
	MaxPowerWatts int       `gorm:"column:max_power_watts;type:int;not null;default:0" json:"max_power_watts"`
	Bands         BandList  `gorm:"column:bands;type:text" json:"bands"`
	SerialNumber  string    `gorm:"column:serial_number;type:varchar(128);not null;default:''" json:"serial_number"`
	PurchaseDate  string    `gorm:"column:purchase_date;type:varchar(10);not null;default:''" json:"purchase_date"`
	Enabled       bool      `gorm:"column:enabled;not null;default:true" json:"enabled"`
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
	ID            string    `gorm:"type:char(36);primaryKey" json:"id"`
	OwnerType     string    `gorm:"column:owner_type;type:varchar(16);not null;index:idx_antennas_owner,priority:1" json:"owner_type"`
	OwnerID       string    `gorm:"column:owner_id;type:char(36);not null;index:idx_antennas_owner,priority:2" json:"owner_id"`
	Name          string    `gorm:"column:name;type:varchar(128);not null" json:"name"`
	AntennaType   string    `gorm:"column:antenna_type;type:varchar(64);not null;default:''" json:"antenna_type"`
	Bands         BandList  `gorm:"column:bands;type:varchar(128);not null;default:''" json:"bands"`
	MaxPowerWatts int       `gorm:"column:max_power_watts;type:int;not null;default:0" json:"max_power_watts"`
	PurchaseDate  string    `gorm:"column:purchase_date;type:varchar(10);not null;default:''" json:"purchase_date"`
	Enabled       bool      `gorm:"column:enabled;not null;default:true" json:"enabled"`
	Notes         string    `gorm:"column:notes;type:text" json:"notes"`
	CreatedAt     time.Time `gorm:"column:created_at;not null" json:"created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at;not null" json:"updated_at"`
}

// TableName returns the database table name for Antenna.
func (Antenna) TableName() string {
	return "antennas"
}
