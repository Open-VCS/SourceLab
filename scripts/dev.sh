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
# 2. Checks port availability
# 3. Creates isolated data directories
# 4. Applies SeaORM migrations
# 5. Starts the Actix Web server
# 6. Starts the SvelteKit development server (if available)
# 7. Forwards termination signals and cleans up child processes
#
# Environment variables:
#   SOURCELAB_API_PORT       Backend port (default: 8080)
#   SOURCELAB_WEB_PORT       Frontend port (default: 5173)
#   SOURCELAB_DATA_DIR       Data directory (default: .data)
#   SOURCELAB_SMOKE_TIMEOUT  Readiness poll timeout in seconds (default: 30)

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname "$SCRIPT_DIR")"

# Configurable ports and paths for test isolation
API_PORT="${SOURCELAB_API_PORT:-8080}"
WEB_PORT="${SOURCELAB_WEB_PORT:-5173}"
DATA_DIR="${SOURCELAB_DATA_DIR:-$PROJECT_ROOT/.data}"
SMOKE_TIMEOUT="${SOURCELAB_SMOKE_TIMEOUT:-30}"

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

# Cleanup state — idempotent via flag
CLEANUP_DONE=false
SERVER_PID=""
WEB_PID=""

cleanup() {
    if [[ "$CLEANUP_DONE" == "true" ]]; then
        return
    fi
    CLEANUP_DONE=true

    log "Shutting down..."

    # Kill web server first (frontend depends on backend)
    if [[ -n "${WEB_PID:-}" ]] && kill -0 "$WEB_PID" 2>/dev/null; then
        kill "$WEB_PID" 2>/dev/null || true
        # Wait briefly for graceful shutdown, then force
        local wait_count=0
        while kill -0 "$WEB_PID" 2>/dev/null && [[ $wait_count -lt 5 ]]; do
            sleep 0.2
            wait_count=$((wait_count + 1))
        done
        if kill -0 "$WEB_PID" 2>/dev/null; then
            kill -9 "$WEB_PID" 2>/dev/null || true
        fi
        wait "$WEB_PID" 2>/dev/null || true
    fi

    # Kill backend server
    if [[ -n "${SERVER_PID:-}" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
        kill "$SERVER_PID" 2>/dev/null || true
        # Wait briefly for graceful shutdown, then force
        local wait_count=0
        while kill -0 "$SERVER_PID" 2>/dev/null && [[ $wait_count -lt 10 ]]; do
            sleep 0.2
            wait_count=$((wait_count + 1))
        done
        if kill -0 "$SERVER_PID" 2>/dev/null; then
            kill -9 "$SERVER_PID" 2>/dev/null || true
        fi
        wait "$SERVER_PID" 2>/dev/null || true
    fi

    log "Cleanup complete"
}

# Set up signal handling — EXIT covers normal + error exits
trap cleanup EXIT
trap 'trap "" INT TERM; cleanup; exit 130' INT
trap 'trap "" INT TERM; cleanup; exit 143' TERM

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
            echo ""
            echo "Environment variables:"
            echo "  SOURCELAB_API_PORT       Backend port (default: 8080)"
            echo "  SOURCELAB_WEB_PORT       Frontend port (default: 5173)"
            echo "  SOURCELAB_DATA_DIR       Data directory (default: .data)"
            echo "  SOURCELAB_SMOKE_TIMEOUT  Readiness timeout in seconds (default: 30)"
            exit 0
            ;;
        *)
            error "Unknown argument: $arg"
            exit 1
            ;;
    esac
done

# ── Validate required tools ──────────────────────────────────────────────────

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

# ── Check port availability ──────────────────────────────────────────────────

port_in_use() {
    local port=$1
    # Try ss first, fall back to lsof, then netstat
    if command -v ss &>/dev/null; then
        ss -tlnp 2>/dev/null | grep -q ":${port} " && return 0
    fi
    if command -v lsof &>/dev/null; then
        lsof -i ":$port" -sTCP:LISTEN &>/dev/null && return 0
    fi
    if command -v netstat &>/dev/null; then
        netstat -tlnp 2>/dev/null | grep -q ":${port} " && return 0
    fi
    # Cannot determine — assume available
    return 1
}

if port_in_use "$API_PORT"; then
    error "Port $API_PORT (backend) is already in use"
    exit 1
fi

# Only check web port if frontend will start
if [[ -d "$PROJECT_ROOT/apps/web" ]] && command -v npm &>/dev/null; then
    if port_in_use "$WEB_PORT"; then
        error "Port $WEB_PORT (frontend) is already in use"
        exit 1
    fi
fi

# ── Create data directories ──────────────────────────────────────────────────

log "Creating data directories in $DATA_DIR..."
mkdir -p "$DATA_DIR"

# Copy .env if it doesn't exist
if [[ ! -f "$PROJECT_ROOT/.env" ]]; then
    log "Creating .env from .env.example..."
    cp "$PROJECT_ROOT/.env.example" "$PROJECT_ROOT/.env"
fi

# ── Configure environment for isolated operation ─────────────────────────────

export SOURCELAB_API_BIND="127.0.0.1:$API_PORT"
export SOURCELAB_DATABASE_URL="sqlite://$DATA_DIR/sourcelab.db?mode=rwc"
export SOURCELAB_PUBLIC_URL="http://localhost:$WEB_PORT"

# ── Apply migrations ─────────────────────────────────────────────────────────

log "Applying database migrations..."
cargo run -p sourcelab-server -- migrate

# ── Start backend server ─────────────────────────────────────────────────────

log "Starting SourceLab server on port $API_PORT..."
cargo run -p sourcelab-server -- serve &
SERVER_PID=$!

# Wait for server readiness with child failure detection
log "Waiting for server to be ready (timeout: ${SMOKE_TIMEOUT}s)..."
_server_ready=false
for i in $(seq 1 "$SMOKE_TIMEOUT"); do
    # Detect child failure — if server died, fail immediately
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
        error "Server process exited unexpectedly during startup"
        exit 1
    fi

    if curl -sf "http://127.0.0.1:$API_PORT/health" > /dev/null 2>&1; then
        log "Server is ready"
        _server_ready=true
        break
    fi

    if [[ $i -eq $SMOKE_TIMEOUT ]]; then
        error "Server failed to start within ${SMOKE_TIMEOUT} seconds"
        exit 1
    fi
    sleep 1
done

# ── Start frontend dev server ────────────────────────────────────────────────

if [[ -d "$PROJECT_ROOT/apps/web" ]] && command -v npm &>/dev/null; then
    log "Starting frontend development server on port $WEB_PORT..."
    npm --prefix "$PROJECT_ROOT/apps/web" run dev -- --port "$WEB_PORT" --host 127.0.0.1 &
    WEB_PID=$!

    # Wait for frontend to bind with child failure detection
    log "Waiting for frontend to be ready..."
    for i in $(seq 1 15); do
        # Detect child failure
        if ! kill -0 "$WEB_PID" 2>/dev/null; then
            error "Frontend dev server exited unexpectedly"
            exit 1
        fi

        if curl -sf "http://127.0.0.1:$WEB_PORT/" > /dev/null 2>&1; then
            log "Frontend is ready"
            break
        fi

        if [[ $i -eq 15 ]]; then
            warn "Frontend did not become ready within 15 seconds"
        fi
        sleep 1
    done
fi

# ── Smoke test mode ──────────────────────────────────────────────────────────

if [[ "$SMOKE_TEST" == "true" ]]; then
    log "Running smoke test..."
    _exit_code=0

    # Verify backend health endpoint
    log "Checking /health endpoint..."
    _health_response=$(curl -sf "http://127.0.0.1:$API_PORT/health" 2>/dev/null) || true
    if echo "$_health_response" | grep -q '"status":"healthy"'; then
        log "Health check passed"
    else
        error "Health check failed — response: ${_health_response:-<empty>}"
        _exit_code=1
    fi

    # Verify backend readiness endpoint
    log "Checking /ready endpoint..."
    _ready_response=$(curl -sf "http://127.0.0.1:$API_PORT/ready" 2>/dev/null) || true
    if echo "$_ready_response" | grep -q '"status":"healthy"'; then
        log "Readiness check passed"
    else
        error "Readiness check failed — response: ${_ready_response:-<empty>}"
        _exit_code=1
    fi

    # Verify frontend is reachable
    if [[ -n "${WEB_PID:-}" ]]; then
        log "Checking frontend on port $WEB_PORT..."
        if curl -sf "http://127.0.0.1:$WEB_PORT/" > /dev/null 2>&1; then
            log "Frontend reachability check passed"
        else
            error "Frontend reachability check failed"
            _exit_code=1
        fi
    else
        warn "Frontend dev server was not started — skipping frontend check"
    fi

    # Verify no child processes died during smoke test
    if [[ -n "${SERVER_PID:-}" ]] && ! kill -0 "$SERVER_PID" 2>/dev/null; then
        error "Server process died during smoke test"
        _exit_code=1
    fi
    if [[ -n "${WEB_PID:-}" ]] && ! kill -0 "$WEB_PID" 2>/dev/null; then
        error "Frontend process died during smoke test"
        _exit_code=1
    fi

    if [[ $_exit_code -eq 0 ]]; then
        log "Smoke test passed"
    else
        error "Smoke test failed"
    fi
    exit "$_exit_code"
fi

# ── Non-smoke mode: wait for processes ──────────────────────────────────────

log "Development environment is running"
log "  API:    http://127.0.0.1:$API_PORT"
log "  Health: http://127.0.0.1:$API_PORT/health"
log "  Ready:  http://127.0.0.1:$API_PORT/ready"
log "  Docs:   http://127.0.0.1:$API_PORT/api-docs/ui/"
log "  Web:    http://127.0.0.1:$WEB_PORT          (Vite dev server)"
log ""
log "Press Ctrl+C to stop"

# Wait for any child to exit — detect failure
wait -n "$SERVER_PID" "$WEB_PID" 2>/dev/null
_exit_status=$?

# If we get here, one child exited — clean up the other
error "A child process exited unexpectedly (status $_exit_status)"
exit 1
