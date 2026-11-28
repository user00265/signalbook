// Package web provides the HTTP frontend router, reverse-proxy guard, and API middleware.
package web

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
)

// UntrustedProxyHeader is set on responses when X-Forwarded-For arrives from an untrusted peer.
const UntrustedProxyHeader = "X-SignalBook-Untrusted-Proxy"

type proxyContextKey int

const (
	clientIPKey proxyContextKey = iota
	untrustedProxyWarningKey
)

// ProxyGuard resolves client IP addresses safely behind configured reverse proxies.
// An empty trusted list fails closed: forwarded headers are ignored and r.RemoteAddr is used.
type ProxyGuard struct {
	trusted       []netip.Prefix
	untrustedSeen atomic.Bool
}

// NewProxyGuard parses single IP addresses and CIDR ranges into a reverse-proxy guard.
func NewProxyGuard(trustedProxies []string) (*ProxyGuard, error) {
	prefixes := make([]netip.Prefix, 0, len(trustedProxies))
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
			prefixes = append(prefixes, netip.PrefixFrom(addr, bits).Masked())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy IP %q: %w", entry, err)
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return &ProxyGuard{trusted: prefixes}, nil
}

// Middleware resolves the client IP and flags untrusted X-Forwarded-For headers.
func (g *ProxyGuard) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peerAddr, peerOK := parseRemoteAddr(r.RemoteAddr)
		clientIP := r.RemoteAddr
		if peerOK {
			clientIP = peerAddr.String()
		}

		xffValues := r.Header.Values("X-Forwarded-For")
		hasXFF := hasNonEmptyHeader(xffValues)
		warning := false

		if peerOK && g.isTrusted(peerAddr) {
			if resolved, ok := g.resolveForwardedIP(xffValues, r.Header.Get("X-Real-IP")); ok {
				clientIP = resolved.String()
			}
		} else if hasXFF {
			warning = true
			g.untrustedSeen.Store(true)
			w.Header().Set(UntrustedProxyHeader, "1")
		}

		ctx := context.WithValue(r.Context(), clientIPKey, clientIP)
		if warning {
			ctx = context.WithValue(ctx, untrustedProxyWarningKey, true)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// UntrustedProxySeen reports whether any request arrived with X-Forwarded-For from an untrusted peer.
func (g *ProxyGuard) UntrustedProxySeen() bool {
	return g.untrustedSeen.Load()
}

// ClientIP returns the resolved client IP stored by ProxyGuard, or an empty string if absent.
func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey).(string)
	return ip
}

// UntrustedProxyWarning reports whether the current request carried X-Forwarded-For from an untrusted peer.
func UntrustedProxyWarning(ctx context.Context) bool {
	warn, _ := ctx.Value(untrustedProxyWarningKey).(bool)
	return warn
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

// resolveForwardedIP walks X-Forwarded-For right-to-left and returns the rightmost untrusted IP.
// If every entry is trusted, it falls back to the leftmost valid entry; if X-Forwarded-For has
// no valid entries, it falls back to X-Real-IP.
func (g *ProxyGuard) resolveForwardedIP(xffValues []string, realIP string) (netip.Addr, bool) {
	var addrs []netip.Addr
	for _, header := range xffValues {
		for part := range strings.SplitSeq(header, ",") {
			if addr, ok := parseIPToken(part); ok {
				addrs = append(addrs, addr)
			}
		}
	}

	if len(addrs) > 0 {
		for i := len(addrs) - 1; i >= 0; i-- {
			if !g.isTrusted(addrs[i]) {
				return addrs[i], true
			}
		}
		return addrs[0], true
	}

	if addr, ok := parseIPToken(realIP); ok {
		return addr, true
	}
	return netip.Addr{}, false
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
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func hasNonEmptyHeader(values []string) bool {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}
