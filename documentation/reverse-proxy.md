# Reverse proxy setup

Signal Book ignores reverse-proxy headers by default and reads client addresses from `r.RemoteAddr`. This prevents callers from spoofing IP addresses or schemes to bypass rate limits, manipulate `Secure` cookies, or forge audit logs.

When any of the five proxy headers (`Forwarded`, `X-Forwarded-For`, `X-Real-IP`, `X-Forwarded-Proto`, or `X-Forwarded-Host`) arrives from a peer not listed in `proxy.trusted_proxies`, Signal Book flags an untrusted proxy warning in the UI, sets the `X-SignalBook-Untrusted-Proxy: 1` response header, and logs a throttled warning (`untrusted reverse proxy header received`) containing the peer address.

## Configuring trusted proxies

List the IP addresses or CIDR ranges of your reverse proxies in `config.yaml`:

```yaml
proxy:
  trusted_proxies:
    - "127.0.0.1"
    - "10.0.0.0/8"
    - "172.16.0.0/12"
```

You can also set `SIGNALBOOK_PROXY_TRUSTED_PROXIES` (or the shorter alias `SIGNALBOOK_TRUSTED_PROXIES`) as a comma-separated list:

```sh
SIGNALBOOK_PROXY_TRUSTED_PROXIES="127.0.0.1,10.0.0.0/8"
# Alias:
SIGNALBOOK_TRUSTED_PROXIES="127.0.0.1,10.0.0.0/8"
```

### Troubleshooting Docker and Traefik

In containerized deployments (Docker, Podman, Traefik, Nginx Proxy Manager), the TCP peer address seen by Signal Book is usually the container bridge IP or subnet rather than `127.0.0.1`. Check the `peer_ip` field in the `untrusted reverse proxy header received` warning log line and add that proxy IP or Docker bridge CIDR (for example, `172.18.0.0/16`) to `trusted_proxies`.

## Header precedence and handling

When a request arrives from a trusted proxy, Signal Book resolves the client IP and scheme in strict precedence order:

1. **Client IP:**
   - `X-Forwarded-For` takes precedence over `Forwarded` (many proxies such as Traefik, Nginx, and ALB append to `X-Forwarded-For` without stripping a client-supplied `Forwarded` header). Signal Book walks entries right-to-left, stops immediately on any invalid or empty token, and returns the rightmost untrusted IP. If `X-Forwarded-For` is present, it never falls back to `Forwarded` or `X-Real-IP`.
   - RFC 7239 `Forwarded` (`for=`) is parsed only when `X-Forwarded-For` is absent, using the same right-to-left stop-on-invalid walk.
   - `X-Real-IP` (last non-empty value) is used only when both `X-Forwarded-For` and `Forwarded` are absent.
2. **Client scheme:** `X-Forwarded-Proto` (or `Forwarded` `proto=` when `X-Forwarded-Proto` is absent) accepts only `http` or `https` and is used to set the `Secure` flag on session and OIDC cookies.
3. **Host header:** `X-Forwarded-Host` is checked for untrusted-proxy detection only; Signal Book never rewrites `r.Host` from it.

Configure your proxy (Caddy, Nginx, Traefik, or HAProxy) to append the peer IP to `X-Forwarded-For` and pass `X-Forwarded-Proto`. Never expose the Signal Book port directly to untrusted networks if `trusted_proxies` includes broad ranges.
