# syntax=docker/dockerfile:1.7
#
# Go-based SourceLab image. Build with:
#   docker build -t sourcelab .
#
# SourceLab ships as one deployable image: the Go application, the compiled
# SvelteKit assets, and the unmodified official Lore CLI plus Lore server
# binaries. The application supervises loreserver as a child process.

ARG SOURCELAB_BUILD_VERSION=0.1.0-dev
ARG SOURCELAB_BUILD_REVISION=unknown

# ---- Go backend -----------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm AS go-build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY config ./config
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETARCH
ARG SOURCELAB_BUILD_VERSION
ARG SOURCELAB_BUILD_REVISION
RUN arch="${TARGETARCH:-$(go env GOARCH)}"; \
    GOOS=linux GOARCH="$arch" \
    go build -trimpath -ldflags="-s -w -X main.version=$SOURCELAB_BUILD_VERSION -X main.revision=$SOURCELAB_BUILD_REVISION" -o /out/sourcelab ./cmd/sourcelab && \
    GOOS=linux GOARCH="$arch" \
    go build -trimpath -ldflags='-s -w' -o /out/sourcelabctl ./cmd/sourcelabctl

# ---- Optional Unreal metadata parser (build-time only) ------------------
FROM --platform=$BUILDPLATFORM rust:1.91.1-bookworm AS unreal-preview-build
WORKDIR /src
RUN rustup target add --toolchain 1.91.1 wasm32-unknown-unknown
COPY tools/unreal-metadata ./tools/unreal-metadata
COPY scripts/build-unreal-metadata-wasm.sh scripts/prepare-unreal-parser.sh ./scripts/
RUN mkdir -p apps/web/static && scripts/build-unreal-metadata-wasm.sh

# ---- Svelte static frontend ----------------------------------------------
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web-build
WORKDIR /src/apps/web
COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY apps/web/sveltekit-options.ts apps/web/vite.config.ts apps/web/tsconfig.json apps/web/vite-glb-frame.ts ./
COPY apps/web/src ./src
COPY apps/web/static ./static
COPY --from=unreal-preview-build /src/apps/web/static/unreal-metadata.wasm ./static/unreal-metadata.wasm
RUN npm run build

# ---- Official Lore CLI and server ----------------------------------------
# Default acquisition downloads the pinned release. A named BuildKit context
# called lore-archives replaces this stage entirely for pre-staged archives.
FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS lore-archives
ARG TARGETARCH
WORKDIR /src
COPY config/lore.version config/lore.version
COPY scripts/lore-release-archives.sh scripts/lore-version.sh ./scripts/
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl \
    && rm -rf /var/lib/apt/lists/*
RUN scripts/lore-release-archives.sh download "${TARGETARCH:-$(dpkg --print-architecture)}" /archives

FROM --platform=$BUILDPLATFORM debian:bookworm-slim AS lore-bin
ARG TARGETARCH
WORKDIR /src
COPY config/lore.version config/lore.version
COPY scripts/lore-release-archives.sh scripts/lore-version.sh ./scripts/
# The default stage writes /archives; the named context uses the same layout.
# Both paths use the same digest checks, without any download fallback.
RUN --network=none --mount=from=lore-archives,source=/archives,target=/archives \
    scripts/lore-release-archives.sh install "${TARGETARCH:-$(dpkg --print-architecture)}" /archives /out

# ---- Runtime --------------------------------------------------------------
FROM ubuntu:24.04 AS runtime
ARG SOURCELAB_BUILD_VERSION
ARG SOURCELAB_BUILD_REVISION
LABEL org.opencontainers.image.version="$SOURCELAB_BUILD_VERSION" \
      org.opencontainers.image.revision="$SOURCELAB_BUILD_REVISION"
RUN apt-get update \
    && apt-get upgrade -y --with-new-pkgs --no-install-recommends \
    && apt-get install -y --no-install-recommends ca-certificates curl git libgcc-s1 \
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
# Enable the container defaults from the same schema that generates TOML.
# Operator-supplied legacy environment variables remain true overrides.
ENV SOURCELAB_CONTAINER_DEFAULTS=1 HOME=/home/sourcelab

# Noble can ship an unused ubuntu account on UID/GID 1000. Replace it only
# in the image build so SourceLab owns its stable runtime identity and HOME.
RUN if getent passwd ubuntu >/dev/null; then userdel --remove ubuntu; fi \
    && if getent group ubuntu >/dev/null; then groupdel ubuntu; fi \
    && groupadd --gid 1000 sourcelab \
    && useradd --uid 1000 --gid 1000 --create-home --no-log-init --shell /usr/sbin/nologin sourcelab \
    && chmod 0700 /home/sourcelab \
    && install -d -m 0750 -o sourcelab -g sourcelab /data /data/repos /data/lore
COPY --chmod=0555 scripts/container-entrypoint.sh /usr/local/bin/sourcelab-entrypoint
USER 1000:1000

EXPOSE 8080
# Native Lore clients use 41337 for gRPC (TCP) and QUIC (UDP); publish both.
# 41339 is the unauthenticated Lore health endpoint and should stay on host
# loopback. SourceLab configures the supervised server's authentication
# automatically.
EXPOSE 41337/tcp 41337/udp 41339/tcp
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=5 \
    CMD ["sourcelab", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/sourcelab-entrypoint"]
CMD ["sourcelab"]
