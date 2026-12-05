# syntax=docker/dockerfile:1.7
#
# Go-based SourceLab image. Build with:
#   docker build -f Dockerfile.go -t sourcelab:go .
#
# This file is separate from the Rust Dockerfile on purpose; cutover and
# removal of the existing deployment are owned elsewhere.

# ---- Go backend -----------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS go-build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETARCH=amd64
RUN GOOS=linux GOARCH="${TARGETARCH}" \
    go build -trimpath -ldflags='-s -w' -o /out/sourcelab ./cmd/sourcelab

# ---- Svelte static frontend ----------------------------------------------
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web-build
WORKDIR /src/apps/web
COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY apps/web/svelte.config.js apps/web/vite.config.ts apps/web/tsconfig.json ./
COPY apps/web/src ./src
RUN npm run build

# ---- Official Lore CLI v0.15.0 -------------------------------------------
# Downloaded from EpicGames/lore and pinned by the SHA-256 digest of the
# GitHub release asset for each supported target architecture.
FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS lore-cli
ARG TARGETARCH=amd64
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl tar \
    && rm -rf /var/lib/apt/lists/*
RUN set -eux; \
    case "${TARGETARCH}" in \
        amd64) \
            asset="lore-v0.15.0-x86_64-unknown-linux-gnu.tar.gz"; \
            digest="5da5feb601b350b22e70cd3a97f5da27f70528817f363d83b2583386b2904d20"; \
            ;; \
        arm64) \
            asset="lore-v0.15.0-aarch64-unknown-linux-gnu.tar.gz"; \
            digest="8b5bce73462951e9648fc10f22a2de874ba0ec4cce6ef70d92ca7c9696ac7644"; \
            ;; \
        *) \
            echo "unsupported TARGETARCH '${TARGETARCH}': supported values are amd64 and arm64" >&2; \
            exit 1; \
            ;; \
    esac; \
    curl -fsSLo /tmp/lore.tar.gz \
        "https://github.com/EpicGames/lore/releases/download/v0.15.0/${asset}"; \
    echo "${digest}  /tmp/lore.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/lore.tar.gz -C /tmp ./lore; \
    install -D -m 0755 /tmp/lore /out/lore

# ---- Runtime --------------------------------------------------------------
FROM ubuntu:24.04
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl libgcc-s1 \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /opt/sourcelab
COPY --from=go-build /out/sourcelab /usr/local/bin/sourcelab
COPY --from=web-build /src/apps/web/build /opt/sourcelab/web
COPY --from=lore-cli /out/lore /usr/local/bin/lore

# SQLite and repository data live under /data so a single volume persists both.
# Set SOURCELAB_PUBLIC_URL at run time to the externally reachable URL.
ENV SOURCELAB_GO_ADDR=0.0.0.0:8080 \
    SOURCELAB_LORE_BIN=/usr/local/bin/lore \
    SOURCELAB_DATABASE_URL="sqlite:///data/sourcelab.db?mode=rwc" \
    SOURCELAB_LORE_REPO_ROOT=/data/repos \
    SOURCELAB_WEB_DIR=/opt/sourcelab/web

RUN mkdir -p /data/repos
VOLUME ["/data"]

EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=5 \
    CMD curl -fsS http://127.0.0.1:8080/health || exit 1
CMD ["sourcelab"]
