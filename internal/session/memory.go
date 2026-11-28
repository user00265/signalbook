package session

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/user00265/signalbook/internal/store/model"
)

// MemoryStore is a thread-safe in-memory session Store for demo mode.
type MemoryStore struct {
	mu       sync.RWMutex
	sessions map[string]model.Session
}

var _ Store = (*MemoryStore)(nil)

// NewMemory returns an empty in-memory session Store.
func NewMemory() *MemoryStore {
	return &MemoryStore{
		sessions: make(map[string]model.Session),
	}
}

// Create generates a new session token, stores its hash in memory, and returns the raw token and session record.
func (s *MemoryStore) Create(_ context.Context, opts CreateOptions) (string, model.Session, error) {
	raw, sess, err := newSession(opts)
	if err != nil {
		return "", model.Session{}, err
	}

	s.mu.Lock()
	s.sessions[sess.TokenHash] = sess
	s.mu.Unlock()

	return raw, sess, nil
}

// Get looks up a non-expired session by its raw token.
func (s *MemoryStore) Get(_ context.Context, token string) (model.Session, error) {
	if token == "" {
		return model.Session{}, ErrNotFound
	}

	hash := HashToken(token)
	now := time.Now().UTC()

	s.mu.RLock()
	sess, ok := s.sessions[hash]
	s.mu.RUnlock()
	if !ok {
		return model.Session{}, ErrNotFound
	}
	if !sess.ExpiresAt.After(now) {
		s.mu.Lock()
		if cur, exists := s.sessions[hash]; exists && !cur.ExpiresAt.After(now) {
			delete(s.sessions, hash)
		}
		s.mu.Unlock()
		return model.Session{}, ErrNotFound
	}

	return sess, nil
}

// Touch extends a live session's expiry and updates its last-seen timestamp.
func (s *MemoryStore) Touch(_ context.Context, token string, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("session: TTL must be positive")
	}
	if token == "" {
		return ErrNotFound
	}

	hash := HashToken(token)
	now := time.Now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()

	sess, ok := s.sessions[hash]
	if !ok {
		return ErrNotFound
	}
	if !sess.ExpiresAt.After(now) {
		delete(s.sessions, hash)
		return ErrNotFound
	}

	sess.LastSeenAt = now
	sess.ExpiresAt = now.Add(ttl)
	s.sessions[hash] = sess
	return nil
}

// Delete removes a single session by its raw token.
func (s *MemoryStore) Delete(_ context.Context, token string) error {
	if token == "" {
		return nil
	}

	s.mu.Lock()
	delete(s.sessions, HashToken(token))
	s.mu.Unlock()
	return nil
}

// DeleteByUser revokes all sessions belonging to a user.
func (s *MemoryStore) DeleteByUser(_ context.Context, userID string) error {
	if userID == "" {
		return nil
	}

	s.mu.Lock()
	for hash, sess := range s.sessions {
		if sess.UserID == userID {
			delete(s.sessions, hash)
		}
	}
	s.mu.Unlock()
	return nil
}
