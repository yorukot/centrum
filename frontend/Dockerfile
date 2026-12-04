# syntax=docker/dockerfile:1

# Centrum web UI image: the SvelteKit adapter-node server that serves the SPA
# shell and static assets. It does not proxy /api; put it and the Go API behind
# one origin (compose.yaml uses Caddy).
#
# Build context: frontend/. The build uses the committed src/lib/api/schema.d.ts;
# openapi.yaml is not needed.

FROM node:26-alpine AS base
# Node 26 no longer ships corepack; install it, then let it provide the pnpm
# version pinned by "packageManager" in package.json.
ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0
RUN npm install -g corepack@0.36.0 && corepack enable pnpm
WORKDIR /app
COPY package.json ./
RUN corepack install

FROM base AS build
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN --mount=type=cache,id=centrum-pnpm-store,target=/pnpm/store \
    pnpm install --frozen-lockfile --store-dir=/pnpm/store
COPY . .
RUN pnpm build

# Runtime dependencies only ("dependencies" in package.json; adapter-node keeps
# them external). Everything currently is a devDependency bundled into build/,
# so this is usually empty.
FROM base AS prod-deps
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN --mount=type=cache,id=centrum-pnpm-store,target=/pnpm/store \
    pnpm install --frozen-lockfile --prod --ignore-scripts --store-dir=/pnpm/store

FROM node:26-alpine
ENV NODE_ENV=production \
    HOST=0.0.0.0 \
    PORT=3000
WORKDIR /app
COPY --from=prod-deps /app/node_modules ./node_modules
COPY --from=build /app/build ./build
COPY package.json ./
USER node
EXPOSE 3000
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:3000/ || exit 1
CMD ["node", "build"]
