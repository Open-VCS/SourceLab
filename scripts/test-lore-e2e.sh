#!/usr/bin/env bash
# Run the host-side native Lore E2E lane against the official binaries pinned
# by config/lore.version. The lane starts a real VersionLab server with a
# generated TLS CA, then drives the stock `lore` CLI for discovery, PAT login,
# clone/push/pull, and read-only scope enforcement.
#
# Usage:
#   scripts/test-lore-e2e.sh [path-to-lore] [path-to-loreserver]
#
# Resolution order for each binary:
#   1. positional argument
#   2. VERSIONLAB_TEST_LORE / VERSIONLAB_TEST_LORESERVER
#   3. `lore` / `loreserver` on PATH
#
# Override the Go test selection with VERSIONLAB_E2E_RUN (a -run regexp).
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
expected_version="$("${repo_root}/scripts/lore-version.sh")"

resolve_binary() {
  local positional="$1" env_name="$2" env_value="$3" name="$4"
  local binary="${positional:-${env_value:-}}"
  if [[ -z "${binary}" ]]; then
    binary="$(command -v "${name}" || true)"
  fi
  if [[ -z "${binary}" ]]; then
    printf 'error: no %s found; pass a path or set %s\n' "${name}" "${env_name}" >&2
    printf 'error: expected: scripts/test-lore-e2e.sh <lore> <loreserver>\n' >&2
    exit 1
  fi
  if [[ ! -x "${binary}" ]]; then
    printf 'error: %s is not executable: %s\n' "${name}" "${binary}" >&2
    exit 1
  fi
  printf '%s\n' "$(cd "$(dirname "${binary}")" && pwd)/$(basename "${binary}")"
}

lore_bin="$(resolve_binary "${1:-}" VERSIONLAB_TEST_LORE "${VERSIONLAB_TEST_LORE:-}" lore)"
loreserver_bin="$(resolve_binary "${2:-}" VERSIONLAB_TEST_LORESERVER "${VERSIONLAB_TEST_LORESERVER:-}" loreserver)"

lore_version="$("${lore_bin}" --version)"
case "${lore_version}" in
  "lore ${expected_version}" | "lore ${expected_version}+"*) ;;
  *)
    printf 'error: expected official Lore v%s, got: %s\n' "${expected_version}" "${lore_version}" >&2
    exit 1
    ;;
esac

loreserver_version="$("${loreserver_bin}" --version)"
case "${loreserver_version}" in
  "loreserver ${expected_version}" | "loreserver ${expected_version}+"*) ;;
  *)
    printf 'error: expected official loreserver v%s, got: %s\n' "${expected_version}" "${loreserver_version}" >&2
    exit 1
    ;;
esac

printf 'Using %s (%s)\n' "${lore_bin}" "${lore_version}" >&2
printf 'Using %s (%s)\n' "${loreserver_bin}" "${loreserver_version}" >&2

# The lane is entirely loopback. Never let an ambient CI proxy intercept the
# local auth and TLS endpoints.
export NO_PROXY="localhost,127.0.0.1,::1,${NO_PROXY:-}"
export no_proxy="${NO_PROXY}"
export VERSIONLAB_TEST_LORE="${lore_bin}"
export VERSIONLAB_TEST_LORESERVER="${loreserver_bin}"

cd "${repo_root}"
go test -count=1 -v ./cmd/versionlab \
  -run "${VERSIONLAB_E2E_RUN:-^TestOfficialLoreTLSDiscoveryPATClonePushAndScope$}"
