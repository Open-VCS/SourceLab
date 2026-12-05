#!/usr/bin/env bash
# Print the official Lore version pinned by config/lore.version.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
version="$(tr -d '[:space:]' < "${repo_root}/config/lore.version")"
if [[ -z "${version}" ]]; then
  printf 'error: config/lore.version is empty\n' >&2
  exit 1
fi
printf '%s\n' "${version}"
