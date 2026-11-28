package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/user00265/signalbook/internal/store/model"
)

// DBStore persists sessions in a SQL database through GORM.
type DBStore struct {
	db *gorm.DB
}

var _ Store = (*DBStore)(nil)

// NewDB returns a database-backed session Store.
func NewDB(db *gorm.DB) *DBStore {
	return &DBStore{db: db}
}

// Create generates a new session token, persists its hash, and returns the raw token and session record.
func (s *DBStore) Create(ctx context.Context, opts CreateOptions) (string, model.Session, error) {
	raw, sess, err := newSession(opts)
	if err != nil {
		return "", model.Session{}, err
	}

	if err := s.db.WithContext(ctx).Create(&sess).Error; err != nil {
		return "", model.Session{}, fmt.Errorf("session: create: %w", err)
	}

	return raw, sess, nil
}

// Get looks up a non-expired session by its raw token.
func (s *DBStore) Get(ctx context.Context, token string) (model.Session, error) {
	if token == "" {
		return model.Session{}, ErrNotFound
	}

	now := time.Now().UTC()
	var sess model.Session
	err := s.db.WithContext(ctx).
		Where("token_hash = ? AND expires_at > ?", HashToken(token), now).
		First(&sess).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Session{}, ErrNotFound
	}
	if err != nil {
		return model.Session{}, fmt.Errorf("session: get: %w", err)
	}
	if !sess.ExpiresAt.After(now) {
		return model.Session{}, ErrNotFound
	}

	return sess, nil
}

// Touch extends a live session's expiry and updates its last-seen timestamp.
func (s *DBStore) Touch(ctx context.Context, token string, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("session: TTL must be positive")
	}
	if token == "" {
		return ErrNotFound
	}

	now := time.Now().UTC()
	res := s.db.WithContext(ctx).
		Model(&model.Session{}).
		Where("token_hash = ? AND expires_at > ?", HashToken(token), now).
		Updates(map[string]any{
			"last_seen_at": now,
			"expires_at":   now.Add(ttl),
		})
	if res.Error != nil {
		return fmt.Errorf("session: touch: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}

	return nil
}

// Delete removes a single session by its raw token.
func (s *DBStore) Delete(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}

	if err := s.db.WithContext(ctx).
		Where("token_hash = ?", HashToken(token)).
		Delete(&model.Session{}).Error; err != nil {
		return fmt.Errorf("session: delete: %w", err)
	}

	return nil
}

// DeleteByUser revokes all sessions belonging to a user.
func (s *DBStore) DeleteByUser(ctx context.Context, userID string) error {
	if userID == "" {
		return nil
	}

	if err := s.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Delete(&model.Session{}).Error; err != nil {
		return fmt.Errorf("session: delete by user: %w", err)
	}

	return nil
}
