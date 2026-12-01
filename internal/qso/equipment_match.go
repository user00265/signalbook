package qso

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/store/model"
)

const minSubstringMatchLen = 4

// EquipmentCatalog holds the visible radios and antennas for an operator and logbook
// so ADIF imports can match MY_RIG and MY_ANTENNA without per-record queries.
type EquipmentCatalog struct {
	Radios   []model.Radio
	Antennas []model.Antenna
}

// LoadEquipmentCatalog loads personal gear owned by userID plus club logbook gear
// owned by logbookID.
func LoadEquipmentCatalog(ctx context.Context, db *gorm.DB, userID, logbookID string) (EquipmentCatalog, error) {
	var catalog EquipmentCatalog
	if db == nil {
		return catalog, nil
	}

	userID = strings.TrimSpace(userID)
	logbookID = strings.TrimSpace(logbookID)
	if userID == "" && logbookID == "" {
		return catalog, nil
	}

	applyOwnerFilter := func(tx *gorm.DB) *gorm.DB {
		switch {
		case userID != "" && logbookID != "":
			return tx.Where(
				"(owner_type = ? AND owner_id = ?) OR (owner_type = ? AND owner_id = ?)",
				model.EquipmentOwnerUser, userID,
				model.EquipmentOwnerLogbook, logbookID,
			)
		case userID != "":
			return tx.Where("owner_type = ? AND owner_id = ?", model.EquipmentOwnerUser, userID)
		default:
			return tx.Where("owner_type = ? AND owner_id = ?", model.EquipmentOwnerLogbook, logbookID)
		}
	}

	if err := applyOwnerFilter(db.WithContext(ctx).Model(&model.Radio{})).
		Order("name ASC, id ASC").
		Find(&catalog.Radios).Error; err != nil {
		return EquipmentCatalog{}, fmt.Errorf("qso: load radios catalog: %w", err)
	}

	if err := applyOwnerFilter(db.WithContext(ctx).Model(&model.Antenna{})).
		Order("name ASC, id ASC").
		Find(&catalog.Antennas).Error; err != nil {
		return EquipmentCatalog{}, fmt.Errorf("qso: load antennas catalog: %w", err)
	}

	return catalog, nil
}

// normalizeEquipmentKey lowercases s and keeps only ASCII letters and digits.
func normalizeEquipmentKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + ('a' - 'A'))
		case (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'):
			b.WriteByte(c)
		}
	}
	return b.String()
}

// MatchRadio returns the ID of the unique matching radio in the catalog for raw,
// or nil when no unambiguous match exists.
func (c EquipmentCatalog) MatchRadio(raw string) *string {
	key := normalizeEquipmentKey(raw)
	if key == "" || len(c.Radios) == 0 {
		return nil
	}

	// Tier 1: exact normalized match against name, model, or manufacturer + model.
	var exactID string
	exactCount := 0
	for i := range c.Radios {
		r := c.Radios[i]
		nameKey := normalizeEquipmentKey(r.Name)
		modelKey := normalizeEquipmentKey(r.Model)
		mfgModelKey := ""
		if r.Manufacturer != "" && r.Model != "" {
			mfgModelKey = normalizeEquipmentKey(r.Manufacturer + r.Model)
		}
		if key == nameKey || (modelKey != "" && key == modelKey) || (mfgModelKey != "" && key == mfgModelKey) {
			exactID = r.ID
			exactCount++
		}
	}
	if exactCount == 1 {
		idCopy := exactID
		return &idCopy
	}
	if exactCount > 1 {
		return nil
	}

	// Tier 2: substring containment (both normalized strings >= 4 chars) against name or model.
	if len(key) < minSubstringMatchLen {
		return nil
	}
	var subID string
	subCount := 0
	for i := range c.Radios {
		r := c.Radios[i]
		if containsNormalized(key, normalizeEquipmentKey(r.Name)) ||
			containsNormalized(key, normalizeEquipmentKey(r.Model)) {
			subID = r.ID
			subCount++
		}
	}
	if subCount == 1 {
		idCopy := subID
		return &idCopy
	}
	return nil
}

// MatchAntenna returns the ID of the unique matching antenna in the catalog for raw,
// or nil when no unambiguous match exists.
func (c EquipmentCatalog) MatchAntenna(raw string) *string {
	key := normalizeEquipmentKey(raw)
	if key == "" || len(c.Antennas) == 0 {
		return nil
	}

	// Tier 1: exact normalized match against name.
	var exactID string
	exactCount := 0
	for i := range c.Antennas {
		a := c.Antennas[i]
		if key == normalizeEquipmentKey(a.Name) {
			exactID = a.ID
			exactCount++
		}
	}
	if exactCount == 1 {
		idCopy := exactID
		return &idCopy
	}
	if exactCount > 1 {
		return nil
	}

	// Tier 2: substring containment (both normalized strings >= 4 chars) against name.
	if len(key) < minSubstringMatchLen {
		return nil
	}
	var subID string
	subCount := 0
	for i := range c.Antennas {
		a := c.Antennas[i]
		if containsNormalized(key, normalizeEquipmentKey(a.Name)) {
			subID = a.ID
			subCount++
		}
	}
	if subCount == 1 {
		idCopy := subID
		return &idCopy
	}
	return nil
}

func containsNormalized(a, b string) bool {
	if len(a) < minSubstringMatchLen || len(b) < minSubstringMatchLen {
		return false
	}
	return strings.Contains(a, b) || strings.Contains(b, a)
}
