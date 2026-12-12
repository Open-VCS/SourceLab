#!/bin/sh
# Print the official Lore release version pinned by config/lore.version.
set -eu

repo_root="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
pin_file="$repo_root/config/lore.version"
# The archive allowlist uses stable MAJOR.MINOR.PATCH release tags. Reject
# split versions rather than collapsing whitespace into a different version.
if ! LC_ALL=C awk '
    NR == 1 {
        sub(/^[[:space:]]+/, "")
        sub(/[[:space:]]+$/, "")
        if ($0 ~ /^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$/) version = $0
    }
    END {
        if (NR != 1 || version == "") exit 1
        print version
    }
' "$pin_file"; then
    printf 'error: config/lore.version must contain one stable Lore release version (MAJOR.MINOR.PATCH)\n' >&2
    exit 1
fi
