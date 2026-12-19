#!/usr/bin/env bash
# Run the Go integration tests against the official Lore CLI pinned by
# config/lore.version.
#
# Usage:
#   scripts/test-go-lore.sh [--with-server] [path-to-lore]
#   --with-server also runs the server, permission and repository API packages
#   in the same Go invocation. Requires SOURCELAB_TEST_LORESERVER.
#
# Resolution order:
#   1. positional argument
#   2. SOURCELAB_TEST_LORE
#   3. a `lore` binary on PATH
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
expected_version="$("${repo_root}/scripts/lore-version.sh")"

packages=(./internal/lore ./cmd/sourcelab)
if [[ "${1:-}" == --with-server ]]; then
  shift
  server_bin="${SOURCELAB_TEST_LORESERVER:-}"
  if [[ ! -f "${server_bin}" || ! -x "${server_bin}" ]]; then
    printf 'error: --with-server requires SOURCELAB_TEST_LORESERVER pointing to an executable\n' >&2
    exit 1
  fi
  # Tests run from their package directories, not the caller's directory.
  SOURCELAB_TEST_LORESERVER="$(cd "$(dirname "${server_bin}")" && pwd)/$(basename "${server_bin}")"
  export SOURCELAB_TEST_LORESERVER
  packages+=(./internal/loreserver ./internal/loreauth ./internal/repoapi)
fi
if (( $# > 1 )); then
  printf 'usage: %s [--with-server] [path-to-lore]\n' "$0" >&2
  exit 2
fi

lore_bin="${1:-${SOURCELAB_TEST_LORE:-}}"
if [[ -z "${lore_bin}" ]]; then
  lore_bin="$(command -v lore || true)"
fi
if [[ -z "${lore_bin}" ]]; then
  printf 'error: no Lore CLI found; pass a path or set SOURCELAB_TEST_LORE\n' >&2
  exit 1
fi
if [[ ! -x "${lore_bin}" ]]; then
  printf 'error: Lore CLI is not executable: %s\n' "${lore_bin}" >&2
  exit 1
fi
lore_bin="$(cd "$(dirname "${lore_bin}")" && pwd)/$(basename "${lore_bin}")"

version="$("${lore_bin}" --version)"
case "${version}" in
  "lore ${expected_version}" | "lore ${expected_version}+"*) ;;
  *)
    printf 'error: expected official Lore v%s, got: %s\n' "${expected_version}" "${version}" >&2
    exit 1
    ;;
esac

printf 'Using %s (%s)\n' "${lore_bin}" "${version}" >&2
cd "${repo_root}"
SOURCELAB_TEST_LORE="${lore_bin}" go test -count=1 -v "${packages[@]}"
