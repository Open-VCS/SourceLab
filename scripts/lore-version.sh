#!/usr/bin/env bash
# Print the official Lore version pinned by internal/loreserver.DefaultExpectedVersion.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
version="$(grep -o 'DefaultExpectedVersion = "[^"]*"' "${repo_root}/internal/loreserver/config.go" | cut -d'"' -f2)"
if [[ -z "${version}" ]]; then
  printf 'error: could not read DefaultExpectedVersion from internal/loreserver/config.go\n' >&2
  exit 1
fi
printf '%s\n' "${version}"
