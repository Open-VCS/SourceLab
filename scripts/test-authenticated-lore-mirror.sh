#!/usr/bin/env bash
# Proves the native credential boundary on two disposable SourceLab servers.
set -euo pipefail
if [[ -z ${SOURCELAB_TEST_LORE:-} || -z ${SOURCELAB_TEST_LORESERVER:-} ]]; then
  echo 'SKIP: set SOURCELAB_TEST_LORE and SOURCELAB_TEST_LORESERVER to official v0.15.0 binaries'
  exit 0
fi
cd "$(dirname "${BASH_SOURCE[0]}")/.."
go test -count=1 -v ./cmd/sourcelab -run '^TestAuthenticatedLoreSnapshotMirrorBoundary$'
