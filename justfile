set dotenv-load

default:
    @just --list

# Build the frontend assets and the Go backend binary.
build:
    node scripts/build.mjs

# Run the Go server and the Vite dev server with lifecycle supervision.
dev:
    node scripts/dev.mjs

# Run an isolated end-to-end smoke test against a temporary database.
smoke:
    node scripts/smoke.mjs

# Run the Go, Tear, frontend, and preview test suites.
test:
    node scripts/test.mjs

# Run only the Tear model tests.
test-tear:
    bash scripts/test-tear-mirror.sh

# Run the Go integration suite against an official Lore v0.15.0 CLI.
test-lore:
    bash scripts/test-go-lore.sh

# Type-check the Go and Svelte sources.
check:
    node scripts/check.mjs

# Lint the Go and frontend sources.
lint:
    node scripts/lint.mjs

# Format Go sources.
fmt:
    gofmt -w cmd config internal

# Fail when Go sources are not gofmt-clean.
fmt-check:
    @files="$(gofmt -l cmd config internal)"; if [ -n "$files" ]; then printf 'unformatted Go files:\n%s\n' "$files"; exit 1; fi

# Build the image remotely and (re)start it with Docker Compose.
deploy:
    node scripts/deploy.mjs
