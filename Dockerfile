# Stage 1 — Build frontend
FROM node:22-alpine AS frontend
WORKDIR /app
COPY apps/web/package*.json apps/web/
RUN npm --prefix apps/web ci
COPY apps/web/ apps/web/
RUN npm --prefix apps/web run build

# Stage 2 — Build backend with dependency caching
FROM rust:slim-bookworm AS backend
WORKDIR /app

# System dependencies
RUN apt-get update && apt-get install -y --no-install-recommends \
    pkg-config libssl-dev ca-certificates && \
    rm -rf /var/lib/apt/lists/*

# Cache dependencies: copy manifests first, create dummy sources,
# then build. This layer only invalidates when Cargo.toml/lock change.
COPY Cargo.toml Cargo.lock ./
RUN mkdir -p \
    crates/domain/src crates/database/src crates/migration/src \
    crates/server/src crates/auth/src \
    crates/lore-integration/src crates/lore-integration/mock-lore/src \
    crates/lore-lib/src \
    ThirdParty/lore-rust-library/lore-base/src \
    ThirdParty/lore-rust-library/lore-storage/src \
    ThirdParty/lore-rust-library/lore-revision/src \
    ThirdParty/lore-rust-library/lore-proto/src \
    ThirdParty/lore-rust-library/lore/src \
    ThirdParty/lore-rust-library/lore-server/src \
    ThirdParty/lore-rust-library/lore-transport/src \
    ThirdParty/lore-rust-library/lore-notification/src \
    && for d in crates/*/src ThirdParty/lore-rust-library/*/src; do \
         f="$(dirname "$d")/src/lib.rs"; \
         [ -f "$f" ] || echo "// $f" > "$f"; \
       done \
    && echo 'fn main() {}' > crates/server/src/main.rs
RUN cargo build --release -p sourcelab-server 2>/dev/null || true

# Copy real source and rebuild (only changed crates recompile)
COPY crates/ crates/
COPY ThirdParty/ ThirdParty/
RUN cargo build --release -p sourcelab-server

# Stage 3 — Runtime
FROM ubuntu:24.04
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates && \
    rm -rf /var/lib/apt/lists/*
COPY --from=backend /app/target/release/sourcelab /usr/local/bin/sourcelab
COPY --from=frontend /app/apps/web/build /opt/sourcelab/web
ENV SOURCELAB_STATIC_ASSETS_PATH=/opt/sourcelab/web
WORKDIR /opt/sourcelab
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=5 \
    CMD ["sourcelab", "healthcheck"]
CMD ["sourcelab", "serve"]
