#!/usr/bin/env bash
#
# SourceLab development script.
#
# Usage:
#   ./scripts/dev.sh              Start all development services
#   ./scripts/dev.sh --smoke-test Start, verify health, and stop
#
# This script:
# 1. Validates required tools
# 2. Creates local data directories
# 3. Applies SeaORM migrations
# 4. Starts the Actix Web server
# 5. Starts the SvelteKit development server (if available)
# 6. Forwards termination signals and cleans up

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname "$SCRIPT_DIR")"

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

log() {
    echo -e "${GREEN}[dev]${NC} $*"
}

warn() {
    echo -e "${YELLOW}[dev]${NC} $*"
}

error() {
    echo -e "${RED}[dev]${NC} $*" >&2
}

# Cleanup function
cleanup() {
    log "Shutting down..."
    if [[ -n "${SERVER_PID:-}" ]]; then
        kill "$SERVER_PID" 2>/dev/null || true
        wait "$SERVER_PID" 2>/dev/null || true
    fi
    if [[ -n "${WEB_PID:-}" ]]; then
        kill "$WEB_PID" 2>/dev/null || true
        wait "$WEB_PID" 2>/dev/null || true
    fi
    log "Cleanup complete"
}

# Set up signal handling
trap cleanup EXIT INT TERM

# Parse arguments
SMOKE_TEST=false
for arg in "$@"; do
    case $arg in
        --smoke-test)
            SMOKE_TEST=true
            ;;
        --help|-h)
            echo "Usage: $0 [--smoke-test]"
            echo ""
            echo "Options:"
            echo "  --smoke-test  Start, verify health, and stop"
            exit 0
            ;;
        *)
            error "Unknown argument: $arg"
            exit 1
            ;;
    esac
done

# Validate required tools
log "Validating required tools..."

if ! command -v cargo &>/dev/null; then
    error "cargo is not installed. Please install Rust: https://rustup.rs/"
    exit 1
fi

if ! command -v node &>/dev/null; then
    warn "node is not installed. Frontend development server will not start."
fi

if ! command -v npm &>/dev/null; then
    warn "npm is not installed. Frontend development server will not start."
fi

# Create data directories
log "Creating data directories..."
mkdir -p "$PROJECT_ROOT/.data"

# Copy .env if it doesn't exist
if [[ ! -f "$PROJECT_ROOT/.env" ]]; then
    log "Creating .env from .env.example..."
    cp "$PROJECT_ROOT/.env.example" "$PROJECT_ROOT/.env"
fi

# Apply migrations
log "Applying database migrations..."
cargo run -p sourcelab-server -- migrate

# Start the Actix Web server in the background
log "Starting SourceLab server..."
cargo run -p sourcelab-server -- serve &
SERVER_PID=$!

# Wait for server to be ready
log "Waiting for server to be ready..."
for i in {1..30}; do
    if curl -s http://127.0.0.1:8080/health > /dev/null 2>&1; then
        log "Server is ready"
        break
    fi
    if [[ $i -eq 30 ]]; then
        error "Server failed to start within 30 seconds"
        exit 1
    fi
    sleep 1
done

# Start frontend dev server if available
if [[ -d "$PROJECT_ROOT/apps/web" ]] && command -v npm &>/dev/null; then
    log "Starting frontend development server..."
    npm --prefix "$PROJECT_ROOT/apps/web" run dev &
    WEB_PID=$!
fi

# Smoke test mode
if [[ "$SMOKE_TEST" == "true" ]]; then
    log "Running smoke test..."
    
    # Check health endpoint
    if curl -sf http://127.0.0.1:8080/health | grep -q '"status":"healthy"'; then
        log "Health check passed"
    else
        error "Health check failed"
        exit 1
    fi
    
    # Check readiness endpoint
    if curl -sf http://127.0.0.1:8080/ready | grep -q '"status":"healthy"'; then
        log "Readiness check passed"
    else
        error "Readiness check failed"
        exit 1
    fi
    # Check Vite dev server is running
    if [[ -n "${WEB_PID:-}" ]]; then
        log "Frontend dev server started (PID $WEB_PID)"
    else
        warn "Frontend dev server was not started"
    fi
    
    log "Smoke test passed"
    exit 0
fi

# Wait for processes
log "Development environment is running"
log "  API:    http://127.0.0.1:8080"
log "  Health: http://127.0.0.1:8080/health"
log "  Ready:  http://127.0.0.1:8080/ready"
log "  Docs:   http://127.0.0.1:8080/api-docs/ui/"
log "  Web:    http://127.0.0.1:5173          (Vite dev server)"
log ""
log "Press Ctrl+C to stop"

wait
