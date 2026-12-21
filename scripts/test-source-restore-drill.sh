#!/usr/bin/env bash
# Test an offline SourceLab upgrade from a real earlier commit. No host data
# or credentials are accepted; the Go fixture supplies isolated loopback state.
set -euo pipefail
umask 077
case "$#:${1:-}" in
  0:|3:--stage-lore) ;;
  *) printf 'Usage: %s [--stage-lore <amd64|arm64> <absolute-stage-dir>]\n' "$0" >&2; exit 2 ;;
esac
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# SourceLab just before the web session-at-rest conversion. Retain this binary
# and its session-storage assertion when adding the native version upgrade.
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
git archive "$baseline" config/lore.version scripts/lore-version.sh | tar -xf - -C "$work/baseline"
old_pin="$("$work/baseline/scripts/lore-version.sh")"
new_pin="$(scripts/lore-version.sh)"

if [[ "${1:-}" == --stage-lore ]]; then
  arch="$2"
  stage="$3"
  if [[ "$stage" != /* || ( "$arch" != amd64 && "$arch" != arm64 ) ]]; then
    echo "Use amd64 or arm64 and an absolute, new Lore staging directory." >&2
    exit 2
  fi

  if [[ "$old_pin" != "$new_pin" ]]; then
    archives_reference="$baseline"
    if ! git cat-file -e "$baseline:scripts/lore-release-archives.sh" 2>/dev/null; then
      # The earliest fixture predates the archive installer. Use SourceLab's
      # reviewed 0.15.0 checksum installer from a pinned later ancestor.
      archives_reference=7c57e451af69400407684c6897b0c1d81c6f3730
    fi
    git merge-base --is-ancestor "$archives_reference" "$head"
    mkdir "$work/old-archives-source"
    git archive "$archives_reference" config/lore.version scripts/lore-version.sh scripts/lore-release-archives.sh |
      tar -xf - -C "$work/old-archives-source"
    if [[ "$("$work/old-archives-source/scripts/lore-version.sh")" != "$old_pin" ]]; then
      echo "The historical checksum installer does not match the baseline Lore pin $old_pin." >&2
      exit 2
    fi
  fi
  mkdir -- "$stage"
  install_pair() {
    local installer="$1" target="$2"
    "$installer" download "$arch" "$target/archives"
    "$installer" install "$arch" "$target/archives" "$target/bin"
  }
  install_pair scripts/lore-release-archives.sh "$stage/current"
  if [[ "$old_pin" == "$new_pin" ]]; then
    # Same-version application upgrades still use one verified stock pair.
    ln -s current "$stage/baseline"
  else
    install_pair "$work/old-archives-source/scripts/lore-release-archives.sh" "$stage/baseline"
  fi
  printf 'Staged official checksum-verified Lore: baseline %s; current %s\n' "$old_pin" "$new_pin"
  exit 0
fi

: "${SOURCELAB_TEST_LORE:?Use an absolute path to the current official Lore CLI}"
: "${SOURCELAB_TEST_LORESERVER:?Use an absolute path to the matching current official loreserver}"
baseline_cli="${SOURCELAB_DRILL_BASELINE_LORE:-}"
baseline_server="${SOURCELAB_DRILL_BASELINE_LORESERVER:-}"
if [[ -z "$baseline_cli" && -z "$baseline_server" && "$old_pin" == "$new_pin" ]]; then
  baseline_cli="$SOURCELAB_TEST_LORE"
  baseline_server="$SOURCELAB_TEST_LORESERVER"
fi
if [[ -z "$baseline_cli" || -z "$baseline_server" ]]; then
  echo "Provide matching baseline binaries with SOURCELAB_DRILL_BASELINE_LORE and SOURCELAB_DRILL_BASELINE_LORESERVER (expected $old_pin)." >&2
  exit 2
fi
check_binary() {
  local role="$1" file="$2" name="$3" pin="$4" version actual extra
  if [[ "$file" != /* || ! -x "$file" ]] || ! version="$("$file" --version)"; then
    echo "$role requires the absolute official $name $pin executable." >&2
    exit 2
  fi
  read -r actual version extra <<< "$version"
  if [[ "$actual" != "$name" || "${version%%+*}" != "$pin" || -n "$extra" ]]; then
    echo "$role requires official $name $pin; the supplied executable reports another tool or release." >&2
    exit 2
  fi
}
check_binary "Baseline" "$baseline_cli" lore "$old_pin"
check_binary "Baseline" "$baseline_server" loreserver "$old_pin"
check_binary "Current" "$SOURCELAB_TEST_LORE" lore "$new_pin"
check_binary "Current" "$SOURCELAB_TEST_LORESERVER" loreserver "$new_pin"

git archive "$baseline" | tar -xf - -C "$work/baseline"
printf 'Drilling baseline %s (Lore %s) → current checkout %s (Lore %s)\n' "$baseline" "$old_pin" "$head" "$new_pin"
(cd "$work/baseline" && go build -buildvcs=false -o "$work/sourcelab-old" ./cmd/sourcelab)
go build -buildvcs=false -o "$work/sourcelab-new" ./cmd/sourcelab
log="$work/restore-drill.log"
SOURCELAB_DRILL_OLD="$work/sourcelab-old" SOURCELAB_DRILL_NEW="$work/sourcelab-new" \
  SOURCELAB_DRILL_BASELINE_LORE="$baseline_cli" SOURCELAB_DRILL_BASELINE_LORESERVER="$baseline_server" \
  SOURCELAB_DRILL_BASELINE_LORE_VERSION="$old_pin" \
  go test -timeout=4m -count=1 -v ./cmd/sourcelab -run '^TestOfflineSourceLabUpgradeRestoreDrill$' | tee "$log"
# go test can exit successfully with a skipped test or no matches.
if ! grep -Eq '^--- PASS: TestOfflineSourceLabUpgradeRestoreDrill \([0-9.]+s\)$' "$log"; then
  echo "The offline restore drill did not run and pass." >&2
  exit 1
fi
if ! proof="$(grep -E 'historical pin [0-9a-f]{64} and separately preserved head [0-9a-f]{64}; recovered SHA-256 [0-9a-f]{64}; upgraded revision [0-9a-f]{64}; unchanged rollback archive SHA-256 [0-9a-f]{64}$' "$log")"; then
  echo "The offline restore drill did not report the required history, write, and archive evidence." >&2
  exit 1
fi
printf 'Restore drill evidence: historical pin %s\n' "${proof#*historical pin }"

if ! application="$(grep -E 'SQLite restore canaries: .*package SHA-256 [0-9a-f]{64}; 4/4 acknowledged application records recovered; .*shutdown to verified read/write reopening .+$' "$log")"; then
  echo "The SQLite restore drill did not report its application data and timing evidence." >&2
  exit 1
fi
printf 'Restore drill evidence: %s\n' "${application#*SQLite restore canaries: }"

if ! artifact="$(grep -E 'SQLite current-format recovery: verified private pinned CI artifact SHA-256 [0-9a-f]{64}; unchanged archive SHA-256 [0-9a-f]{64}$' "$log")"; then
  echo "The current-format SQLite restore did not verify its pinned CI artifact." >&2
  exit 1
fi
printf 'Restore drill evidence: %s\n' "${artifact#*SQLite current-format recovery: }"

if ! mirror="$(grep -E 'SQLite restored Git mirror: original mapping published a new Git LFS object, verified pointer and exact bytes SHA-256 [0-9a-f]{64}$' "$log")" || ! grep -q 'verified clean rollback using the historical binary' "$log"; then
  echo "The restore drill did not verify its restored Git/LFS mapping and untouched-archive rollback." >&2
  exit 1
fi
printf 'Restore drill evidence: restored Git/LFS %s; original archive reopened on historical binary\n' "${mirror#*SQLite restored Git mirror: }"
