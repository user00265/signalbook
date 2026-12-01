package httpx

import (
	"context"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

const maxDrainBytes = 64 << 10

type userAgentTransport struct {
	next      http.RoundTripper
	userAgent string
}

func (t *userAgentTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("User-Agent") == "" {
		req = req.Clone(req.Context())
		req.Header.Set("User-Agent", t.userAgent)
	}
	return t.next.RoundTrip(req)
}

type rateLimitTransport struct {
	next     http.RoundTripper
	mu       sync.RWMutex
	limiters map[string]*rate.Limiter
}

func newRateLimitTransport(next http.RoundTripper, limits map[string]HostLimit) *rateLimitTransport {
	limiters := make(map[string]*rate.Limiter, len(limits))
	for host, lim := range limits {
		key := strings.ToLower(strings.TrimSpace(host))
		if key == "" || lim.RequestsPerSecond <= 0 {
			continue
		}
		burst := lim.Burst
		if burst <= 0 {
			burst = max(1, int(math.Ceil(lim.RequestsPerSecond)))
		}
		limiters[key] = rate.NewLimiter(rate.Limit(lim.RequestsPerSecond), burst)
	}
	return &rateLimitTransport{
		next:     next,
		limiters: limiters,
	}
}

func (t *rateLimitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL != nil {
		host := strings.ToLower(req.URL.Hostname())
		t.mu.RLock()
		limiter := t.limiters[host]
		t.mu.RUnlock()

		if limiter != nil {
			if err := limiter.Wait(req.Context()); err != nil {
				return nil, err
			}
		}
	}
	return t.next.RoundTrip(req)
}

type retryTransport struct {
	next        http.RoundTripper
	maxRetries  int
	baseBackoff time.Duration
	maxBackoff  time.Duration
	logger      *slog.Logger
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.maxRetries <= 0 || !canRetryRequest(req) {
		return t.next.RoundTrip(req)
	}

	ctx := req.Context()
	var host string
	if req.URL != nil {
		host = req.URL.Host
	}

	for attempt := 0; ; attempt++ {
		attemptReq := req
		if attempt > 0 {
			attemptReq = req.Clone(ctx)
			if req.GetBody != nil {
				body, err := req.GetBody()
				if err != nil {
					return nil, err
				}
				attemptReq.Body = body
			}
		}

		resp, err := t.next.RoundTrip(attemptReq)
		if attempt >= t.maxRetries {
			return resp, err
		}

		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			delay := t.backoffDelay(attempt)
			if t.logger != nil {
				t.logger.WarnContext(
					ctx,
					"retrying http request after error",
					"method", req.Method,
					"host", host,
					"attempt", attempt+1,
					"max_retries", t.maxRetries,
					"backoff", delay,
					"error", err,
				)
			}
			if sleepErr := sleepContext(ctx, delay); sleepErr != nil {
				return nil, sleepErr
			}
			continue
		}

		if !shouldRetryStatus(resp.StatusCode) {
			return resp, nil
		}

		delay := t.retryDelay(resp, attempt)
		status := resp.StatusCode
		drainAndClose(resp.Body)

		if t.logger != nil {
			t.logger.WarnContext(
				ctx,
				"retrying http request after status",
				"method", req.Method,
				"host", host,
				"status", status,
				"attempt", attempt+1,
				"max_retries", t.maxRetries,
				"backoff", delay,
			)
		}

		if sleepErr := sleepContext(ctx, delay); sleepErr != nil {
			return nil, sleepErr
		}
	}
}

func canRetryRequest(req *http.Request) bool {
	if req.Body == nil || req.Body == http.NoBody {
		return true
	}
	return req.GetBody != nil
}

func shouldRetryStatus(code int) bool {
	return code == http.StatusTooManyRequests || (code >= http.StatusInternalServerError && code <= 599)
}

func (t *retryTransport) retryDelay(resp *http.Response, attempt int) time.Duration {
	if ra, ok := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()); ok {
		if ra > t.maxBackoff {
			return t.maxBackoff
		}
		return ra
	}
	return t.backoffDelay(attempt)
}

func (t *retryTransport) backoffDelay(attempt int) time.Duration {
	backoff := t.baseBackoff
	for range attempt {
		if backoff >= t.maxBackoff {
			backoff = t.maxBackoff
			break
		}
		if backoff > t.maxBackoff/2 {
			backoff = t.maxBackoff
			break
		}
		backoff *= 2
	}
	// Equal jitter in [backoff/2, backoff].
	half := backoff / 2
	if half <= 0 {
		return backoff
	}
	return half + time.Duration(rand.Int64N(int64(half)+1))
}

func parseRetryAfter(val string, now time.Time) (time.Duration, bool) {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0, false
	}
	if secs, err := strconv.ParseInt(val, 10, 64); err == nil {
		if secs <= 0 {
			return 0, true
		}
		if secs > int64(math.MaxInt64/time.Second) {
			return math.MaxInt64, true
		}
		return time.Duration(secs) * time.Second, true
	}
	if when, err := http.ParseTime(val); err == nil {
		d := when.Sub(now)
		if d <= 0 {
			return 0, true
		}
		return d, true
	}
	return 0, false
}

func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func drainAndClose(body io.ReadCloser) {
	if body == nil {
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrainBytes))
	_ = body.Close()
}

type loggingTransport struct {
	next   http.RoundTripper
	logger *slog.Logger
}

func (t *loggingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := t.next.RoundTrip(req)
	if t.logger == nil {
		return resp, err
	}

	duration := time.Since(start)
	var host, path string
	if req.URL != nil {
		host = req.URL.Host
		path = req.URL.Path
	}

	if err != nil {
		t.logger.WarnContext(
			req.Context(),
			"http request failed",
			"method", req.Method,
			"host", host,
			"path", path,
			"duration", duration,
			"error", err,
		)
		return nil, err
	}

	if resp.StatusCode >= http.StatusBadRequest {
		t.logger.WarnContext(
			req.Context(),
			"http request completed",
			"method", req.Method,
			"host", host,
			"path", path,
			"status", resp.StatusCode,
			"duration", duration,
		)
		return resp, nil
	}

	t.logger.DebugContext(
		req.Context(),
		"http request completed",
		"method", req.Method,
		"host", host,
		"path", path,
		"status", resp.StatusCode,
		"duration", duration,
	)
	return resp, nil
}
