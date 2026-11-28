package lease

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/store/model"
)

var _ Store = (*DBStore)(nil)

// DBStore implements Store using GORM across Postgres, MySQL, and MariaDB.
type DBStore struct {
	db *gorm.DB
}

// NewDB returns a database-backed lease and heartbeat store.
func NewDB(db *gorm.DB) *DBStore {
	return &DBStore{db: db}
}

// Acquire claims the named lease for holderID if unheld, expired, or already held by holderID.
func (s *DBStore) Acquire(ctx context.Context, name, holderID string, ttl time.Duration) (bool, error) {
	if err := validateLeaseArgs(name, holderID, ttl); err != nil {
		return false, err
	}

	now := time.Now().UTC()
	expiresAt := now.Add(ttl)

	var acquired bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("name = ? AND expires_at <= ?", name, now).Delete(&model.Lease{}).Error; err != nil {
			return fmt.Errorf("delete expired lease: %w", err)
		}

		entry := model.Lease{
			Name:      name,
			HolderID:  holderID,
			ExpiresAt: expiresAt,
			UpdatedAt: now,
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&entry)
		if res.Error != nil {
			return fmt.Errorf("insert lease: %w", res.Error)
		}
		if res.RowsAffected > 0 {
			acquired = true
			return nil
		}

		upd := tx.Model(&model.Lease{}).
			Where("name = ? AND holder_id = ?", name, holderID).
			Updates(map[string]any{
				"expires_at": expiresAt,
				"updated_at": now,
			})
		if upd.Error != nil {
			return fmt.Errorf("re-acquire lease: %w", upd.Error)
		}
		if upd.RowsAffected > 0 {
			acquired = true
			return nil
		}

		// MySQL reports 0 rows affected when timestamps match existing values.
		var count int64
		if err := tx.Model(&model.Lease{}).
			Where("name = ? AND holder_id = ? AND expires_at > ?", name, holderID, now).
			Count(&count).Error; err != nil {
			return fmt.Errorf("verify lease holder: %w", err)
		}
		acquired = count > 0
		return nil
	})
	if err != nil {
		return false, err
	}
	return acquired, nil
}

// Renew extends an active lease held by holderID.
func (s *DBStore) Renew(ctx context.Context, name, holderID string, ttl time.Duration) (bool, error) {
	if err := validateLeaseArgs(name, holderID, ttl); err != nil {
		return false, err
	}

	now := time.Now().UTC()
	expiresAt := now.Add(ttl)

	res := s.db.WithContext(ctx).
		Model(&model.Lease{}).
		Where("name = ? AND holder_id = ? AND expires_at > ?", name, holderID, now).
		Updates(map[string]any{
			"expires_at": expiresAt,
			"updated_at": now,
		})
	if res.Error != nil {
		return false, fmt.Errorf("renew lease: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// Release deletes the named lease if currently held by holderID.
func (s *DBStore) Release(ctx context.Context, name, holderID string) error {
	if name == "" {
		return errEmptyLeaseName
	}
	if holderID == "" {
		return errEmptyHolderID
	}

	if err := s.db.WithContext(ctx).
		Where("name = ? AND holder_id = ?", name, holderID).
		Delete(&model.Lease{}).Error; err != nil {
		return fmt.Errorf("release lease: %w", err)
	}
	return nil
}

// Heartbeat upserts an instance's liveness record with UTC timestamps.
func (s *DBStore) Heartbeat(ctx context.Context, hb model.InstanceHeartbeat, ttl time.Duration) error {
	if hb.InstanceID == "" {
		return errEmptyInstanceID
	}
	if ttl <= 0 {
		return errNonPositiveTTL
	}

	now := time.Now().UTC()
	hb.LastSeenAt = now
	hb.ExpiresAt = now.Add(ttl)

	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "instance_id"}},
			UpdateAll: true,
		}).
		Create(&hb).Error; err != nil {
		return fmt.Errorf("upsert heartbeat: %w", err)
	}
	return nil
}

// ListInstances returns all non-expired instance heartbeats ordered by role and instance ID.
func (s *DBStore) ListInstances(ctx context.Context) ([]model.InstanceHeartbeat, error) {
	now := time.Now().UTC()

	var instances []model.InstanceHeartbeat
	if err := s.db.WithContext(ctx).
		Where("expires_at > ?", now).
		Order("role ASC, instance_id ASC").
		Find(&instances).Error; err != nil {
		return nil, fmt.Errorf("list instances: %w", err)
	}
	return instances, nil
}
