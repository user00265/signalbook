// Package web provides the HTTP frontend router, reverse-proxy guard, and API middleware.
package web

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// UntrustedProxyHeader is set on responses when forwarded headers arrive from an untrusted peer.
const UntrustedProxyHeader = "X-SignalBook-Untrusted-Proxy"

const (
	untrustedWarnInterval = 60 * time.Second
	maxWarnedPeers        = 1024
)

type proxyContextKey int

const (
	clientIPKey proxyContextKey = iota
	peerIPKey
	clientProtoKey
	untrustedProxyWarningKey
)

// ProxyGuard resolves client IP addresses and scheme safely behind configured reverse proxies.
// An empty trusted list fails closed: forwarded headers are ignored and r.RemoteAddr is used.
type ProxyGuard struct {
	trusted         []netip.Prefix
	trustedRaw      []string
	logger          *slog.Logger
	untrustedSeen   atomic.Bool
	warnMu          sync.Mutex
	warnedPeers     map[string]time.Time
	lastWarnCleanup time.Time
}

// NewProxyGuard parses single IP addresses and CIDR ranges into a reverse-proxy guard.
func NewProxyGuard(trustedProxies []string, logger *slog.Logger) (*ProxyGuard, error) {
	if logger == nil {
		logger = slog.Default()
	}

	prefixes := make([]netip.Prefix, 0, len(trustedProxies))
	trustedRaw := make([]string, 0, len(trustedProxies))
	for _, raw := range trustedProxies {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			prefix, err := netip.ParsePrefix(entry)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", entry, err)
			}
			addr := prefix.Addr().Unmap()
			bits := prefix.Bits()
			if prefix.Addr().Is4In6() && bits >= 96 {
				bits -= 96
			}
			masked := netip.PrefixFrom(addr, bits).Masked()
			prefixes = append(prefixes, masked)
			trustedRaw = append(trustedRaw, masked.String())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy IP %q: %w", entry, err)
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
		trustedRaw = append(trustedRaw, addr.String())
	}

	g := &ProxyGuard{
		trusted:         prefixes,
		trustedRaw:      trustedRaw,
		logger:          logger,
		warnedPeers:     make(map[string]time.Time),
		lastWarnCleanup: time.Now().UTC(),
	}
	g.logger.InfoContext(
		context.Background(),
		"reverse proxy guard configured",
		"trusted_proxies", g.trustedRaw,
		"count", len(g.trusted),
	)
	return g, nil
}

// Middleware resolves the client IP and scheme and flags untrusted reverse-proxy headers.
func (g *ProxyGuard) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peerAddr, peerOK := parseRemoteAddr(r.RemoteAddr)
		peerIPStr := strings.TrimSpace(r.RemoteAddr)
		if peerOK {
			peerIPStr = peerAddr.String()
		}
		clientIP := peerIPStr
		clientProto := ""

		xffValues := r.Header.Values("X-Forwarded-For")
		forwardedValues := r.Header.Values("Forwarded")
		realIPValues := r.Header.Values("X-Real-IP")
		xfpValues := r.Header.Values("X-Forwarded-Proto")
		xfhValues := r.Header.Values("X-Forwarded-Host")

		hasXFF := hasNonEmptyHeader(xffValues)
		hasForwarded := hasNonEmptyHeader(forwardedValues)
		hasRealIP := hasNonEmptyHeader(realIPValues)
		hasXFP := hasNonEmptyHeader(xfpValues)
		hasXFH := hasNonEmptyHeader(xfhValues)

		warning := false

		if peerOK && g.isTrusted(peerAddr) {
			var forwardedElems []forwardedElement
			if !hasXFF && hasForwarded {
				forwardedElems = parseForwardedElements(forwardedValues)
			}

			if resolved, ok := g.resolveClientIP(hasXFF, xffValues, hasForwarded, forwardedElems, realIPValues); ok {
				clientIP = resolved.String()
			}

			if hasXFP {
				clientProto = resolveProtoFromXFP(xfpValues)
			} else if hasForwarded {
				if forwardedElems == nil {
					forwardedElems = parseForwardedElements(forwardedValues)
				}
				clientProto = resolveProtoFromForwarded(forwardedElems)
			}
		} else if hasXFF || hasForwarded || hasRealIP || hasXFP || hasXFH {
			warning = true
			g.untrustedSeen.Store(true)
			w.Header().Set(UntrustedProxyHeader, "1")
			if g.shouldWarnPeer(peerIPStr) {
				g.logger.WarnContext(
					r.Context(),
					"untrusted reverse proxy header received",
					"peer_ip", peerIPStr,
					"remote_addr", r.RemoteAddr,
					"method", r.Method,
					"path", r.URL.Path,
					"x_forwarded_for", strings.Join(xffValues, ", "),
					"forwarded", strings.Join(forwardedValues, ", "),
					"x_real_ip", strings.Join(realIPValues, ", "),
					"x_forwarded_proto", strings.Join(xfpValues, ", "),
					"x_forwarded_host", strings.Join(xfhValues, ", "),
					"trusted_proxies", g.trustedRaw,
				)
			}
		}

		ctx := context.WithValue(r.Context(), clientIPKey, clientIP)
		ctx = context.WithValue(ctx, peerIPKey, peerIPStr)
		if clientProto != "" {
			ctx = context.WithValue(ctx, clientProtoKey, clientProto)
		}
		if warning {
			ctx = context.WithValue(ctx, untrustedProxyWarningKey, true)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// UntrustedProxySeen reports whether any request arrived with forwarded headers from an untrusted peer.
func (g *ProxyGuard) UntrustedProxySeen() bool {
	return g.untrustedSeen.Load()
}

// ClientIP returns the resolved client IP stored by ProxyGuard, or an empty string if absent.
func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey).(string)
	return ip
}

// PeerIP returns the direct TCP peer IP stored by ProxyGuard, or an empty string if absent.
func PeerIP(ctx context.Context) string {
	ip, _ := ctx.Value(peerIPKey).(string)
	return ip
}

// ClientProto returns the trusted client scheme ("http" or "https") resolved by ProxyGuard, or empty if absent.
func ClientProto(ctx context.Context) string {
	proto, _ := ctx.Value(clientProtoKey).(string)
	return proto
}

// UntrustedProxyWarning reports whether the current request carried forwarded headers from an untrusted peer.
func UntrustedProxyWarning(ctx context.Context) bool {
	warn, _ := ctx.Value(untrustedProxyWarningKey).(bool)
	return warn
}

func (g *ProxyGuard) shouldWarnPeer(peer string) bool {
	now := time.Now().UTC()

	g.warnMu.Lock()
	defer g.warnMu.Unlock()

	if last, ok := g.warnedPeers[peer]; ok && now.Sub(last) < untrustedWarnInterval {
		return false
	}

	if now.Sub(g.lastWarnCleanup) >= untrustedWarnInterval || len(g.warnedPeers) >= maxWarnedPeers {
		for k, seen := range g.warnedPeers {
			if now.Sub(seen) >= untrustedWarnInterval {
				delete(g.warnedPeers, k)
			}
		}
		g.lastWarnCleanup = now
	}

	if _, exists := g.warnedPeers[peer]; !exists && len(g.warnedPeers) >= maxWarnedPeers {
		return false
	}

	g.warnedPeers[peer] = now
	return true
}

func (g *ProxyGuard) isTrusted(addr netip.Addr) bool {
	addr = addr.Unmap()
	for _, prefix := range g.trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// resolveClientIP resolves the client address from trusted proxy headers in strict precedence order:
// 1. X-Forwarded-For (when present; never falls back to Forwarded or X-Real-IP).
// 2. RFC 7239 Forwarded (only when X-Forwarded-For is absent).
// 3. Last non-empty X-Real-IP (only when both X-Forwarded-For and Forwarded are absent).
func (g *ProxyGuard) resolveClientIP(
	hasXFF bool,
	xffValues []string,
	hasForwarded bool,
	forwardedElems []forwardedElement,
	realIPValues []string,
) (netip.Addr, bool) {
	if hasXFF {
		var tokens []string
		for _, header := range xffValues {
			for part := range strings.SplitSeq(header, ",") {
				tokens = append(tokens, part)
			}
		}
		return g.walkTokensRightToLeft(tokens)
	}

	if hasForwarded {
		tokens := make([]string, len(forwardedElems))
		for i, elem := range forwardedElems {
			tokens[i] = elem.forVal
		}
		return g.walkTokensRightToLeft(tokens)
	}

	for i := len(realIPValues) - 1; i >= 0; i-- {
		if strings.TrimSpace(realIPValues[i]) == "" {
			continue
		}
		return parseIPToken(realIPValues[i])
	}
	return netip.Addr{}, false
}

// walkTokensRightToLeft walks forwarded hop tokens from right to left, stopping immediately on the
// first invalid or empty token so client-controlled entries to its left are never trusted.
func (g *ProxyGuard) walkTokensRightToLeft(tokens []string) (netip.Addr, bool) {
	var lastValid netip.Addr
	hasValid := false
	for i := len(tokens) - 1; i >= 0; i-- {
		addr, ok := parseIPToken(tokens[i])
		if !ok {
			if hasValid {
				return lastValid, true
			}
			return netip.Addr{}, false
		}
		if !g.isTrusted(addr) {
			return addr, true
		}
		lastValid = addr
		hasValid = true
	}
	if hasValid {
		return lastValid, true
	}
	return netip.Addr{}, false
}

type forwardedElement struct {
	forVal string
	proto  string
}

func parseForwardedElements(headers []string) []forwardedElement {
	var elems []forwardedElement
	for _, header := range headers {
		rawElems, ok := splitHeaderQuoted(header, ',')
		if !ok {
			elems = append(elems, forwardedElement{})
			continue
		}
		for _, rawElem := range rawElems {
			pairs, ok := splitHeaderQuoted(rawElem, ';')
			if !ok {
				elems = append(elems, forwardedElement{})
				continue
			}
			var fe forwardedElement
			for _, pair := range pairs {
				k, v, hasEq := strings.Cut(pair, "=")
				if !hasEq {
					continue
				}
				key := strings.ToLower(strings.TrimSpace(k))
				val, valid := unquoteHTTPValue(strings.TrimSpace(v))
				if !valid {
					fe = forwardedElement{}
					break
				}
				switch key {
				case "for":
					fe.forVal = val
				case "proto":
					fe.proto = val
				}
			}
			elems = append(elems, fe)
		}
	}
	return elems
}

func splitHeaderQuoted(s string, sep byte) ([]string, bool) {
	var parts []string
	start := 0
	inQuotes := false
	escaped := false

	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			escaped = false
			continue
		}
		if inQuotes {
			switch c {
			case '\\':
				escaped = true
			case '"':
				inQuotes = false
			}
			continue
		}
		switch c {
		case '"':
			inQuotes = true
		case sep:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts, !inQuotes && !escaped
}

func unquoteHTTPValue(s string) (string, bool) {
	if s == "" {
		return "", true
	}
	if s[0] != '"' {
		return s, true
	}
	if len(s) < 2 || s[len(s)-1] != '"' {
		return "", false
	}

	var b strings.Builder
	b.Grow(len(s) - 2)
	escaped := false
	for i := 1; i < len(s)-1; i++ {
		c := s[i]
		if escaped {
			b.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' {
			escaped = true
			continue
		}
		if c == '"' {
			return "", false
		}
		b.WriteByte(c)
	}
	if escaped {
		return "", false
	}
	return b.String(), true
}

func resolveProtoFromXFP(values []string) string {
	proto := ""
	for _, header := range values {
		for part := range strings.SplitSeq(header, ",") {
			if p := normalizeProto(part); p != "" {
				proto = p
			}
		}
	}
	return proto
}

func resolveProtoFromForwarded(elems []forwardedElement) string {
	proto := ""
	for _, elem := range elems {
		if p := normalizeProto(elem.proto); p != "" {
			proto = p
		}
	}
	return proto
}

func normalizeProto(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "http":
		return "http"
	case "https":
		return "https"
	default:
		return ""
	}
}

func parseRemoteAddr(remoteAddr string) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err == nil {
		return parseIPToken(host)
	}
	return parseIPToken(remoteAddr)
}

func parseIPToken(raw string) (netip.Addr, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, false
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		addr, err := netip.ParseAddr(s[1 : len(s)-1])
		if err != nil {
			return netip.Addr{}, false
		}
		return addr.Unmap(), true
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		return addr.Unmap(), true
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		if addr, err := netip.ParseAddr(host); err == nil {
			return addr.Unmap(), true
		}
	}
	return netip.Addr{}, false
}

func hasNonEmptyHeader(values []string) bool {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}
