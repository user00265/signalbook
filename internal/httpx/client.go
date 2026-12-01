package httpx

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const (
	defaultTimeout     = 30 * time.Second
	defaultUserAgent   = "signalbook/dev"
	defaultMaxRetries  = 3
	defaultBaseBackoff = 500 * time.Millisecond
	defaultMaxBackoff  = 30 * time.Second
)

// HostLimit configures token-bucket rate limiting for a single hostname.
type HostLimit struct {
	RequestsPerSecond float64
	Burst             int
}

// Options configures the shared *http.Client constructed by NewClient.
type Options struct {
	Timeout       time.Duration
	UserAgent     string
	MaxRetries    int
	BaseBackoff   time.Duration
	MaxBackoff    time.Duration
	HostLimits    map[string]HostLimit
	BaseTransport http.RoundTripper
}

// NewClient returns a configured *http.Client whose Transport composes
// user-agent, retry, per-host rate limiting, and structured request logging.
func NewClient(opts Options, logger *slog.Logger) *http.Client {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}

	userAgent := strings.TrimSpace(opts.UserAgent)
	if userAgent == "" {
		userAgent = defaultUserAgent
	}

	maxRetries := opts.MaxRetries
	if maxRetries == 0 {
		maxRetries = defaultMaxRetries
	} else if maxRetries < 0 {
		maxRetries = 0
	}

	baseBackoff := opts.BaseBackoff
	if baseBackoff <= 0 {
		baseBackoff = defaultBaseBackoff
	}

	maxBackoff := opts.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = defaultMaxBackoff
	}
	if maxBackoff < baseBackoff {
		maxBackoff = baseBackoff
	}

	base := opts.BaseTransport
	if base == nil {
		if dt, ok := http.DefaultTransport.(*http.Transport); ok {
			base = dt.Clone()
		} else {
			base = http.DefaultTransport
		}
	}

	// Innermost to outermost:
	// base <- logging <- rate limit <- retry <- user-agent
	rt := base
	rt = &loggingTransport{
		next:   rt,
		logger: logger,
	}
	rt = newRateLimitTransport(rt, opts.HostLimits)
	rt = &retryTransport{
		next:        rt,
		maxRetries:  maxRetries,
		baseBackoff: baseBackoff,
		maxBackoff:  maxBackoff,
		logger:      logger,
	}
	rt = &userAgentTransport{
		next:      rt,
		userAgent: userAgent,
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: rt,
	}
}
