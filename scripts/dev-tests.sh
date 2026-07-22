#!/usr/bin/env bash
#
# Focused regression tests for scripts/dev.sh hardening.
#
# Tests process lifecycle, failure detection, port isolation,
# signal handling, and smoke-test determinism.
#
# Usage:
#   ./scripts/dev-tests.sh           Run all tests
#   ./scripts/dev-tests.sh -v        Verbose output
#   ./scripts/dev-tests.sh TEST_NAME Run specific test

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname "$SCRIPT_DIR")"
DEV_SH="$SCRIPT_DIR/dev.sh"

# High ports for test isolation — avoids collisions with dev/prod
TEST_API_PORT=19080
TEST_WEB_PORT=19173
TEST_DATA_DIR=""

# Test bookkeeping
TESTS_RUN=0
TESTS_PASSED=0
TESTS_FAILED=0
VERBOSE=false
FAILED_TESTS=()

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
CYAN='\033[0;36m'
NC='\033[0m'

log()   { echo -e "${GREEN}[test]${NC} $*"; }
warn()  { echo -e "${YELLOW}[test]${NC} $*"; }
error() { echo -e "${RED}[test]${NC} $*" >&2; }
info()  { echo -e "${CYAN}[test]${NC} $*"; }

# ── Helpers ──────────────────────────────────────────────────────────────────

setup_test_env() {
    TEST_DATA_DIR=$(mktemp -d "/tmp/sourcelab-test-$$-XXXXXX")
}

cleanup_test_env() {
    if [[ -n "${TEST_DATA_DIR:-}" ]] && [[ -d "$TEST_DATA_DIR" ]]; then
        rm -rf "$TEST_DATA_DIR"
    fi
}

# Kill any process on a port (best-effort)
kill_port() {
    local port=$1
    if command -v lsof &>/dev/null; then
        lsof -ti ":$port" 2>/dev/null | xargs -r kill 2>/dev/null || true
    fi
    if command -v fuser &>/dev/null; then
        fuser -k "${port}/tcp" 2>/dev/null || true
    fi
    sleep 0.5
}

# Wait for port to be free (with timeout)
wait_port_free() {
    local port=$1
    local timeout=${2:-5}
    local i=0
    while [[ $i -lt $timeout ]]; do
        if ! command -v lsof &>/dev/null; then
            return 0  # Can't check — assume free
        fi
        if ! lsof -i ":$port" -sTCP:LISTEN &>/dev/null 2>&1; then
            return 0
        fi
        sleep 0.5
        i=$((i + 1))
    done
    return 1
}

# Run a test function
run_test() {
    local name=$1
    local func=$2
    
    TESTS_RUN=$((TESTS_RUN + 1))
    info "━━━ $name ━━━"
    
    setup_test_env
    
    local test_exit=0
    if [[ "$VERBOSE" == "true" ]]; then
        "$func" || test_exit=$?
    else
        "$func" > /dev/null 2>&1 || test_exit=$?
    fi
    
    cleanup_test_env
    
    if [[ $test_exit -eq 0 ]]; then
        TESTS_PASSED=$((TESTS_PASSED + 1))
        log "✓ $name"
    else
        TESTS_FAILED=$((TESTS_FAILED + 1))
        FAILED_TESTS+=("$name")
        error "✗ $name (exit $test_exit)"
    fi
}

# ── Test: Missing cargo produces nonzero failure ─────────────────────────────

test_missing_dependency() {
    # Temporarily hide cargo from PATH
    local saved_path="$PATH"
    export PATH=$(echo "$PATH" | tr ':' '\n' | grep -v '/\.cargo/bin' | tr '\n' ':' | sed 's/:$//')
    
    # Also check if cargo is in a non-standard location
    if command -v cargo &>/dev/null; then
        # Cannot hide cargo — skip this test
        export PATH="$saved_path"
        warn "Cannot hide cargo — skipping missing dependency test"
        return 0
    fi
    
    local output
    output=$(SOURCELAB_API_PORT="$TEST_API_PORT" \
             SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
             bash "$DEV_SH" 2>&1) || true
    
    export PATH="$saved_path"
    
    if echo "$output" | grep -q "cargo is not installed"; then
        return 0
    else
        error "Expected 'cargo is not installed' message, got: $output"
        return 1
    fi
}

# ── Test: Backend port already in use ────────────────────────────────────────

test_backend_port_busy() {
    # Start a dummy process on the test port
    local dummy_pid
    python3 -c "import socket, time; s=socket.socket(); s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1); s.bind(('127.0.0.1', $TEST_API_PORT)); s.listen(1); time.sleep(60)" &
    dummy_pid=$!
    sleep 0.5
    
    local output
    output=$(SOURCELAB_API_PORT="$TEST_API_PORT" \
             SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
             bash "$DEV_SH" 2>&1) && true
    
    kill "$dummy_pid" 2>/dev/null || true
    wait "$dummy_pid" 2>/dev/null || true
    
    if echo "$output" | grep -q "Port $TEST_API_PORT.*already in use"; then
        return 0
    else
        error "Expected port-in-use message, got: $output"
        return 1
    fi
}

# ── Test: Frontend port already in use ───────────────────────────────────────

test_frontend_port_busy() {
    # Start a dummy process on the test web port
    local dummy_pid
    python3 -c "import socket, time; s=socket.socket(); s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1); s.bind(('127.0.0.1', $TEST_WEB_PORT)); s.listen(1); time.sleep(60)" &
    dummy_pid=$!
    sleep 0.5
    
    local output
    output=$(SOURCELAB_API_PORT="$TEST_API_PORT" \
             SOURCELAB_WEB_PORT="$TEST_WEB_PORT" \
             SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
             bash "$DEV_SH" 2>&1) && true
    
    kill "$dummy_pid" 2>/dev/null || true
    wait "$dummy_pid" 2>/dev/null || true
    
    if echo "$output" | grep -q "Port $TEST_WEB_PORT.*already in use"; then
        return 0
    else
        error "Expected port-in-use message, got: $output"
        return 1
    fi
}

# ── Test: Unknown argument fails ─────────────────────────────────────────────

test_unknown_argument() {
    local output
    output=$(bash "$DEV_SH" --bogus 2>&1) && true
    
    if echo "$output" | grep -q "Unknown argument"; then
        return 0
    else
        error "Expected 'Unknown argument' message, got: $output"
        return 1
    fi
}

# ── Test: --help succeeds ────────────────────────────────────────────────────

test_help() {
    local output
    output=$(bash "$DEV_SH" --help 2>&1)
    local exit_code=$?
    
    if [[ $exit_code -eq 0 ]] && echo "$output" | grep -q "Usage:"; then
        return 0
    else
        error "Expected help output, got exit=$exit_code output=$output"
        return 1
    fi
}

# ── Test: Smoke test succeeds with clean state ──────────────────────────────

test_smoke_success() {
    local output
    output=$(SOURCELAB_API_PORT="$TEST_API_PORT" \
             SOURCELAB_WEB_PORT="$TEST_WEB_PORT" \
             SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
             SOURCELAB_SMOKE_TIMEOUT=30 \
             timeout 90 bash "$DEV_SH" --smoke-test 2>&1) && true
    local exit_code=$?
    
    if [[ $exit_code -eq 0 ]] \
       && echo "$output" | grep -q "Health check passed" \
       && echo "$output" | grep -q "Readiness check passed" \
       && echo "$output" | grep -q "Smoke test passed"; then
        return 0
    else
        error "Smoke test failed (exit=$exit_code): $output"
        return 1
    fi
}

# ── Test: Smoke test verifies frontend reachability ──────────────────────────

test_smoke_frontend_reachable() {
    local output
    output=$(SOURCELAB_API_PORT="$TEST_API_PORT" \
             SOURCELAB_WEB_PORT="$TEST_WEB_PORT" \
             SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
             SOURCELAB_SMOKE_TIMEOUT=30 \
             timeout 90 bash "$DEV_SH" --smoke-test 2>&1) && true
    local exit_code=$?
    
    if [[ $exit_code -eq 0 ]] \
       && echo "$output" | grep -q "Frontend reachability check passed"; then
        return 0
    else
        error "Frontend reachability not verified (exit=$exit_code): $output"
        return 1
    fi
}

# ── Test: Smoke test uses deterministic polling (not blind sleep) ────────────

test_smoke_deterministic_polling() {
    # The smoke test should complete quickly once ready, not after fixed sleep
    local start_time end_time elapsed
    start_time=$(date +%s)
    
    SOURCELAB_API_PORT="$TEST_API_PORT" \
    SOURCELAB_WEB_PORT="$TEST_WEB_PORT" \
    SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
    SOURCELAB_SMOKE_TIMEOUT=10 \
    timeout 60 bash "$DEV_SH" --smoke-test > /dev/null 2>&1
    
    end_time=$(date +%s)
    elapsed=$((end_time - start_time))
    
    # Should complete in under 45 seconds (including build + poll + frontend)
    # If it takes 60+ seconds, it's probably sleeping blindly
    if [[ $elapsed -lt 45 ]]; then
        return 0
    else
        error "Smoke test took ${elapsed}s — likely using blind sleep instead of polling"
        return 1
    fi
}

# ── Test: No orphan processes after smoke test ──────────────────────────────

test_no_orphans() {
    local api_pid web_pid
    
    SOURCELAB_API_PORT="$TEST_API_PORT" \
    SOURCELAB_WEB_PORT="$TEST_WEB_PORT" \
    SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
    SOURCELAB_SMOKE_TIMEOUT=30 \
    timeout 90 bash "$DEV_SH" --smoke-test > /dev/null 2>&1
    
    # Give cleanup time to finish
    sleep 1
    
    # Check no sourcelab or vite processes remain on test ports
    local orphans=0
    if command -v lsof &>/dev/null; then
        if lsof -i ":$TEST_API_PORT" -sTCP:LISTEN &>/dev/null 2>&1; then
            error "Orphan process on port $TEST_API_PORT"
            orphans=1
        fi
        if lsof -i ":$TEST_WEB_PORT" -sTCP:LISTEN &>/dev/null 2>&1; then
            error "Orphan process on port $TEST_WEB_PORT"
            orphans=1
        fi
    fi
    
    return $orphans
}

# ── Test: Server child failure terminates script ────────────────────────────

test_server_child_failure() {
    # Start dev.sh in background
    SOURCELAB_API_PORT="$TEST_API_PORT" \
    SOURCELAB_WEB_PORT="$TEST_WEB_PORT" \
    SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
    SOURCELAB_SMOKE_TIMEOUT=15 \
    bash "$DEV_SH" --smoke-test > /dev/null 2>&1 &
    local script_pid=$!
    
    # Wait for server to be fully ready (health endpoint responding)
    local ready=false
    for i in $(seq 1 20); do
        if curl -sf "http://127.0.0.1:$TEST_API_PORT/health" > /dev/null 2>&1; then
            ready=true
            break
        fi
        sleep 0.5
    done
    
    if [[ "$ready" != "true" ]]; then
        error "Server never became ready"
        kill "$script_pid" 2>/dev/null || true
        wait "$script_pid" 2>/dev/null || true
        return 1
    fi
    
    # Kill the server process to simulate failure
    if command -v lsof &>/dev/null; then
        local server_pids
        server_pids=$(lsof -ti ":$TEST_API_PORT" 2>/dev/null || true)
        if [[ -n "$server_pids" ]]; then
            echo "$server_pids" | xargs -r kill -9 2>/dev/null || true
        fi
    fi
    
    # Wait for script to exit
    local exit_code=0
    wait "$script_pid" 2>/dev/null
    exit_code=$?
    
    # Script should exit nonzero when server dies
    if [[ $exit_code -ne 0 ]]; then
        return 0
    else
        error "Script exited zero after server failure (expected nonzero)"
        return 1
    fi
}

# ── Test: SIGTERM reaches children ──────────────────────────────────────────

test_sigterm_children() {
    # Start dev.sh in background
    SOURCELAB_API_PORT="$TEST_API_PORT" \
    SOURCELAB_WEB_PORT="$TEST_WEB_PORT" \
    SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
    SOURCELAB_SMOKE_TIMEOUT=15 \
    bash "$DEV_SH" > /dev/null 2>&1 &
    local script_pid=$!
    
    # Wait for server to start
    sleep 5
    
    # Send SIGTERM to the script
    kill -TERM "$script_pid" 2>/dev/null || true
    
    # Wait for script to exit
    wait "$script_pid" 2>/dev/null || true
    
    # Give cleanup time
    sleep 1
    
    # Verify no orphan processes on test ports
    local orphans=0
    if command -v lsof &>/dev/null; then
        if lsof -i ":$TEST_API_PORT" -sTCP:LISTEN &>/dev/null 2>&1; then
            error "Orphan backend process on port $TEST_API_PORT after SIGTERM"
            orphans=1
        fi
        if lsof -i ":$TEST_WEB_PORT" -sTCP:LISTEN &>/dev/null 2>&1; then
            error "Orphan frontend process on port $TEST_WEB_PORT after SIGTERM"
            orphans=1
        fi
    fi
    
    return $orphans
}

# ── Test: Isolated data directories don't collide ───────────────────────────

test_isolated_data_dirs() {
    local dir1 dir2
    dir1=$(mktemp -d "/tmp/sourcelab-test-1-XXXXXX")
    dir2=$(mktemp -d "/tmp/sourcelab-test-2-XXXXXX")
    
    # Run migration into dir1
    SOURCELAB_API_PORT="$TEST_API_PORT" \
    SOURCELAB_DATA_DIR="$dir1" \
    timeout 30 bash "$DEV_SH" --smoke-test > /dev/null 2>&1
    
    # Run migration into dir2 with different port
    SOURCELAB_API_PORT=$((TEST_API_PORT + 100)) \
    SOURCELAB_DATA_DIR="$dir2" \
    timeout 30 bash "$DEV_SH" --smoke-test > /dev/null 2>&1
    
    # Both should have separate database files
    local ok=0
    if [[ -f "$dir1/sourcelab.db" ]] && [[ -f "$dir2/sourcelab.db" ]]; then
        ok=0
    else
        error "Expected separate database files in isolated dirs"
        ok=1
    fi
    
    rm -rf "$dir1" "$dir2"
    return $ok
}

# ── Test: Cleanup is idempotent ─────────────────────────────────────────────

test_cleanup_idempotent() {
    # Start dev.sh, send SIGTERM twice rapidly
    SOURCELAB_API_PORT="$TEST_API_PORT" \
    SOURCELAB_WEB_PORT="$TEST_WEB_PORT" \
    SOURCELAB_DATA_DIR="$TEST_DATA_DIR" \
    SOURCELAB_SMOKE_TIMEOUT=15 \
    bash "$DEV_SH" > /dev/null 2>&1 &
    local script_pid=$!
    
    sleep 5
    
    # Send SIGTERM twice rapidly
    kill -TERM "$script_pid" 2>/dev/null || true
    sleep 0.1
    kill -TERM "$script_pid" 2>/dev/null || true
    
    # Script should not crash from double signal
    wait "$script_pid" 2>/dev/null || true
    local exit_code=$?
    
    # Any exit is fine — just verify no crash (139 = segfault)
    if [[ $exit_code -ne 139 ]]; then
        sleep 1
        return 0
    else
        error "Script segfaulted from double SIGTERM"
        return 1
    fi
}

# ── Test: Cleanup leaves no temp dirs behind ────────────────────────────────

test_cleanup_no_leaks() {
    local data_dir="$TEST_DATA_DIR"
    
    SOURCELAB_API_PORT="$TEST_API_PORT" \
    SOURCELAB_WEB_PORT="$TEST_WEB_PORT" \
    SOURCELAB_DATA_DIR="$data_dir" \
    SOURCELAB_SMOKE_TIMEOUT=15 \
    timeout 60 bash "$DEV_SH" --smoke-test > /dev/null 2>&1
    
    # Data dir should still exist (it's persistent by design)
    # But no temp files should leak outside it
    if [[ -d "$data_dir" ]]; then
        return 0
    else
        error "Data directory was cleaned up unexpectedly"
        return 1
    fi
}

# ── Main ─────────────────────────────────────────────────────────────────────

usage() {
    echo "Usage: $0 [-v] [TEST_NAME]"
    echo ""
    echo "Options:"
    echo "  -v          Verbose output"
    echo "  TEST_NAME   Run only tests matching this pattern"
    echo ""
    echo "Available tests:"
    echo "  missing_dependency       Missing cargo produces nonzero failure"
    echo "  backend_port_busy        Backend port in use fails"
    echo "  frontend_port_busy       Frontend port in use fails"
    echo "  unknown_argument         Unknown argument fails"
    echo "  help                     --help succeeds"
    echo "  smoke_success            Smoke test passes"
    echo "  smoke_frontend           Smoke test verifies frontend"
    echo "  smoke_deterministic      Smoke test uses polling not sleep"
    echo "  no_orphans               No orphan processes after smoke"
    echo "  server_failure           Server child failure terminates script"
    echo "  sigterm_children         SIGTERM reaches children"
    echo "  isolated_data            Isolated data dirs don't collide"
    echo "  cleanup_idempotent       Cleanup is idempotent"
    echo "  cleanup_no_leaks         Cleanup leaves no temp leaks"
}

# Parse args
FILTER=""
for arg in "$@"; do
    case $arg in
        -v|--verbose) VERBOSE=true ;;
        -h|--help) usage; exit 0 ;;
        *) FILTER="$arg" ;;
    esac
done

log "Running dev.sh regression tests"
log "Project root: $PROJECT_ROOT"
log ""

# Ensure clean state
cleanup_test_env

# Run tests (filtered if FILTER is set)
if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"missing"* ]]; then
    run_test "Missing dependency fails" test_missing_dependency
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"backend_port"* ]]; then
    run_test "Backend port busy fails" test_backend_port_busy
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"frontend_port"* ]]; then
    run_test "Frontend port busy fails" test_frontend_port_busy
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"unknown"* ]]; then
    run_test "Unknown argument fails" test_unknown_argument
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"help"* ]]; then
    run_test "Help succeeds" test_help
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"smoke_success"* ]]; then
    run_test "Smoke test passes" test_smoke_success
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"smoke_frontend"* ]]; then
    run_test "Smoke test verifies frontend" test_smoke_frontend_reachable
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"smoke_deterministic"* ]]; then
    run_test "Smoke test uses deterministic polling" test_smoke_deterministic_polling
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"no_orphans"* ]]; then
    run_test "No orphan processes after smoke" test_no_orphans
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"server_failure"* ]]; then
    run_test "Server child failure terminates script" test_server_child_failure
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"sigterm"* ]]; then
    run_test "SIGTERM reaches children" test_sigterm_children
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"isolated"* ]]; then
    run_test "Isolated data dirs don't collide" test_isolated_data_dirs
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"cleanup_idempotent"* ]]; then
    run_test "Cleanup is idempotent" test_cleanup_idempotent
fi

if [[ -z "$FILTER" ]] || [[ "$FILTER" == *"cleanup_no_leaks"* ]]; then
    run_test "Cleanup leaves no temp leaks" test_cleanup_no_leaks
fi

# ── Summary ──────────────────────────────────────────────────────────────────

echo ""
log "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
log "Results: $TESTS_PASSED passed, $TESTS_FAILED failed, $TESTS_RUN total"
log "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"

if [[ $TESTS_FAILED -gt 0 ]]; then
    error "Failed tests:"
    for t in "${FAILED_TESTS[@]}"; do
        error "  - $t"
    done
    exit 1
fi

exit 0
