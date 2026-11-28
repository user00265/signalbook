# Reverse proxy setup

Signal Book ignores `X-Forwarded-For` and `X-Real-IP` headers by default and reads client addresses from `r.RemoteAddr`. This prevents callers from spoofing IP addresses to bypass rate limits or forge audit trails.

When `X-Forwarded-For` arrives from an address not listed in `proxy.trusted_proxies`, Signal Book flags an untrusted proxy warning in the UI and sets the `X-SignalBook-Untrusted-Proxy: 1` response header.

## Configuring trusted proxies

List the IP addresses or CIDR ranges of your reverse proxies in `config.yaml`:

```yaml
proxy:
  trusted_proxies:
    - "127.0.0.1"
    - "10.0.0.0/8"
    - "172.16.0.0/12"
```

You can also set `SIGNALBOOK_TRUSTED_PROXIES` as a comma-separated list:

```sh
SIGNALBOOK_TRUSTED_PROXIES="127.0.0.1,10.0.0.0/8"
```

When a request arrives from a trusted proxy, Signal Book resolves the client IP as the rightmost address in `X-Forwarded-For` that is not itself a trusted proxy.

## Proxy headers

Configure your proxy (Caddy, Nginx, Traefik, or HAProxy) to append the peer IP to `X-Forwarded-For` and pass `X-Forwarded-Proto`. Never expose the Signal Book port directly to untrusted networks if `trusted_proxies` includes broad ranges.
