#!/usr/bin/env bash
# Test an offline VersionLab upgrade from a real earlier commit. No host data
# or credentials are accepted; the Go fixture supplies isolated loopback state.
set -euo pipefail
umask 077
: "${VERSIONLAB_TEST_LORE:?Use an absolute path to the official Lore CLI pinned by config/lore.version}"
: "${VERSIONLAB_TEST_LORESERVER:?Use an absolute path to the matching official loreserver}"
for binary in "$VERSIONLAB_TEST_LORE" "$VERSIONLAB_TEST_LORESERVER"; do
  if [[ "$binary" != /* || ! -x "$binary" ]]; then
    echo "The official Lore executables must be absolute executable paths." >&2
    exit 2
  fi
done
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# Dev just before the web session-at-rest conversion, on the same Lore release.
reference="${VERSIONLAB_DRILL_BASELINE:-1d01915e8c9bbb2ca0025ff68d59cffc0dabf615}"
baseline="$(git rev-parse --verify --end-of-options "${reference}^{commit}")"
head="$(git rev-parse HEAD)"
if [[ "$baseline" == "$head" ]] || ! git merge-base --is-ancestor "$baseline" "$head"; then
  echo "Choose an earlier baseline commit in the current checkout's history." >&2
  exit 2
fi
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
mkdir "$work/baseline"
git archive "$baseline" | tar -xf - -C "$work/baseline"
if ! cmp -s "$work/baseline/config/lore.version" config/lore.version; then
  echo "This drill requires old and new VersionLab to pin the same official Lore release." >&2
  exit 2
fi
printf 'Drilling baseline %s → current checkout at %s\n' "$baseline" "$head"
(cd "$work/baseline"
  command_dir=./cmd/versionlab
  if [[ ! -d "$command_dir" ]]; then command_dir=./cmd/sourcelab; fi
  go build -buildvcs=false -o "$work/versionlab-old" "$command_dir"
)
go build -buildvcs=false -o "$work/versionlab-new" ./cmd/versionlab
VERSIONLAB_DRILL_OLD="$work/versionlab-old" VERSIONLAB_DRILL_NEW="$work/versionlab-new" \
  go test -timeout=4m -count=1 -v ./cmd/versionlab -run '^TestOfflineVersionLabUpgradeRestoreDrill$'
