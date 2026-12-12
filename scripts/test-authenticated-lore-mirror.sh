#!/usr/bin/env bash
# Proves the native credential boundary on two disposable VersionLab servers.
set -euo pipefail
if [[ -z ${VERSIONLAB_TEST_LORE:-} || -z ${VERSIONLAB_TEST_LORESERVER:-} ]]; then
  echo 'SKIP: set VERSIONLAB_TEST_LORE and VERSIONLAB_TEST_LORESERVER to official v0.15.0 binaries'
  exit 0
fi
cd "$(dirname "${BASH_SOURCE[0]}")/.."
go test -count=1 -v ./cmd/versionlab -run '^TestAuthenticatedLoreSnapshotMirrorBoundary$'
