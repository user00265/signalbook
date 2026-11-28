package blobstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/store/model"
)

// DBStore implements Store using the blobs database table via GORM.
type DBStore struct {
	db *gorm.DB
}

var _ Store = (*DBStore)(nil)

// NewDB creates a database-backed blob store.
func NewDB(db *gorm.DB) *DBStore {
	return &DBStore{db: db}
}

// Put stores or replaces a blob keyed by (namespace, object_key).
func (s *DBStore) Put(ctx context.Context, ns Namespace, key string, r io.Reader, opts PutOptions) (ObjectMeta, error) {
	if err := validateTarget(ns, key); err != nil {
		return ObjectMeta{}, err
	}
	if r == nil {
		return ObjectMeta{}, errors.New("blobstore: nil reader")
	}

	data, err := io.ReadAll(r)
	if err != nil {
		return ObjectMeta{}, fmt.Errorf("blobstore: read object: %w", err)
	}

	blobID, err := id.New()
	if err != nil {
		return ObjectMeta{}, fmt.Errorf("blobstore: generate id: %w", err)
	}

	now := time.Now().UTC()
	row := model.Blob{
		ID:          blobID,
		Namespace:   string(ns),
		ObjectKey:   key,
		ContentType: opts.ContentType,
		Size:        int64(len(data)),
		Data:        data,
		ExpiresAt:   cloneTimeUTC(opts.ExpiresAt),
		CreatedAt:   now,
	}

	err = s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "namespace"},
			{Name: "object_key"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"content_type",
			"size",
			"data",
			"expires_at",
			"created_at",
		}),
	}).Create(&row).Error
	if err != nil {
		return ObjectMeta{}, fmt.Errorf("blobstore: upsert blob: %w", err)
	}

	return blobToMeta(row), nil
}

// Get retrieves an object's payload and metadata.
func (s *DBStore) Get(ctx context.Context, ns Namespace, key string) (io.ReadCloser, ObjectMeta, error) {
	if err := validateTarget(ns, key); err != nil {
		return nil, ObjectMeta{}, err
	}

	var row model.Blob
	err := s.db.WithContext(ctx).
		Where("namespace = ? AND object_key = ?", string(ns), key).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ObjectMeta{}, ErrNotFound
		}
		return nil, ObjectMeta{}, fmt.Errorf("blobstore: get blob: %w", err)
	}

	return io.NopCloser(bytes.NewReader(row.Data)), blobToMeta(row), nil
}

// Stat returns an object's metadata without loading its payload bytes.
func (s *DBStore) Stat(ctx context.Context, ns Namespace, key string) (ObjectMeta, error) {
	if err := validateTarget(ns, key); err != nil {
		return ObjectMeta{}, err
	}

	var row model.Blob
	err := s.db.WithContext(ctx).
		Select("namespace", "object_key", "content_type", "size", "expires_at", "created_at").
		Where("namespace = ? AND object_key = ?", string(ns), key).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ObjectMeta{}, ErrNotFound
		}
		return ObjectMeta{}, fmt.Errorf("blobstore: stat blob: %w", err)
	}

	return blobToMeta(row), nil
}

// Delete removes a stored object from the database.
func (s *DBStore) Delete(ctx context.Context, ns Namespace, key string) error {
	if err := validateTarget(ns, key); err != nil {
		return err
	}

	res := s.db.WithContext(ctx).
		Where("namespace = ? AND object_key = ?", string(ns), key).
		Delete(&model.Blob{})
	if res.Error != nil {
		return fmt.Errorf("blobstore: delete blob: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// PruneExpired deletes all blobs whose ExpiresAt timestamp is at or before now.
func (s *DBStore) PruneExpired(ctx context.Context, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).
		Where("expires_at IS NOT NULL AND expires_at <= ?", now.UTC()).
		Delete(&model.Blob{})
	if res.Error != nil {
		return 0, fmt.Errorf("blobstore: prune expired blobs: %w", res.Error)
	}
	return res.RowsAffected, nil
}

func blobToMeta(row model.Blob) ObjectMeta {
	return ObjectMeta{
		Namespace:   Namespace(row.Namespace),
		Key:         row.ObjectKey,
		ContentType: row.ContentType,
		Size:        row.Size,
		ExpiresAt:   cloneTimeUTC(row.ExpiresAt),
		CreatedAt:   row.CreatedAt.UTC(),
	}
}
