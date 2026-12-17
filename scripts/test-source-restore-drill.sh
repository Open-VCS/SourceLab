#!/usr/bin/env bash
# Test an offline SourceLab upgrade from a real earlier commit. No host data
# or credentials are accepted; the Go fixture supplies isolated loopback state.
set -euo pipefail
umask 077
: "${SOURCELAB_TEST_LORE:?Use an absolute path to the official Lore CLI pinned by config/lore.version}"
: "${SOURCELAB_TEST_LORESERVER:?Use an absolute path to the matching official loreserver}"
for binary in "$SOURCELAB_TEST_LORE" "$SOURCELAB_TEST_LORESERVER"; do
  if [[ "$binary" != /* || ! -x "$binary" ]]; then
    echo "The official Lore executables must be absolute executable paths." >&2
    exit 2
  fi
done
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# SourceLab just before the web session-at-rest conversion, on the same Lore release.
reference="${SOURCELAB_DRILL_BASELINE:-b38ebd532b9ed9b51061656c4fa67f5f7bc4805a}"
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
  echo "This drill requires old and new SourceLab to pin the same official Lore release." >&2
  exit 2
fi
printf 'Drilling baseline %s → current checkout at %s\n' "$baseline" "$head"
(cd "$work/baseline" && go build -buildvcs=false -o "$work/sourcelab-old" ./cmd/sourcelab)
go build -buildvcs=false -o "$work/sourcelab-new" ./cmd/sourcelab
log="$work/restore-drill.log"
SOURCELAB_DRILL_OLD="$work/sourcelab-old" SOURCELAB_DRILL_NEW="$work/sourcelab-new" \
  go test -timeout=4m -count=1 -v ./cmd/sourcelab -run '^TestOfflineSourceLabUpgradeRestoreDrill$' | tee "$log"
# go test can exit successfully with a skipped test or no matches.
if ! grep -Eq '^--- PASS: TestOfflineSourceLabUpgradeRestoreDrill \([0-9.]+s\)$' "$log"; then
  echo "The offline restore drill did not run and pass." >&2
  exit 1
fi
if ! proof="$(grep -E 'historical pin [0-9a-f]{64} and separately preserved head [0-9a-f]{64}; recovered SHA-256 [0-9a-f]{64}$' "$log")"; then
  echo "The offline restore drill did not report its recovered revision and byte digest." >&2
  exit 1
fi
printf 'Restore drill evidence: historical pin %s\n' "${proof#*historical pin }"
