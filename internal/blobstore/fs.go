package blobstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	dirPerm    = 0o750
	filePerm   = 0o640
	metaSuffix = ".meta.json"
)

// FSStore implements Store on local or mounted filesystem directories.
type FSStore struct {
	uploadsDir string
	exportsDir string
}

var _ Store = (*FSStore)(nil)

type fsSidecar struct {
	ContentType string     `json:"content_type,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// NewFS creates a filesystem-backed blob store and ensures both namespace directories exist.
func NewFS(uploadsDir, exportsDir string) (*FSStore, error) {
	if strings.TrimSpace(uploadsDir) == "" || strings.TrimSpace(exportsDir) == "" {
		return nil, errors.New("blobstore: uploadsDir and exportsDir are required")
	}

	absUploads, err := filepath.Abs(filepath.Clean(uploadsDir))
	if err != nil {
		return nil, fmt.Errorf("blobstore: resolve uploads dir: %w", err)
	}
	absExports, err := filepath.Abs(filepath.Clean(exportsDir))
	if err != nil {
		return nil, fmt.Errorf("blobstore: resolve exports dir: %w", err)
	}

	if err := os.MkdirAll(absUploads, dirPerm); err != nil {
		return nil, fmt.Errorf("blobstore: create uploads dir: %w", err)
	}
	if err := os.MkdirAll(absExports, dirPerm); err != nil {
		return nil, fmt.Errorf("blobstore: create exports dir: %w", err)
	}

	return &FSStore{
		uploadsDir: absUploads,
		exportsDir: absExports,
	}, nil
}

// Put writes an object atomically via a temporary file in the target directory and renames it into place.
func (s *FSStore) Put(ctx context.Context, ns Namespace, key string, r io.Reader, opts PutOptions) (ObjectMeta, error) {
	if err := ctx.Err(); err != nil {
		return ObjectMeta{}, err
	}
	if r == nil {
		return ObjectMeta{}, errors.New("blobstore: nil reader")
	}

	objPath, metaPath, err := s.resolvePaths(ns, key)
	if err != nil {
		return ObjectMeta{}, err
	}

	size, err := writeAtomic(ctx, objPath, r)
	if err != nil {
		return ObjectMeta{}, err
	}

	now := time.Now().UTC()
	expiresAt := cloneTimeUTC(opts.ExpiresAt)

	if opts.ContentType != "" || expiresAt != nil {
		sc := fsSidecar{
			ContentType: opts.ContentType,
			ExpiresAt:   expiresAt,
			CreatedAt:   now,
		}
		payload, err := json.Marshal(sc)
		if err != nil {
			return ObjectMeta{}, fmt.Errorf("blobstore: marshal sidecar: %w", err)
		}
		if _, err := writeAtomic(ctx, metaPath, bytes.NewReader(payload)); err != nil {
			return ObjectMeta{}, fmt.Errorf("blobstore: write sidecar: %w", err)
		}
	} else if err := os.Remove(metaPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ObjectMeta{}, fmt.Errorf("blobstore: remove stale sidecar: %w", err)
	}

	return ObjectMeta{
		Namespace:   ns,
		Key:         key,
		ContentType: opts.ContentType,
		Size:        size,
		ExpiresAt:   cloneTimeUTC(expiresAt),
		CreatedAt:   now,
	}, nil
}

// Get opens an object for reading and returns its metadata.
func (s *FSStore) Get(ctx context.Context, ns Namespace, key string) (io.ReadCloser, ObjectMeta, error) {
	if err := ctx.Err(); err != nil {
		return nil, ObjectMeta{}, err
	}

	objPath, metaPath, err := s.resolvePaths(ns, key)
	if err != nil {
		return nil, ObjectMeta{}, err
	}

	f, err := os.Open(objPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ObjectMeta{}, ErrNotFound
		}
		return nil, ObjectMeta{}, fmt.Errorf("blobstore: open object: %w", err)
	}

	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, ObjectMeta{}, fmt.Errorf("blobstore: stat object: %w", err)
	}
	if info.IsDir() {
		_ = f.Close()
		return nil, ObjectMeta{}, ErrNotFound
	}

	meta, err := buildFSMeta(ns, key, info, metaPath)
	if err != nil {
		_ = f.Close()
		return nil, ObjectMeta{}, err
	}

	return f, meta, nil
}

// Stat returns metadata for an object without opening its payload stream.
func (s *FSStore) Stat(ctx context.Context, ns Namespace, key string) (ObjectMeta, error) {
	if err := ctx.Err(); err != nil {
		return ObjectMeta{}, err
	}

	objPath, metaPath, err := s.resolvePaths(ns, key)
	if err != nil {
		return ObjectMeta{}, err
	}

	info, err := os.Stat(objPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ObjectMeta{}, ErrNotFound
		}
		return ObjectMeta{}, fmt.Errorf("blobstore: stat object: %w", err)
	}
	if info.IsDir() {
		return ObjectMeta{}, ErrNotFound
	}

	return buildFSMeta(ns, key, info, metaPath)
}

// Delete removes an object and any associated sidecar metadata.
func (s *FSStore) Delete(ctx context.Context, ns Namespace, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	objPath, metaPath, err := s.resolvePaths(ns, key)
	if err != nil {
		return err
	}

	objErr := os.Remove(objPath)
	if metaErr := os.Remove(metaPath); metaErr != nil && !errors.Is(metaErr, os.ErrNotExist) {
		return fmt.Errorf("blobstore: remove sidecar: %w", metaErr)
	}

	if objErr != nil {
		if errors.Is(objErr, os.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("blobstore: remove object: %w", objErr)
	}

	return nil
}

// PruneExpired scans sidecar metadata across all namespaces and deletes expired objects.
func (s *FSStore) PruneExpired(ctx context.Context, now time.Time) (int64, error) {
	cutoff := now.UTC()
	var pruned int64

	for _, ns := range []Namespace{NamespaceUploads, NamespaceExports} {
		root := s.namespaceRoot(ns)
		metaRoot := filepath.Join(root, metaDirName)

		if _, err := os.Stat(metaRoot); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return pruned, fmt.Errorf("blobstore: stat meta dir: %w", err)
		}

		err := filepath.WalkDir(metaRoot, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if errors.Is(walkErr, os.ErrNotExist) {
					return nil
				}
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), metaSuffix) {
				return nil
			}

			sc, err := readSidecar(path)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return nil
				}
				return err
			}
			if sc.ExpiresAt == nil || sc.ExpiresAt.After(cutoff) {
				return nil
			}

			relMeta, err := filepath.Rel(metaRoot, path)
			if err != nil {
				return fmt.Errorf("blobstore: resolve sidecar relative path: %w", err)
			}
			key := filepath.ToSlash(strings.TrimSuffix(relMeta, metaSuffix))
			objPath, _, err := s.resolvePaths(ns, key)
			if err != nil {
				return err
			}

			if err := os.Remove(objPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("blobstore: prune object %q: %w", key, err)
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("blobstore: prune sidecar %q: %w", key, err)
			}
			pruned++
			return nil
		})
		if err != nil {
			return pruned, err
		}
	}

	return pruned, nil
}

func (s *FSStore) namespaceRoot(ns Namespace) string {
	if ns == NamespaceExports {
		return s.exportsDir
	}
	return s.uploadsDir
}

func (s *FSStore) resolvePaths(ns Namespace, key string) (string, string, error) {
	if err := validateTarget(ns, key); err != nil {
		return "", "", err
	}

	root := s.namespaceRoot(ns)
	rel := filepath.FromSlash(key)

	objPath := filepath.Clean(filepath.Join(root, rel))
	if !isWithinRoot(root, objPath) {
		return "", "", ErrInvalidKey
	}

	metaRoot := filepath.Join(root, metaDirName)
	metaPath := filepath.Clean(filepath.Join(metaRoot, rel+metaSuffix))
	if !isWithinRoot(metaRoot, metaPath) {
		return "", "", ErrInvalidKey
	}

	return objPath, metaPath, nil
}

func isWithinRoot(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	prefix := root
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	return strings.HasPrefix(target, prefix)
}

func writeAtomic(ctx context.Context, dst string, r io.Reader) (int64, error) {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return 0, fmt.Errorf("blobstore: create parent dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, tmpPrefix+"*")
	if err != nil {
		return 0, fmt.Errorf("blobstore: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	n, err := io.Copy(tmp, r)
	if err != nil {
		_ = tmp.Close()
		return 0, fmt.Errorf("blobstore: write temp file: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = tmp.Close()
		return 0, err
	}
	if err := tmp.Chmod(filePerm); err != nil {
		_ = tmp.Close()
		return 0, fmt.Errorf("blobstore: chmod temp file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return 0, fmt.Errorf("blobstore: sync temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return 0, fmt.Errorf("blobstore: close temp file: %w", err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return 0, fmt.Errorf("blobstore: rename temp file: %w", err)
	}

	cleanup = false
	return n, nil
}

func buildFSMeta(ns Namespace, key string, info fs.FileInfo, metaPath string) (ObjectMeta, error) {
	meta := ObjectMeta{
		Namespace: ns,
		Key:       key,
		Size:      info.Size(),
		CreatedAt: info.ModTime().UTC(),
	}

	sc, err := readSidecar(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return meta, nil
		}
		return ObjectMeta{}, err
	}

	meta.ContentType = sc.ContentType
	meta.ExpiresAt = cloneTimeUTC(sc.ExpiresAt)
	if !sc.CreatedAt.IsZero() {
		meta.CreatedAt = sc.CreatedAt.UTC()
	}
	return meta, nil
}

func readSidecar(path string) (fsSidecar, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return fsSidecar{}, err
	}
	var sc fsSidecar
	if err := json.Unmarshal(data, &sc); err != nil {
		return fsSidecar{}, fmt.Errorf("blobstore: decode sidecar: %w", err)
	}
	return sc, nil
}
