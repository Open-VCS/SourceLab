#!/usr/bin/env bash
# Run the Go integration tests against the official Lore v0.15.0 CLI.
#
# Usage:
#   scripts/test-go-lore.sh [path-to-lore]
#
# Resolution order:
#   1. positional argument
#   2. SOURCELAB_TEST_LORE
#   3. a `lore` binary on PATH
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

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
  "lore 0.15.0" | "lore 0.15.0+"*) ;;
  *)
    printf 'error: expected official Lore v0.15.0, got: %s\n' "${version}" >&2
    exit 1
    ;;
esac

printf 'Using %s (%s)\n' "${lore_bin}" "${version}" >&2
cd "${repo_root}"
SOURCELAB_TEST_LORE="${lore_bin}" go test -count=1 -v ./internal/lore ./cmd/sourcelab
