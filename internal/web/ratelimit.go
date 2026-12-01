package web

import (
	"log/slog"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const (
	defaultRateLimit = rate.Limit(20)
	defaultRateBurst = 40
	defaultRateTTL   = 5 * time.Minute
)

type rateVisitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimiter enforces a per-IP token bucket with periodic eviction of idle entries.
type RateLimiter struct {
	mu          sync.Mutex
	visitors    map[string]*rateVisitor
	limit       rate.Limit
	burst       int
	ttl         time.Duration
	lastCleanup time.Time
	logger      *slog.Logger
}

// NewRateLimiter constructs a per-IP token-bucket rate limiter.
func NewRateLimiter(limit rate.Limit, burst int, ttl time.Duration, logger *slog.Logger) *RateLimiter {
	if limit <= 0 {
		limit = defaultRateLimit
	}
	if burst <= 0 {
		burst = defaultRateBurst
	}
	if ttl <= 0 {
		ttl = defaultRateTTL
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &RateLimiter{
		visitors:    make(map[string]*rateVisitor),
		limit:       limit,
		burst:       burst,
		ttl:         ttl,
		lastCleanup: time.Now().UTC(),
		logger:      logger,
	}
}

// Middleware rejects requests exceeding the per-IP rate limit with JSON 429 Too Many Requests.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := ClientIP(r.Context())
		if key == "" {
			if addr, ok := parseRemoteAddr(r.RemoteAddr); ok {
				key = addr.String()
			} else {
				key = r.RemoteAddr
			}
		}

		if !rl.allow(key) {
			rl.logger.WarnContext(
				r.Context(),
				"rate limit exceeded",
				"client_ip", key,
				"method", r.Method,
				"path", r.URL.Path,
			)
			w.Header().Set("Retry-After", "1")
			writeError(w, http.StatusTooManyRequests, "rate limit exceeded; retry shortly")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (rl *RateLimiter) allow(key string) bool {
	now := time.Now().UTC()

	rl.mu.Lock()
	defer rl.mu.Unlock()

	if now.Sub(rl.lastCleanup) >= rl.ttl {
		for k, v := range rl.visitors {
			if now.Sub(v.lastSeen) > rl.ttl {
				delete(rl.visitors, k)
			}
		}
		rl.lastCleanup = now
	}

	v, ok := rl.visitors[key]
	if !ok {
		v = &rateVisitor{
			limiter:  rate.NewLimiter(rl.limit, rl.burst),
			lastSeen: now,
		}
		rl.visitors[key] = v
	} else {
		v.lastSeen = now
	}

	return v.limiter.Allow()
}
