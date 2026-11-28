package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/user00265/signalbook/internal/store/model"
)

// RedisStore persists sessions in Redis/Valkey as JSON with per-user index sets.
type RedisStore struct {
	rdb    *redis.Client
	prefix string
}

var _ Store = (*RedisStore)(nil)

// NewRedis returns a Redis-backed session Store using keyPrefix for all keys.
func NewRedis(rdb *redis.Client, keyPrefix string) *RedisStore {
	return &RedisStore{
		rdb:    rdb,
		prefix: strings.TrimSuffix(keyPrefix, ":"),
	}
}

func (s *RedisStore) sessKey(tokenHash string) string {
	if s.prefix == "" {
		return "sess:" + tokenHash
	}
	return s.prefix + ":sess:" + tokenHash
}

func (s *RedisStore) userSetKey(userID string) string {
	if s.prefix == "" {
		return "user_sess:" + userID
	}
	return s.prefix + ":user_sess:" + userID
}

// Create generates a new session token, stores the JSON session with TTL, and indexes it under the user.
func (s *RedisStore) Create(ctx context.Context, opts CreateOptions) (string, model.Session, error) {
	raw, sess, err := newSession(opts)
	if err != nil {
		return "", model.Session{}, err
	}

	data, err := json.Marshal(sess)
	if err != nil {
		return "", model.Session{}, fmt.Errorf("session: marshal: %w", err)
	}

	pipe := s.rdb.TxPipeline()
	pipe.Set(ctx, s.sessKey(sess.TokenHash), data, opts.TTL)
	pipe.SAdd(ctx, s.userSetKey(sess.UserID), sess.TokenHash)
	if _, err := pipe.Exec(ctx); err != nil {
		return "", model.Session{}, fmt.Errorf("session: redis create: %w", err)
	}

	return raw, sess, nil
}

// Get retrieves a non-expired session by its raw token.
func (s *RedisStore) Get(ctx context.Context, token string) (model.Session, error) {
	if token == "" {
		return model.Session{}, ErrNotFound
	}

	data, err := s.rdb.Get(ctx, s.sessKey(HashToken(token))).Bytes()
	if errors.Is(err, redis.Nil) {
		return model.Session{}, ErrNotFound
	}
	if err != nil {
		return model.Session{}, fmt.Errorf("session: redis get: %w", err)
	}

	var sess model.Session
	if err := json.Unmarshal(data, &sess); err != nil {
		return model.Session{}, fmt.Errorf("session: unmarshal: %w", err)
	}
	if !sess.ExpiresAt.After(time.Now().UTC()) {
		return model.Session{}, ErrNotFound
	}

	return sess, nil
}

// Touch extends a live session's TTL and updates its last-seen timestamp.
func (s *RedisStore) Touch(ctx context.Context, token string, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("session: TTL must be positive")
	}
	if token == "" {
		return ErrNotFound
	}

	key := s.sessKey(HashToken(token))
	data, err := s.rdb.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("session: redis get for touch: %w", err)
	}

	var sess model.Session
	if err := json.Unmarshal(data, &sess); err != nil {
		return fmt.Errorf("session: unmarshal: %w", err)
	}

	now := time.Now().UTC()
	if !sess.ExpiresAt.After(now) {
		return ErrNotFound
	}

	sess.LastSeenAt = now
	sess.ExpiresAt = now.Add(ttl)

	updatedData, err := json.Marshal(sess)
	if err != nil {
		return fmt.Errorf("session: marshal: %w", err)
	}

	ok, err := s.rdb.SetXX(ctx, key, updatedData, ttl).Result()
	if err != nil {
		return fmt.Errorf("session: redis touch: %w", err)
	}
	if !ok {
		return ErrNotFound
	}

	return nil
}

// Delete removes a single session and cleans up its entry from the user's session set.
func (s *RedisStore) Delete(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}

	hash := HashToken(token)
	key := s.sessKey(hash)

	data, err := s.rdb.Get(ctx, key).Bytes()
	if err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("session: redis get for delete: %w", err)
	}

	var userID string
	if len(data) > 0 {
		var sess model.Session
		if err := json.Unmarshal(data, &sess); err == nil {
			userID = sess.UserID
		}
	}

	pipe := s.rdb.TxPipeline()
	pipe.Del(ctx, key)
	if userID != "" {
		pipe.SRem(ctx, s.userSetKey(userID), hash)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("session: redis delete: %w", err)
	}

	return nil
}

// DeleteByUser revokes all sessions tracked for a user and removes the user's index set.
func (s *RedisStore) DeleteByUser(ctx context.Context, userID string) error {
	if userID == "" {
		return nil
	}

	setKey := s.userSetKey(userID)
	hashes, err := s.rdb.SMembers(ctx, setKey).Result()
	if err != nil {
		return fmt.Errorf("session: redis list user sessions: %w", err)
	}

	keys := make([]string, 0, len(hashes)+1)
	for _, hash := range hashes {
		keys = append(keys, s.sessKey(hash))
	}
	keys = append(keys, setKey)

	if err := s.rdb.Del(ctx, keys...).Err(); err != nil {
		return fmt.Errorf("session: redis delete by user: %w", err)
	}

	return nil
}
