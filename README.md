# Signal Book

> [!WARNING]
> Signal Book is in early development and is not ready for normal use yet. Things will change and break as work continues. If you want to follow along, please star or watch this repository for updates.

Signal Book is a multi-user amateur radio QSO logging application written in Go with a Svelte 5 web interface.

One binary runs in two roles:

- `serve` (frontend): serves the web UI and `/api` for logging QSOs, managing logbooks and station locations, viewing maps and awards, and monitoring background tasks.
- `worker`: runs scheduled reference data updates, ADIF imports and exports, and logbook service syncs in the background.

It supports PostgreSQL, MySQL 8+, and MariaDB 10.6+. Redis or Valkey is optional; when configured, queues, sessions, and leases move from the database to Redis so multiple replicas share state.

## Running

### Container image

Images are published to GitHub Container Registry for `linux/amd64` and `linux/arm64`:

- `ghcr.io/user00265/signalbook:latest` for tagged releases
- `ghcr.io/user00265/signalbook:next` for `master` builds

The image entrypoint is `/app/signalbook` with default command `serve`. Override the command to run `worker` or any CLI subcommand (`migrate`, `user`, `keyring`, `import`, `version`).

Generate a 32-byte encryption key before starting:

```sh
openssl rand -hex 32
```

Run database migrations once before starting the app (and after upgrades):

```sh
docker compose run --rm frontend migrate up
```

On first start with an empty database, open the web UI to complete the initial admin setup, or create an admin from the CLI:

```sh
docker compose run --rm frontend user create --admin
```

### Demo mode

To try the UI with in-memory sample data and no database or encryption key:

```sh
signalbook serve --demo
```

This listens on `127.0.0.1:8080` with login `demo` / `demo`. Use `--demo-any` to bind all interfaces.

## Docker Compose examples

### App only (frontend + worker)

Use this when you already run a database (and optionally Redis or Valkey) elsewhere.

```yaml
services:
  frontend:
    image: ghcr.io/user00265/signalbook:latest
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      SIGNALBOOK_SERVER_BASE_URL: https://log.example.com
      SIGNALBOOK_DATABASE_DRIVER: mysql
      SIGNALBOOK_DATABASE_DSN: signalbook:change-me@tcp(db.internal:3306)/signalbook?parseTime=true&loc=UTC
      SIGNALBOOK_ENCRYPTION_KEY: replace-with-64-hex-chars
      # Optional:
      # SIGNALBOOK_REDIS_ADDR: redis.internal:6379
      # SIGNALBOOK_PROXY_TRUSTED_PROXIES: 127.0.0.1,10.0.0.0/8
    volumes:
      - signalbook_data:/data

  worker:
    image: ghcr.io/user00265/signalbook:latest
    command: ["worker"]
    restart: unless-stopped
    environment:
      SIGNALBOOK_DATABASE_DRIVER: mysql
      SIGNALBOOK_DATABASE_DSN: signalbook:change-me@tcp(db.internal:3306)/signalbook?parseTime=true&loc=UTC
      SIGNALBOOK_ENCRYPTION_KEY: replace-with-64-hex-chars
      # Optional:
      # SIGNALBOOK_REDIS_ADDR: redis.internal:6379
    volumes:
      - signalbook_data:/data

volumes:
  signalbook_data:
```

### Full stack (frontend + worker + MySQL + Redis)

MySQL 8 is active below. To use PostgreSQL instead, comment out the `mysql` service, uncomment `postgres`, and switch `SIGNALBOOK_DATABASE_DRIVER` and `SIGNALBOOK_DATABASE_DSN`.

```yaml
x-app-env: &app-env
  SIGNALBOOK_DATABASE_DRIVER: mysql
  SIGNALBOOK_DATABASE_DSN: signalbook:change-me@tcp(mysql:3306)/signalbook?parseTime=true&loc=UTC
  # PostgreSQL alternative:
  # SIGNALBOOK_DATABASE_DRIVER: postgres
  # SIGNALBOOK_DATABASE_DSN: postgres://signalbook:change-me@postgres:5432/signalbook?sslmode=disable
  SIGNALBOOK_REDIS_ADDR: redis:6379
  SIGNALBOOK_ENCRYPTION_KEY: replace-with-64-hex-chars

services:
  frontend:
    image: ghcr.io/user00265/signalbook:latest
    restart: unless-stopped
    depends_on:
      mysql:
        condition: service_healthy
      # postgres:
      #   condition: service_healthy
      redis:
        condition: service_healthy
    ports:
      - "8080:8080"
    environment:
      <<: *app-env
      SIGNALBOOK_SERVER_BASE_URL: http://localhost:8080
    volumes:
      - signalbook_data:/data

  worker:
    image: ghcr.io/user00265/signalbook:latest
    command: ["worker"]
    restart: unless-stopped
    depends_on:
      mysql:
        condition: service_healthy
      # postgres:
      #   condition: service_healthy
      redis:
        condition: service_healthy
    environment:
      <<: *app-env
    volumes:
      - signalbook_data:/data

  mysql:
    image: mysql:8.4
    restart: unless-stopped
    environment:
      MYSQL_DATABASE: signalbook
      MYSQL_USER: signalbook
      MYSQL_PASSWORD: change-me
      MYSQL_ROOT_PASSWORD: change-me-root
    healthcheck:
      test: ["CMD", "mysqladmin", "ping", "-h", "localhost"]
      interval: 5s
      timeout: 5s
      retries: 10
    volumes:
      - mysql_data:/var/lib/mysql

  # postgres:
  #   image: postgres:17-alpine
  #   restart: unless-stopped
  #   environment:
  #     POSTGRES_DB: signalbook
  #     POSTGRES_USER: signalbook
  #     POSTGRES_PASSWORD: change-me
  #   healthcheck:
  #     test: ["CMD-SHELL", "pg_isready -U signalbook -d signalbook"]
  #     interval: 5s
  #     timeout: 5s
  #     retries: 10
  #   volumes:
  #     - postgres_data:/var/lib/postgresql/data

  redis:
    image: valkey/valkey:8-alpine
    restart: unless-stopped
    healthcheck:
      test: ["CMD", "valkey-cli", "ping"]
      interval: 5s
      timeout: 5s
      retries: 10

volumes:
  signalbook_data:
  mysql_data:
  # postgres_data:
```

## Configuration and environment variables

Signal Book reads an optional YAML config file from `<UserConfigDir>/signalbook/config.yaml` (or the path passed to `-config`). Any `SIGNALBOOK_*` environment variable overrides the corresponding value from the file.

### Server

| Variable | Default | Description |
|---|---|---|
| `SIGNALBOOK_SERVER_LISTEN_ADDR` | *(empty)* | Comma-separated IPv4 and/or IPv6 addresses to bind (no port). Leave empty to bind dual-stack IPv4 and IPv6 on all interfaces. |
| `SIGNALBOOK_SERVER_LISTEN_PORT` | `8080` | TCP port to listen on (`1` to `65535`). |
| `SIGNALBOOK_SERVER_BASE_URL` | *(empty)* | Public base URL (for example `https://log.example.com`). Required when OIDC is enabled. |
| `SIGNALBOOK_SERVER_READ_TIMEOUT` | `15s` | HTTP read timeout (Go duration). |
| `SIGNALBOOK_SERVER_WRITE_TIMEOUT` | `30s` | HTTP write timeout (Go duration). |
| `SIGNALBOOK_SERVER_IDLE_TIMEOUT` | `60s` | HTTP keep-alive idle timeout (Go duration). |
| `SIGNALBOOK_SERVER_SHUTDOWN_TIMEOUT` | `15s` | Graceful shutdown wait timeout (Go duration). |

### Database

| Variable | Default | Description |
|---|---|---|
| `SIGNALBOOK_DATABASE_DRIVER` | `postgres` | SQL driver: `postgres`, `mysql`, or `mariadb`. |
| `SIGNALBOOK_DATABASE_DSN` | *(empty)* | Database connection string. |
| `SIGNALBOOK_DATABASE_MAX_OPEN_CONNS` | `25` | Maximum open connections in the pool. |
| `SIGNALBOOK_DATABASE_MAX_IDLE_CONNS` | `5` | Maximum idle connections in the pool. |
| `SIGNALBOOK_DATABASE_CONN_MAX_LIFETIME` | `30m` | Maximum lifetime of a pooled connection (Go duration). |

### Redis / Valkey

| Variable | Default | Description |
|---|---|---|
| `SIGNALBOOK_REDIS_ADDR` | *(empty)* | `host:port` address. Leave empty to use database-backed queues, sessions, and leases. |
| `SIGNALBOOK_REDIS_USERNAME` | *(empty)* | Optional ACL username for Redis 6+ or Valkey. |
| `SIGNALBOOK_REDIS_PASSWORD` | *(empty)* | Optional auth password. |
| `SIGNALBOOK_REDIS_DB` | `0` | Redis database index. |
| `SIGNALBOOK_REDIS_TLS` | `false` | Enable TLS for the Redis connection. |
| `SIGNALBOOK_REDIS_KEY_PREFIX` | `signalbook` | Prefix applied to all Redis keys. |

### Encryption at rest

| Variable | Default | Description |
|---|---|---|
| `SIGNALBOOK_ENCRYPTION_ENABLED` | `true` | Enable envelope encryption for stored credentials, certificates, and user emails. |
| `SIGNALBOOK_ENCRYPTION_KEY_FILE` | *(empty)* | Path to a file containing the 32-byte KEK (raw bytes, 64-char hex, or base64). Checked first when encryption is enabled. |
| `SIGNALBOOK_ENCRYPTION_KEY` | *(empty)* | 32-byte KEK as 64-char hex or base64. Used only when `SIGNALBOOK_ENCRYPTION_KEY_FILE` is empty or unset. Startup aborts if encryption is enabled and both are missing. |

### Storage

| Variable | Default | Description |
|---|---|---|
| `SIGNALBOOK_STORAGE_BACKEND` | `fs` | Blob storage backend for uploads and exports: `fs`, `db`, or `s3`. |
| `SIGNALBOOK_STORAGE_UPLOADS_DIR` | `/data/uploads` | Directory for uploaded files when `fs` is selected. |
| `SIGNALBOOK_STORAGE_EXPORTS_DIR` | `/data/exports` | Directory for generated exports when `fs` is selected. |
| `SIGNALBOOK_STORAGE_S3_ENDPOINT` | *(empty)* | Custom S3 endpoint URL (for Garage, Backblaze B2, MinIO, etc.). |
| `SIGNALBOOK_STORAGE_S3_REGION` | `us-east-1` | S3 region name. |
| `SIGNALBOOK_STORAGE_S3_BUCKET` | *(empty)* | S3 bucket name (required when backend is `s3`). |
| `SIGNALBOOK_STORAGE_S3_ACCESS_KEY_ID` | *(empty)* | S3 access key ID (required when backend is `s3`). |
| `SIGNALBOOK_STORAGE_S3_SECRET_ACCESS_KEY` | *(empty)* | S3 secret access key (required when backend is `s3`). |
| `SIGNALBOOK_STORAGE_S3_PREFIX` | *(empty)* | Optional key prefix inside the bucket. |
| `SIGNALBOOK_STORAGE_S3_FORCE_PATH_STYLE` | `false` | Use path-style S3 URLs instead of virtual-hosted bucket URLs. |

### OIDC

Register `<SIGNALBOOK_SERVER_BASE_URL>/api/auth/callback` as the redirect URI at your identity provider.

| Variable | Default | Description |
|---|---|---|
| `SIGNALBOOK_OIDC_ENABLED` | `false` | Enable OpenID Connect login. |
| `SIGNALBOOK_OIDC_ISSUER_URL` | *(empty)* | OIDC issuer URL used for discovery. |
| `SIGNALBOOK_OIDC_CLIENT_ID` | *(empty)* | OIDC client ID. |
| `SIGNALBOOK_OIDC_CLIENT_SECRET` | *(empty)* | OIDC client secret. |
| `SIGNALBOOK_OIDC_SCOPES` | `openid,profile,email` | Comma-separated OIDC scopes. |
| `SIGNALBOOK_OIDC_DISPLAY_NAME` | `Single sign-on` | Label shown on the OIDC login button. |
| `SIGNALBOOK_OIDC_AUTO_PROVISION` | `false` | Create a local user automatically on first OIDC login. |
| `SIGNALBOOK_OIDC_ADMIN_GROUP` | *(empty)* | Optional OIDC group name that grants administrator access. Signal Book checks group membership via the OIDC UserInfo or Introspection endpoint on login and token refresh; include `groups` in `SIGNALBOOK_OIDC_SCOPES` if your provider requires it. |
| `SIGNALBOOK_OIDC_GROUPS_CLAIM` | `groups` | Claim name read from the OIDC UserInfo or Introspection response when checking `SIGNALBOOK_OIDC_ADMIN_GROUP`. |

### Reverse proxy, worker, logging, and API keys

| Variable | Default | Description |
|---|---|---|
| `SIGNALBOOK_PROXY_TRUSTED_PROXIES` | *(empty)* | Comma-separated trusted proxy IPs or CIDRs (alias: `SIGNALBOOK_TRUSTED_PROXIES`). Empty fails closed and ignores `X-Forwarded-*` headers. |
| `SIGNALBOOK_WORKER_CONCURRENCY` | `4` | Maximum concurrent background jobs per worker instance. |
| `SIGNALBOOK_WORKER_POLL_INTERVAL` | `2s` | Poll interval for the database-backed job queue. |
| `SIGNALBOOK_WORKER_HEARTBEAT_INTERVAL` | `15s` | How often instances refresh their heartbeat. |
| `SIGNALBOOK_WORKER_HEARTBEAT_TTL` | `45s` | How long an instance stays marked alive without a heartbeat. |
| `SIGNALBOOK_LOG_LEVEL` | `info` | Log level: `debug`, `info`, `warn`, or `error`. |
| `SIGNALBOOK_LOG_FORMAT` | `json` | Log format: `json` or `text`. |
| `SIGNALBOOK_CLUBLOG_API_KEY` | *(build-time default)* | Runtime override for the ClubLog application API key. |

## License

MIT. See [LICENSE](LICENSE).
