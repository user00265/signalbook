// Package crypto provides envelope encryption, KEK providers, blind indexing,
// and a GORM callback plugin for transparent field encryption.
package crypto

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

const keySize = 32

var (
	// ErrMissingKEK indicates that a KEK provider could not find a configured key.
	ErrMissingKEK = errors.New("crypto: KEK not configured")
	// ErrInvalidKEK indicates that a KEK value could not be decoded to a 32-byte key.
	ErrInvalidKEK = errors.New("crypto: invalid KEK")
)

// KEKProvider supplies the 32-byte key-encryption key used to wrap and unwrap DEKs.
type KEKProvider interface {
	Key(ctx context.Context) ([]byte, error)
}

// StaticProvider decodes a 32-byte KEK from an already-loaded hex or base64 string.
type StaticProvider struct {
	raw string
}

// NewStaticProvider returns a KEKProvider backed by an in-memory encoded key string.
func NewStaticProvider(raw string) *StaticProvider {
	return &StaticProvider{raw: raw}
}

// Key decodes the configured hex or base64 key string into 32 bytes.
func (p *StaticProvider) Key(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(p.raw)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: key material is empty", ErrMissingKEK)
	}
	key, err := decodeEncodedKey(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidKEK, err)
	}
	return key, nil
}

// EnvProvider loads a 32-byte KEK from an environment variable.
type EnvProvider struct {
	envVar string
}

// NewEnvProvider returns a KEKProvider that reads the named environment variable.
func NewEnvProvider(envVar string) *EnvProvider {
	return &EnvProvider{envVar: envVar}
}

// Key reads and decodes the KEK from the configured environment variable.
// It accepts a 64-character hex string or standard/raw base64 decoding to 32 bytes.
func (p *EnvProvider) Key(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.envVar == "" {
		return nil, fmt.Errorf("%w: environment variable name is empty", ErrMissingKEK)
	}

	raw := strings.TrimSpace(os.Getenv(p.envVar))
	if raw == "" {
		return nil, fmt.Errorf("%w: environment variable %q is empty", ErrMissingKEK, p.envVar)
	}

	key, err := decodeEncodedKey(raw)
	if err != nil {
		return nil, fmt.Errorf("%w from env %q: %w", ErrInvalidKEK, p.envVar, err)
	}
	return key, nil
}

// FileProvider loads a 32-byte KEK from a file on disk.
type FileProvider struct {
	path string
}

// NewFileProvider returns a KEKProvider that reads the key from path.
func NewFileProvider(path string) *FileProvider {
	return &FileProvider{path: path}
}

// Key reads and decodes the KEK from the configured file path.
// It accepts raw 32-byte binary content, a 64-character hex string, or standard/raw
// base64 decoding to 32 bytes.
func (p *FileProvider) Key(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.path == "" {
		return nil, fmt.Errorf("%w: key file path is empty", ErrMissingKEK)
	}

	data, err := os.ReadFile(p.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: file %q does not exist", ErrMissingKEK, p.path)
		}
		return nil, fmt.Errorf("%w: read file %q: %w", ErrInvalidKEK, p.path, err)
	}

	// Accept an exact 32-byte raw binary file before trimming whitespace,
	// because random bytes may start or end with ASCII whitespace.
	if len(data) == keySize {
		key := make([]byte, keySize)
		copy(key, data)
		return key, nil
	}

	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%w: file %q is empty", ErrMissingKEK, p.path)
	}

	if key, err := decodeEncodedKey(string(trimmed)); err == nil {
		return key, nil
	}

	if len(trimmed) == keySize {
		key := make([]byte, keySize)
		copy(key, trimmed)
		return key, nil
	}

	return nil, fmt.Errorf("%w: file %q must contain 32 raw bytes, 64 hex chars, or 32-byte base64", ErrInvalidKEK, p.path)
}

func decodeEncodedKey(s string) ([]byte, error) {
	if len(s) == keySize*2 {
		if b, err := hex.DecodeString(s); err == nil && len(b) == keySize {
			return b, nil
		}
	}

	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == keySize {
		return b, nil
	}

	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil && len(b) == keySize {
		return b, nil
	}

	return nil, errors.New("expected 64-char hex or base64 decoding to 32 bytes")
}
