// Package session provides backend-agnostic storage for authenticated sessions.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/user00265/signalbook/internal/id"
	"github.com/user00265/signalbook/internal/store/model"
)

// ErrNotFound is returned when a session does not exist or has expired.
var ErrNotFound = errors.New("session not found")

// CreateOptions configures a newly created session.
type CreateOptions struct {
	UserID    string
	TTL       time.Duration
	UserAgent string
	IPAddress string
}

// Store persists and validates opaque session tokens.
type Store interface {
	Create(ctx context.Context, opts CreateOptions) (token string, sess model.Session, err error)
	Get(ctx context.Context, token string) (model.Session, error)
	Touch(ctx context.Context, token string, ttl time.Duration) error
	Delete(ctx context.Context, token string) error
	DeleteByUser(ctx context.Context, userID string) error
}

// HashToken returns the lowercase hex-encoded SHA-256 digest of a raw session token.
func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// generateToken creates a 256-bit cryptographically random opaque token and its SHA-256 hash.
func generateToken() (raw string, hash string, err error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", "", fmt.Errorf("session: generate token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf[:])
	return raw, HashToken(raw), nil
}

func newSession(opts CreateOptions) (string, model.Session, error) {
	if opts.UserID == "" {
		return "", model.Session{}, errors.New("session: user ID is required")
	}
	if opts.TTL <= 0 {
		return "", model.Session{}, errors.New("session: TTL must be positive")
	}

	sessID, err := id.New()
	if err != nil {
		return "", model.Session{}, fmt.Errorf("session: generate ID: %w", err)
	}

	raw, hash, err := generateToken()
	if err != nil {
		return "", model.Session{}, err
	}

	now := time.Now().UTC()
	sess := model.Session{
		ID:         sessID,
		UserID:     opts.UserID,
		TokenHash:  hash,
		ExpiresAt:  now.Add(opts.TTL),
		CreatedAt:  now,
		LastSeenAt: now,
		UserAgent:  truncateString(opts.UserAgent, 255),
		IPAddress:  truncateString(opts.IPAddress, 64),
	}

	return raw, sess, nil
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}
