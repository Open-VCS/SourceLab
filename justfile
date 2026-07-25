# Show available recipes (default when no recipe specified)
default:
	@just --list

# SourceLab development orchestration
#
# Canonical commands:
#   just dev       - Start migrations, Actix, and Vite
#   just smoke     - Isolated smoke test (health, readiness, UI)
#   just build     - Build backend and frontend
#   just test      - Run Rust, frontend, and orchestration tests
#   just check     - Run cargo check and svelte-check
#   just lint      - Run cargo clippy and biome check

set dotenv-load

# Start full dev environment
dev:
    node scripts/dev.mjs

# Run isolated smoke test (health, readiness, UI)
smoke:
    node scripts/smoke.mjs

# Build backend and frontend
build:
    node scripts/build.mjs

# Deploy to server via SSH and Docker Compose (ARM64)
deploy:
    node scripts/deploy.mjs

# Run all tests
test:
    node scripts/test.mjs

# Run type checks
check:
    node scripts/check.mjs

# Run linting
lint:
    node scripts/lint.mjs

# Format code
fmt:
    cargo fmt --all
    npm --prefix apps/web run lint -- --write

# Check formatting
fmt-check:
    cargo fmt --all --check
    just _biome-check

# Private: biome format check
_biome-check:
    npm --prefix apps/web run lint
