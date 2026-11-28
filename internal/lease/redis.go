package lease

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/user00265/signalbook/internal/store/model"
)

var _ Store = (*RedisStore)(nil)

var (
	luaAcquire = redis.NewScript(`
if redis.call("SET", KEYS[1], ARGV[1], "NX", "PX", ARGV[2]) then
	return 1
end
if redis.call("GET", KEYS[1]) == ARGV[1] then
	redis.call("PEXPIRE", KEYS[1], ARGV[2])
	return 1
end
return 0
`)

	luaRenew = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("PEXPIRE", KEYS[1], ARGV[2])
end
return 0
`)

	luaRelease = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("DEL", KEYS[1])
end
return 0
`)
)

// RedisStore implements Store using Redis or Valkey keys, sets, and atomic Lua scripts.
type RedisStore struct {
	rdb    *redis.Client
	prefix string
}

// NewRedis returns a Redis-backed lease and heartbeat store.
func NewRedis(rdb *redis.Client, keyPrefix string) *RedisStore {
	prefix := strings.TrimRight(keyPrefix, ":")
	if prefix == "" {
		prefix = "signalbook"
	}
	return &RedisStore{
		rdb:    rdb,
		prefix: prefix,
	}
}

func (s *RedisStore) leaseKey(name string) string {
	return s.prefix + ":lease:" + name
}

func (s *RedisStore) hbKey(instanceID string) string {
	return s.prefix + ":hb:" + instanceID
}

func (s *RedisStore) hbIndexKey() string {
	return s.prefix + ":hb:index"
}

func ttlMillis(ttl time.Duration) int64 {
	ms := ttl.Milliseconds()
	if ms <= 0 {
		return 1
	}
	return ms
}

// Acquire claims the named lease for holderID via SET NX PX, or renews it if already held by holderID.
func (s *RedisStore) Acquire(ctx context.Context, name, holderID string, ttl time.Duration) (bool, error) {
	if err := validateLeaseArgs(name, holderID, ttl); err != nil {
		return false, err
	}

	res, err := luaAcquire.Run(ctx, s.rdb, []string{s.leaseKey(name)}, holderID, ttlMillis(ttl)).Int()
	if err != nil {
		return false, fmt.Errorf("acquire redis lease: %w", err)
	}
	return res == 1, nil
}

// Renew extends an active lease held by holderID atomically.
func (s *RedisStore) Renew(ctx context.Context, name, holderID string, ttl time.Duration) (bool, error) {
	if err := validateLeaseArgs(name, holderID, ttl); err != nil {
		return false, err
	}

	res, err := luaRenew.Run(ctx, s.rdb, []string{s.leaseKey(name)}, holderID, ttlMillis(ttl)).Int()
	if err != nil {
		return false, fmt.Errorf("renew redis lease: %w", err)
	}
	return res == 1, nil
}

// Release deletes the named lease if currently held by holderID.
func (s *RedisStore) Release(ctx context.Context, name, holderID string) error {
	if name == "" {
		return errEmptyLeaseName
	}
	if holderID == "" {
		return errEmptyHolderID
	}

	if err := luaRelease.Run(ctx, s.rdb, []string{s.leaseKey(name)}, holderID).Err(); err != nil {
		return fmt.Errorf("release redis lease: %w", err)
	}
	return nil
}

// Heartbeat writes a JSON-encoded heartbeat key with TTL and registers the instance in the index set.
func (s *RedisStore) Heartbeat(ctx context.Context, hb model.InstanceHeartbeat, ttl time.Duration) error {
	if hb.InstanceID == "" {
		return errEmptyInstanceID
	}
	if ttl <= 0 {
		return errNonPositiveTTL
	}

	now := time.Now().UTC()
	hb.LastSeenAt = now
	hb.ExpiresAt = now.Add(ttl)

	payload, err := json.Marshal(hb)
	if err != nil {
		return fmt.Errorf("marshal heartbeat: %w", err)
	}

	pipe := s.rdb.TxPipeline()
	pipe.Set(ctx, s.hbKey(hb.InstanceID), payload, ttl)
	pipe.SAdd(ctx, s.hbIndexKey(), hb.InstanceID)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("store redis heartbeat: %w", err)
	}
	return nil
}

// ListInstances returns active heartbeats from Redis, pruning missing or expired IDs from the index set.
func (s *RedisStore) ListInstances(ctx context.Context) ([]model.InstanceHeartbeat, error) {
	ids, err := s.rdb.SMembers(ctx, s.hbIndexKey()).Result()
	if err != nil {
		return nil, fmt.Errorf("list heartbeat index: %w", err)
	}
	if len(ids) == 0 {
		return []model.InstanceHeartbeat{}, nil
	}

	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = s.hbKey(id)
	}

	vals, err := s.rdb.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, fmt.Errorf("get heartbeat values: %w", err)
	}

	now := time.Now().UTC()
	instances := make([]model.InstanceHeartbeat, 0, len(ids))
	var stale []any

	for i, raw := range vals {
		if raw == nil {
			stale = append(stale, ids[i])
			continue
		}

		var data []byte
		switch v := raw.(type) {
		case string:
			data = []byte(v)
		case []byte:
			data = v
		default:
			stale = append(stale, ids[i])
			continue
		}

		var hb model.InstanceHeartbeat
		if err := json.Unmarshal(data, &hb); err != nil || !hb.ExpiresAt.After(now) {
			stale = append(stale, ids[i])
			continue
		}
		instances = append(instances, hb)
	}

	if len(stale) > 0 {
		if err := s.rdb.SRem(ctx, s.hbIndexKey(), stale...).Err(); err != nil {
			return nil, fmt.Errorf("prune stale heartbeats: %w", err)
		}
	}

	slices.SortFunc(instances, func(a, b model.InstanceHeartbeat) int {
		if c := cmp.Compare(a.Role, b.Role); c != 0 {
			return c
		}
		return cmp.Compare(a.InstanceID, b.InstanceID)
	})

	return instances, nil
}
