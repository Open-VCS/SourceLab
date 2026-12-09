#!/usr/bin/env bash
# A bounded stock-Lore/SourceLab check. All addresses and credentials are
# generated inside the disposable test; it cannot point at a live instance.
set -euo pipefail
: "${SOURCELAB_TEST_LORE:?Set an absolute path to the pinned official Lore CLI}"
: "${SOURCELAB_TEST_LORESERVER:?Set an absolute path to the pinned official loreserver}"
for binary in "$SOURCELAB_TEST_LORE" "$SOURCELAB_TEST_LORESERVER"; do
  if [[ "$binary" != /* || ! -x "$binary" ]]; then
    echo "Lore tools must be absolute executable paths." >&2
    exit 2
  fi
done
cd "$(dirname "${BASH_SOURCE[0]}")/.."
printf 'SourceLab checkout: %s\n' "$(git rev-parse HEAD)"
go version
SOURCELAB_TEST_NAVIGATION=1 go test -timeout=8m -count=1 -v ./cmd/sourcelab -run '^TestStockLoreSourceNavigationBenchmark$'
