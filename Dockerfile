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
# tursogo looks for its library in $TURSO_GO_CACHE_DIR/turso-go/<start of its
# sha256>, and otherwise extracts the copy embedded in the binary. Shipping it
# as a file keeps that second 20 MB copy out of memory.
RUN lib="$(go list -m -f '{{.Dir}}' github.com/tursodatabase/turso-go-platform-libs)/libs/${TARGETOS}_${TARGETARCH}/libturso_sync_sdk_kit.so" \
    && install -D -m 755 "$lib" "/out/turso/turso-go/$(cut -c1-8 "$lib.sha256")/libturso_sync_sdk_kit.so"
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
COPY --from=app /out/turso /opt/turso
COPY --from=assets /src/public ./public
COPY --chmod=755 docker/entrypoint.sh /usr/local/bin/tidepool-entrypoint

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
    TURSO_GO_CACHE_DIR=/opt/turso \
    GOMEMLIMIT=768MiB

USER app
EXPOSE 3000

# The entrypoint runs migrations before the server starts (set
# TIDEPOOL_MIGRATE=false when a deploy step runs them) and keeps a generated
# APP_KEY in /data when none is given.
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s \
    CMD ["bash", "-c", "exec 3<>/dev/tcp/127.0.0.1/3000 && printf 'GET /up HTTP/1.0\\r\\n\\r\\n' >&3 && grep -q '200' <&3"]
ENTRYPOINT ["tidepool-entrypoint"]
CMD ["./app"]
