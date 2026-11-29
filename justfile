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
        .goreleaser.yaml
        .air.toml
        .pre-commit-config.yaml
        cmd/signalbook/main.go
        documentation/embed.go
        documentation/reverse-proxy.md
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

# Build the signalbook binary for the current host via goreleaser
build:
    goreleaser build --id signalbook --single-target --snapshot --clean -o bin/signalbook

# Run local dev server with live reload
dev:
    air

# Build frontend assets
web:
    pnpm --dir web exec tailwindcss -i src/tailwind.in.css -o src/styles/tailwind.css --minify
    pnpm --dir web build
