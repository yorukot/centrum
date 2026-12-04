# syntax=docker/dockerfile:1

# Centrum API server image.
#
# Build context: backend/. compose.yaml also passes ../integrations as the named
# build context "integrations", so the image always embeds the canonical
# integrations/AGENTS.md.tmpl. A plain `docker build backend` (without
# --build-context integrations=integrations) falls back to the embedded copy
# committed in internal/agent/agentsmd/, which `go generate` keeps in sync.
#
#   docker build --build-context integrations=integrations \
#     --build-arg VERSION=v0.1.0 -t centrum-backend backend

# Default for the "integrations" context: the committed embedded copy.
FROM scratch AS integrations
COPY internal/agent/agentsmd/AGENTS.md.tmpl /AGENTS.md.tmpl

FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY . .
# Same effect as `go generate ./internal/agent/agentsmd`.
COPY --from=integrations /AGENTS.md.tmpl internal/agent/agentsmd/AGENTS.md.tmpl
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
      -ldflags="-s -w -X github.com/yorukot/centrum/backend/internal/config.Version=${VERSION}" \
      -o /out/centrum ./cmd/server

# Alpine rather than distroless: busybox wget gives the container a real
# healthcheck (the server has no healthcheck subcommand) and `sh` for debugging.
# CA certificates (for HTTPS to CTFd) are part of the base image.
FROM alpine:3.25
RUN addgroup -S -g 10001 centrum \
 && adduser -S -D -H -u 10001 -G centrum -h /data centrum \
 && mkdir -p /data \
 && chown centrum:centrum /data
COPY --from=build /out/centrum /usr/local/bin/centrum
ENV CENTRUM_ENV=production \
    CENTRUM_ADDR=:8080 \
    CENTRUM_DATA_DIR=/data
USER centrum:centrum
WORKDIR /data
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/api/v1/health || exit 1
ENTRYPOINT ["/usr/local/bin/centrum"]
