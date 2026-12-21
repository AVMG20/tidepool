# syntax=docker/dockerfile:1

# Frontend: Vite builds the Inertia/Vue assets and the JS client into public/.
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS assets
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY vite.config.ts tsconfig.json ./
COPY packages ./packages
COPY resources ./resources
COPY public ./public
RUN npm run build

# Backend: one Go binary. Turso's engine is an embedded shared library that
# tursogo loads with purego at startup, so CGO stays off but the runtime needs glibc.
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS app
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/app .

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && useradd -r -u 1000 -m -d /home/app app \
    && mkdir -p /data /app/storage/logs /app/storage/framework \
    && chown -R app:app /data /app/storage
WORKDIR /app
COPY --from=app /out/app ./app
COPY --from=assets /src/public ./public

# The control-plane database, every project's Turso file, uploads and the
# image cache all live on the /data volume.
ENV APP_ENV=production \
    APP_DEBUG=false \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=3000 \
    PORT=3000 \
    LOG_CHANNEL=stderr \
    DATABASE_URL=sqlite:///data/tidepool.sqlite \
    TIDEPOOL_DATA_DIR=/data/projects \
    TIDEPOOL_STORAGE_DIR=/data \
    SESSION_DRIVER=database \
    CACHE_STORE=database \
    QUEUE_CONNECTION=sync \
    BROADCAST_CONNECTION=log \
    TRUSTED_PROXIES=* \
    GOMEMLIMIT=768MiB

USER app
EXPOSE 3000

# Migrations run as the deploy's before step (./app migrate --force).
CMD ["./app"]
