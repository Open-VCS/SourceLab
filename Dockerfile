# syntax=docker/dockerfile:1.7
#
# Go-based SourceLab image. Build with:
#   docker build -t sourcelab .
#
# SourceLab ships as one deployable image: the Go application, the compiled
# SvelteKit assets, and the unmodified official Lore CLI plus Lore server
# binaries. The application supervises loreserver as a child process.

# ---- Go backend -----------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS go-build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY config ./config
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETARCH
RUN arch="${TARGETARCH:-$(go env GOARCH)}"; \
    GOOS=linux GOARCH="$arch" \
    go build -trimpath -ldflags='-s -w' -o /out/sourcelab ./cmd/sourcelab && \
    GOOS=linux GOARCH="$arch" \
    go build -trimpath -ldflags='-s -w' -o /out/sourcelabctl ./cmd/sourcelabctl

# ---- Svelte static frontend ----------------------------------------------
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web-build
WORKDIR /src/apps/web
COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY apps/web/svelte.config.js apps/web/vite.config.ts apps/web/tsconfig.json ./
COPY apps/web/src ./src
COPY apps/web/static ./static
RUN npm run build

# ---- Official Lore CLI and server ----------------------------------------
# Version pinned in config/lore.version; downloaded from EpicGames/lore and
# verified by the SHA-256 digest of each GitHub release asset for every
# supported target architecture.
FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS lore-bin
ARG TARGETARCH
COPY config/lore.version /tmp/lore.version
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl tar \
    && rm -rf /var/lib/apt/lists/*
RUN set -eux; \
    arch="${TARGETARCH:-$(dpkg --print-architecture)}"; \
    version="$(tr -d '[:space:]' < /tmp/lore.version)"; \
    case "${arch}" in \
        amd64) \
            cli_asset="lore-v${version}-x86_64-unknown-linux-gnu.tar.gz"; \
            cli_digest="5da5feb601b350b22e70cd3a97f5da27f70528817f363d83b2583386b2904d20"; \
            server_asset="loreserver-v${version}-x86_64-unknown-linux-gnu.tar.gz"; \
            server_digest="99e5ea68c9b555ab847d77e678faf3e9b4a57415f33547b3fa87393a0ae525ce"; \
            ;; \
        arm64) \
            cli_asset="lore-v${version}-aarch64-unknown-linux-gnu.tar.gz"; \
            cli_digest="8b5bce73462951e9648fc10f22a2de874ba0ec4cce6ef70d92ca7c9696ac7644"; \
            server_asset="loreserver-v${version}-aarch64-unknown-linux-gnu.tar.gz"; \
            server_digest="d7220026bdc10df26e7bfa4fced60fb566913114b46d4da595d5f4ce6c3aabc4"; \
            ;; \
        *) \
            echo "unsupported architecture '${arch}': supported values are amd64 and arm64" >&2; \
            exit 1; \
            ;; \
    esac; \
    curl -fsSLo /tmp/lore.tar.gz \
        "https://github.com/EpicGames/lore/releases/download/v${version}/${cli_asset}"; \
    echo "${cli_digest}  /tmp/lore.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/lore.tar.gz -C /tmp ./lore; \
    install -D -m 0755 /tmp/lore /out/lore; \
    curl -fsSLo /tmp/loreserver.tar.gz \
        "https://github.com/EpicGames/lore/releases/download/v${version}/${server_asset}"; \
    echo "${server_digest}  /tmp/loreserver.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/loreserver.tar.gz -C /tmp ./loreserver; \
    install -D -m 0755 /tmp/loreserver /out/loreserver

# ---- Runtime --------------------------------------------------------------
FROM ubuntu:24.04
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl libgcc-s1 \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /opt/sourcelab
COPY --from=go-build /out/sourcelab /usr/local/bin/sourcelab
COPY --from=go-build /out/sourcelabctl /usr/local/bin/sourcelabctl
COPY --from=web-build /src/apps/web/build /opt/sourcelab/web
COPY --from=lore-bin /out/lore /usr/local/bin/lore
COPY --from=lore-bin /out/loreserver /usr/local/bin/loreserver

# SQLite, Lore stores, CLI repository data, and generated TLS material live
# under /data so one volume persists them. The container advertises lores:// by
# default, so a persistent CA and leaf are generated under /data/lore/tls and
# reused across restarts. Supply SOURCELAB_LORE_TLS_CERT_FILE and
# SOURCELAB_LORE_TLS_KEY_FILE (mounted into the container) to use an operator
# certificate instead. SourceLab always configures Lore authentication.
# Override the public URLs and port mappings for a different hostname.
ENV SOURCELAB_GO_ADDR=0.0.0.0:8080 \
    SOURCELAB_PUBLIC_URL=http://localhost:8080 \
    SOURCELAB_LORE_PUBLIC_URL=lores://localhost:41337 \
    SOURCELAB_LORE_BIN=/usr/local/bin/lore \
    SOURCELAB_LORE_SERVER_BINARY=/usr/local/bin/loreserver \
    SOURCELAB_DATABASE_URL="sqlite:///data/sourcelab.db?mode=rwc" \
    SOURCELAB_LORE_REPO_ROOT=/data/repos \
    SOURCELAB_LORE_DATA_ROOT=/data/lore \
    SOURCELAB_LORE_SIGNING_KEY_FILE=/data/lore-signing-key.pem \
    SOURCELAB_LORE_BIND_HOST=0.0.0.0 \
    SOURCELAB_LORE_PORT=41337 \
    SOURCELAB_LORE_HEALTH_PORT=41339 \
    SOURCELAB_LORE_TLS_DIR=/data/lore/tls \
    SOURCELAB_LORE_TLS_GENERATE=true \
    SOURCELAB_LORE_TLS_INSECURE=false \
    SOURCELAB_WEB_DIR=/opt/sourcelab/web

RUN mkdir -p /data/repos /data/lore
VOLUME ["/data"]

EXPOSE 8080
# Native Lore clients use 41337 for gRPC (TCP) and QUIC (UDP); publish both.
# 41339 is the unauthenticated Lore health endpoint and should stay on host
# loopback. SourceLab configures the supervised server's authentication
# automatically.
EXPOSE 41337/tcp 41337/udp 41339/tcp
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=5 \
    CMD curl -fsS http://127.0.0.1:8080/health || exit 1
CMD ["sourcelab"]
