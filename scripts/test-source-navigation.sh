#!/usr/bin/env bash
# A bounded stock-Lore/VersionLab check. All addresses and credentials are
# generated inside the disposable test; it cannot point at a live instance.
set -euo pipefail
: "${VERSIONLAB_TEST_LORE:?Set an absolute path to the pinned official Lore CLI}"
: "${VERSIONLAB_TEST_LORESERVER:?Set an absolute path to the pinned official loreserver}"
for binary in "$VERSIONLAB_TEST_LORE" "$VERSIONLAB_TEST_LORESERVER"; do
  if [[ "$binary" != /* || ! -x "$binary" ]]; then
    echo "Lore tools must be absolute executable paths." >&2
    exit 2
  fi
done
cd "$(dirname "${BASH_SOURCE[0]}")/.."
printf 'VersionLab checkout: %s\n' "$(git rev-parse HEAD)"
go version
VERSIONLAB_TEST_NAVIGATION=1 go test -timeout=8m -count=1 -v ./cmd/versionlab -run '^TestStockLoreSourceNavigationBenchmark$'
