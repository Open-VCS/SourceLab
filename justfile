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

# Run cargo-llvm-cov coverage analysis
coverage:
	cargo llvm-cov --package sourcelab-domain --package sourcelab-database --package sourcelab-migration --package sourcelab-server --package sourcelab-auth --package sourcelab-lore-integration --package sourcelab-lore-lib --no-cfg-coverage --ignore-run-fail --ignore-filename-regex 'ThirdParty|entities|/main\.rs$|/migrator/m2026|/database/src/auth\.rs$'

# Generate HTML coverage report from existing data
coverage-report:
	cargo llvm-cov report --html --output-dir target/coverage
	cargo llvm-cov report --lcov --output-path target/coverage/lcov.info
	@echo "Coverage report: target/coverage/html/index.html"

# Remove stale build artifacts from a target directory (not cargo clean)
reclaim *args="":
	node scripts/reclaim.mjs {{args}}
