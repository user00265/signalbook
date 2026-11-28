# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
ARG REVISION=unknown
ARG BUILD_TIME=unknown
ARG CLUBLOG_API_KEY=""
ARG HAMDASH_API_KEY=""

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath \
    -ldflags "-s -w -buildid=${VERSION} -X github.com/user00265/signalbook/internal/app.Version=${VERSION} -X github.com/user00265/signalbook/internal/app.Revision=${REVISION} -X github.com/user00265/signalbook/internal/app.BuildTime=${BUILD_TIME} -X github.com/user00265/signalbook/internal/buildkeys.ClubLogAPIKey=${CLUBLOG_API_KEY} -X github.com/user00265/signalbook/internal/buildkeys.HamDashAPIKey=${HAMDASH_API_KEY}" \
    -o /out/signalbook ./cmd/signalbook

RUN mkdir -p /data/uploads /data/exports && chown -R 65532:65532 /data

FROM gcr.io/distroless/static-debian12:nonroot AS base

WORKDIR /app

COPY --from=builder /out/signalbook /app/signalbook
COPY --from=builder --chown=65532:65532 /data /data

VOLUME ["/data"]
USER nonroot:nonroot

FROM base AS frontend

EXPOSE 8080
ENTRYPOINT ["/app/signalbook", "serve"]

FROM base AS worker

ENTRYPOINT ["/app/signalbook", "worker"]
