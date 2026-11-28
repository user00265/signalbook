set shell := ["bash", "-euo", "pipefail", "-c"]

default:
    @just --list

# Verify no build-required path is silently ignored by global or repo gitignore rules
doctor:
    #!/usr/bin/env bash
    set -euo pipefail
    paths=(
        go.mod
        go.sum
        justfile
        .golangci.yml
        .air.toml
        .pre-commit-config.yaml
        cmd/signalbook/main.go
        internal/app/app.go
        internal/buildkeys/keys.go
        internal/webui/embed.go
        internal/webui/assets/index.html
        internal/webui/assets/static/app.js
        internal/store/migrate/migrate.go
        web/package.json
        web/src/tailwind.in.css
        web/src/styles/tailwind.css
        local/compose.yaml
    )
    if ignored=$(git check-ignore -- "${paths[@]}" 2>&1); then
        echo "ERROR: build-required paths are ignored by git:" >&2
        git check-ignore -v --stdin <<< "$ignored" >&2
        exit 1
    else
        status=$?
        if [ "$status" -ne 1 ]; then
            echo "$ignored" >&2
            exit "$status"
        fi
    fi
    echo "doctor: all ${#paths[@]} build-required paths are unignored"

# Run Go linters
lint:
    golangci-lint run && staticcheck ./...

# Build the signalbook binary (optionally injecting build-time API keys from env)
build:
    #!/usr/bin/env bash
    set -euo pipefail
    ldflags=()
    if [ -n "${SIGNALBOOK_VERSION:-}" ]; then
        ldflags+=("-X" "github.com/user00265/signalbook/internal/app.Version=${SIGNALBOOK_VERSION}")
    fi
    if [ -n "${CLUBLOG_API_KEY:-}" ]; then
        ldflags+=("-X" "github.com/user00265/signalbook/internal/buildkeys.ClubLogAPIKey=${CLUBLOG_API_KEY}")
    fi
    if [ -n "${HAMDASH_API_KEY:-}" ]; then
        ldflags+=("-X" "github.com/user00265/signalbook/internal/buildkeys.HamDashAPIKey=${HAMDASH_API_KEY}")
    fi
    if [ "${#ldflags[@]}" -gt 0 ]; then
        go build -ldflags "${ldflags[*]}" -o bin/signalbook ./cmd/signalbook
    else
        go build -o bin/signalbook ./cmd/signalbook
    fi

# Run local dev server with live reload
dev:
    air

# Build frontend assets
web:
    tailwindcss -i web/src/tailwind.in.css -o web/src/styles/tailwind.css --minify
    pnpm --dir web build
