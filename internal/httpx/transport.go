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

type limitEntry struct {
	limiter *rate.Limiter
	sem     chan struct{}
}

type rateLimitTransport struct {
	next       http.RoundTripper
	mu         sync.RWMutex
	hostLimits map[string]*limitEntry
	pathLimits map[string]*limitEntry
}

func buildLimitEntries(limits map[string]HostLimit) map[string]*limitEntry {
	entries := make(map[string]*limitEntry, len(limits))
	for rawKey, lim := range limits {
		key := strings.ToLower(strings.TrimSpace(rawKey))
		if key == "" {
			continue
		}
		var entry limitEntry
		if lim.RequestsPerSecond > 0 {
			burst := lim.Burst
			if burst <= 0 {
				burst = max(1, int(math.Ceil(lim.RequestsPerSecond)))
			}
			entry.limiter = rate.NewLimiter(rate.Limit(lim.RequestsPerSecond), burst)
		}
		if lim.MaxConcurrency > 0 {
			entry.sem = make(chan struct{}, lim.MaxConcurrency)
		}
		if entry.limiter == nil && entry.sem == nil {
			continue
		}
		entries[key] = &entry
	}
	return entries
}

func newRateLimitTransport(next http.RoundTripper, hostLimits, pathLimits map[string]HostLimit) *rateLimitTransport {
	return &rateLimitTransport{
		next:       next,
		hostLimits: buildLimitEntries(hostLimits),
		pathLimits: buildLimitEntries(pathLimits),
	}
}

func acquireSem(ctx context.Context, sem chan struct{}) error {
	if sem == nil {
		return nil
	}
	select {
	case sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type releaseReadCloser struct {
	io.ReadCloser
	once    sync.Once
	release func()
}

func (r *releaseReadCloser) Close() error {
	err := r.ReadCloser.Close()
	r.once.Do(r.release)
	return err
}

func (t *rateLimitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL == nil {
		return t.next.RoundTrip(req)
	}

	host := strings.ToLower(req.URL.Hostname())
	hostPath := strings.ToLower(host + req.URL.Path)

	t.mu.RLock()
	hostEntry := t.hostLimits[host]
	pathEntry := t.pathLimits[hostPath]
	t.mu.RUnlock()

	ctx := req.Context()
	var acquired []chan struct{}
	releaseAll := func() {
		for i := len(acquired) - 1; i >= 0; i-- {
			<-acquired[i]
		}
	}

	if hostEntry != nil && hostEntry.sem != nil {
		if err := acquireSem(ctx, hostEntry.sem); err != nil {
			return nil, err
		}
		acquired = append(acquired, hostEntry.sem)
	}
	if pathEntry != nil && pathEntry.sem != nil {
		if err := acquireSem(ctx, pathEntry.sem); err != nil {
			releaseAll()
			return nil, err
		}
		acquired = append(acquired, pathEntry.sem)
	}

	if hostEntry != nil && hostEntry.limiter != nil {
		if err := hostEntry.limiter.Wait(ctx); err != nil {
			releaseAll()
			return nil, err
		}
	}
	if pathEntry != nil && pathEntry.limiter != nil {
		if err := pathEntry.limiter.Wait(ctx); err != nil {
			releaseAll()
			return nil, err
		}
	}

	resp, err := t.next.RoundTrip(req)
	if err != nil || resp == nil || resp.Body == nil {
		releaseAll()
		return resp, err
	}
	if len(acquired) > 0 {
		resp.Body = &releaseReadCloser{
			ReadCloser: resp.Body,
			release:    releaseAll,
		}
	}
	return resp, nil
}

type noRetryContextKey struct{}

// WithoutRetry returns a derived context that instructs the HTTP client's
// retry transport to bypass automatic retries for requests using it.
func WithoutRetry(ctx context.Context) context.Context {
	return context.WithValue(ctx, noRetryContextKey{}, true)
}

func retryDisabled(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	disabled, _ := ctx.Value(noRetryContextKey{}).(bool)
	return disabled
}

type retryTransport struct {
	next        http.RoundTripper
	maxRetries  int
	baseBackoff time.Duration
	maxBackoff  time.Duration
	logger      *slog.Logger
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.maxRetries <= 0 || retryDisabled(req.Context()) || !canRetryRequest(req) {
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

		delay, ok := t.retryDelay(resp, attempt)
		if !ok {
			return resp, nil
		}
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

func isSafeMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "", http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	default:
		return false
	}
}

func canRetryRequest(req *http.Request) bool {
	if !isSafeMethod(req.Method) {
		return false
	}
	if req.Body == nil || req.Body == http.NoBody {
		return true
	}
	return req.GetBody != nil
}

func shouldRetryStatus(code int) bool {
	return code == http.StatusTooManyRequests || (code >= http.StatusInternalServerError && code <= 599)
}

func (t *retryTransport) retryDelay(resp *http.Response, attempt int) (time.Duration, bool) {
	if ra, ok := ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now()); ok {
		if ra > t.maxBackoff {
			return 0, false
		}
		return ra, true
	}
	return t.backoffDelay(attempt), true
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

// ParseRetryAfter parses an HTTP Retry-After header value (either delta-seconds
// or an HTTP-date) relative to now.
func ParseRetryAfter(val string, now time.Time) (time.Duration, bool) {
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
