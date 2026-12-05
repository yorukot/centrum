# syntax=docker/dockerfile:1

# Centrum: one image with the Go server and the web app it serves, so one
# container is the whole origin (docs/src/content/docs/deployment/overview.md).
#
# Build context: the repository's root. The web app is built with the committed
# frontend/src/lib/api/schema.d.ts, and the server embeds the canonical
# integrations/ templates and helper.
#
#   docker build --build-arg VERSION=v0.1.0 -t centrum .

# The web app: a static build, the same on every platform.
FROM --platform=$BUILDPLATFORM node:26-alpine AS web
# Node 26 no longer ships corepack; install it, then let it provide the pnpm
# version pinned by "packageManager" in package.json.
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN npm install -g corepack@0.36.0 && corepack enable pnpm
WORKDIR /app
COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
RUN corepack install
RUN --mount=type=cache,id=centrum-pnpm-store,target=/pnpm/store \
    pnpm install --frozen-lockfile --store-dir=/pnpm/store
COPY frontend/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY backend/go.mod backend/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY backend/ ./
# Same effect as `go generate ./internal/agent/agentsmd`.
COPY integrations/AGENTS.md.tmpl integrations/SUPERVISOR.md.tmpl integrations/scripts/centrum.sh internal/agent/agentsmd/
COPY --from=web /app/build/ internal/web/dist/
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
VOLUME /data
HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8080/api/v1/health || exit 1
ENTRYPOINT ["/usr/local/bin/centrum"]
