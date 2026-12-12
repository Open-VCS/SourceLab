# syntax=docker/dockerfile:1.7
#
# Go-based VersionLab image. Build with:
#   docker build -t versionlab .
#
# VersionLab ships as one deployable image: the Go application, the compiled
# SvelteKit assets, and the unmodified official Lore CLI plus Lore server
# binaries. The application supervises loreserver as a child process.

ARG VERSIONLAB_BUILD_VERSION=0.1.0-dev
ARG VERSIONLAB_BUILD_REVISION=unknown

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
ARG VERSIONLAB_BUILD_VERSION
ARG VERSIONLAB_BUILD_REVISION
RUN arch="${TARGETARCH:-$(go env GOARCH)}"; \
    GOOS=linux GOARCH="$arch" \
    go build -trimpath -ldflags="-s -w -X main.version=$VERSIONLAB_BUILD_VERSION -X main.revision=$VERSIONLAB_BUILD_REVISION" -o /out/versionlab ./cmd/versionlab && \
    GOOS=linux GOARCH="$arch" \
    go build -trimpath -ldflags='-s -w' -o /out/versionlabctl ./cmd/versionlabctl

# ---- Optional Unreal metadata parser (build-time only) ------------------
FROM --platform=$BUILDPLATFORM rust:1.91.1-bookworm AS unreal-preview-build
WORKDIR /src
RUN rustup target add --toolchain 1.91.1 wasm32-unknown-unknown
COPY tools/unreal-metadata ./tools/unreal-metadata
COPY scripts/build-unreal-metadata-wasm.sh ./scripts/
RUN mkdir -p apps/web/static && scripts/build-unreal-metadata-wasm.sh

# ---- Svelte static frontend ----------------------------------------------
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS web-build
WORKDIR /src/apps/web
COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY apps/web/svelte.config.js apps/web/vite.config.ts apps/web/tsconfig.json apps/web/vite-glb-frame.ts ./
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
FROM ubuntu:24.04
ARG VERSIONLAB_BUILD_VERSION
ARG VERSIONLAB_BUILD_REVISION
LABEL org.opencontainers.image.version="$VERSIONLAB_BUILD_VERSION" \
      org.opencontainers.image.revision="$VERSIONLAB_BUILD_REVISION"
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl git libgcc-s1 \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /opt/versionlab
COPY --from=go-build /out/versionlab /usr/local/bin/versionlab
COPY --from=go-build /out/versionlabctl /usr/local/bin/versionlabctl
COPY --from=web-build /src/apps/web/build /opt/versionlab/web
COPY --from=lore-bin /out/lore /usr/local/bin/lore
COPY --from=lore-bin /out/loreserver /usr/local/bin/loreserver

# SQLite, Lore stores, CLI repository data, and generated TLS material live
# under /data so one volume persists them. The container advertises lores:// by
# default, so a persistent CA and leaf are generated under /data/lore/tls and
# reused across restarts. Supply VERSIONLAB_LORE_TLS_CERT_FILE and
# VERSIONLAB_LORE_TLS_KEY_FILE (mounted into the container) to use an operator
# certificate instead. VersionLab always configures Lore authentication.
# Override the public URLs and port mappings for a different hostname.
# Enable the container defaults from the same schema that generates TOML.
# Operator-supplied legacy environment variables remain true overrides.
ENV VERSIONLAB_CONTAINER_DEFAULTS=1 HOME=/home/versionlab

# Noble can ship an unused ubuntu account on UID/GID 1000. Replace it only
# in the image build so VersionLab owns its stable runtime identity and HOME.
RUN if getent passwd ubuntu >/dev/null; then userdel --remove ubuntu; fi \
    && if getent group ubuntu >/dev/null; then groupdel ubuntu; fi \
    && groupadd --gid 1000 versionlab \
    && useradd --uid 1000 --gid 1000 --create-home --no-log-init --shell /usr/sbin/nologin versionlab \
    && chmod 0700 /home/versionlab \
    && install -d -m 0750 -o versionlab -g versionlab /data /data/repos /data/lore
# Upgrade aliases let existing stack healthchecks, HOME overrides and web paths
# keep working when only the image is replaced. New deployments use VersionLab.
RUN ln -s versionlab /usr/local/bin/sourcelab \
    && ln -s versionlabctl /usr/local/bin/sourcelabctl \
    && ln -s /opt/versionlab /opt/sourcelab \
    && ln -s /home/versionlab /home/sourcelab
COPY --chmod=0555 scripts/container-entrypoint.sh /usr/local/bin/versionlab-entrypoint
USER 1000:1000

EXPOSE 8080
# Native Lore clients use 41337 for gRPC (TCP) and QUIC (UDP); publish both.
# 41339 is the unauthenticated Lore health endpoint and should stay on host
# loopback. VersionLab configures the supervised server's authentication
# automatically.
EXPOSE 41337/tcp 41337/udp 41339/tcp
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=5 \
    CMD ["versionlab", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/versionlab-entrypoint"]
CMD ["versionlab"]
