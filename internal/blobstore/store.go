// Package blobstore provides namespace-scoped binary object storage with filesystem and database backends.
package blobstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

// Namespace identifies a logical storage partition.
type Namespace string

const (
	// NamespaceUploads stores user uploads such as QSL card images and staged ADIF imports.
	NamespaceUploads Namespace = "uploads"
	// NamespaceExports stores generated temporary exports subject to TTL pruning.
	NamespaceExports Namespace = "exports"
)

const (
	maxKeyLength = 255
	metaDirName  = ".meta"
	tmpPrefix    = ".tmp-"
)

var (
	// ErrNotFound reports that the requested object does not exist.
	ErrNotFound = errors.New("blobstore: object not found")
	// ErrInvalidKey reports an unsupported namespace or an unsafe object key.
	ErrInvalidKey = errors.New("blobstore: invalid key")
)

// ObjectMeta describes a stored object without its payload bytes.
type ObjectMeta struct {
	Namespace   Namespace
	Key         string
	ContentType string
	Size        int64
	ExpiresAt   *time.Time
	CreatedAt   time.Time
}

// PutOptions configures optional metadata on Store.Put.
type PutOptions struct {
	ContentType string
	ExpiresAt   *time.Time
}

// Store defines the backend-agnostic binary object storage contract.
type Store interface {
	Put(ctx context.Context, ns Namespace, key string, r io.Reader, opts PutOptions) (ObjectMeta, error)
	Get(ctx context.Context, ns Namespace, key string) (io.ReadCloser, ObjectMeta, error)
	Stat(ctx context.Context, ns Namespace, key string) (ObjectMeta, error)
	Delete(ctx context.Context, ns Namespace, key string) error
	PruneExpired(ctx context.Context, now time.Time) (int64, error)
}

func validateTarget(ns Namespace, key string) error {
	if ns != NamespaceUploads && ns != NamespaceExports {
		return fmt.Errorf("%w: unknown namespace %q", ErrInvalidKey, ns)
	}
	if key == "" || len(key) > maxKeyLength {
		return ErrInvalidKey
	}
	if strings.ContainsRune(key, 0) || strings.ContainsRune(key, '\\') {
		return ErrInvalidKey
	}
	if strings.HasPrefix(key, "/") || strings.HasSuffix(key, "/") || filepath.IsAbs(key) {
		return ErrInvalidKey
	}

	segments := strings.Split(key, "/")
	if segments[0] == metaDirName {
		return ErrInvalidKey
	}
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, tmpPrefix) {
			return ErrInvalidKey
		}
	}
	return nil
}

func cloneTimeUTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}
