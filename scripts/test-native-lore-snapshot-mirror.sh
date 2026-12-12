#!/usr/bin/env bash
# Disposable evidence only. Does not read production configuration or connect to a non-loopback URL.
set -euo pipefail
if [[ -z ${VERSIONLAB_TEST_LORE:-} || -z ${VERSIONLAB_TEST_LORESERVER:-} ]]; then
  echo 'SKIP: set VERSIONLAB_TEST_LORE and VERSIONLAB_TEST_LORESERVER to the pinned official Lore binaries'
  exit 0
fi
for tool in jq python3 mktemp; do command -v "$tool" >/dev/null; done
client=$(realpath "$VERSIONLAB_TEST_LORE")
server=$(realpath "$VERSIONLAB_TEST_LORESERVER")
version=$("$(dirname "${BASH_SOURCE[0]}")/lore-version.sh")
[[ $("$client" --version) = "lore ${version}"* ]]
[[ $("$server" --version) = "loreserver ${version}"* ]]
root=$(mktemp -d "${TMPDIR:-/tmp}/versionlab-native-mirror.XXXXXX")
mkdir "$root/home"
pids=()
cleanup() {
  status=$?
  if (("${#pids[@]}")); then kill "${pids[@]}" 2>/dev/null || true; wait 2>/dev/null || true; fi
  if ((status)); then
    printf 'Disposable native mirror fixture failed. Logs retained: %s\n' "$root" >&2
  else
    rm -rf -- "$root"
  fi
}
trap cleanup EXIT
# Keep all Lore home, configuration, credentials and storage isolated.
sandbox_env=(env -i "PATH=$PATH" "HOME=$root/home" "XDG_CONFIG_HOME=$root/home/config" "XDG_DATA_HOME=$root/home/share")
read -r aport ahport bport bhport < <(python3 - <<'PY'
import socket
sockets = [socket.socket() for _ in range(4)]
for sock in sockets:
    sock.bind(("127.0.0.1", 0))
print(*(sock.getsockname()[1] for sock in sockets))
PY
)
start() {
  local name=$1 port=$2 health=$3
  mkdir -p "$root/$name/config" "$root/$name/run"
  cat > "$root/$name/config/local.toml" <<TOML
[server.grpc]
host = "127.0.0.1"
port = $port
[server.quic]
host = "127.0.0.1"
port = $port
[server.http]
host = "127.0.0.1"
port = $health
[immutable_store]
mode = "local"
[immutable_store.local]
path = "$root/$name/immutable"
[mutable_store]
mode = "local"
[mutable_store.local]
path = "$root/$name/mutable"
TOML
  (cd "$root/$name/run"; exec "${sandbox_env[@]}" "$server" --config "$root/$name/config") > "$root/$name.log" 2>&1 &
  pids+=("$!")
}
start upstream "$aport" "$ahport"
start destination "$bport" "$bhport"
a="lore://127.0.0.1:$aport/mirror-source"
b="lore://127.0.0.1:$bport/mirror-target"
lore() { "${sandbox_env[@]}" "$client" --non-interactive --json "$@"; }
run() {
  local id=$1 folder=$2
  shift 2
  (cd "$folder"; lore "$@") > "$root/$id.jsonl" 2>&1
}
read_field() {
  jq -re --arg tag "$2" --arg key "$3" 'first(inputs | select(.tagName == $tag) | .data[$key])' -n "$root/$1.jsonl"
}
for remote in "$a" "$b"; do
  portname=${remote%/*}
  reachable=false
  for _ in {1..50}; do
    if lore repository list "$portname" > "$root/connect-${portname##*:}.jsonl" 2>&1; then reachable=true; break; fi
    sleep .2
  done
  "$reachable"
done
mkdir "$root/source" "$root/target"
run create-source "$root/source" repository create "$a"
mkdir "$root/source/docs"
printf 'original\n' > "$root/source/docs/guide.txt"
printf 'present only in first snapshot\n' > "$root/source/removed.txt"
run stage-one "$root/source" stage --scan .
run commit-one "$root/source" commit 'Source first revision'
run push-one "$root/source" push
first=$(read_field commit-one revisionCommitRevision revision)
printf 'updated\000binary' > "$root/source/docs/guide.txt"
rm "$root/source/removed.txt"
run stage-two "$root/source" stage --scan .
run commit-two "$root/source" commit 'Source second revision'
run push-two "$root/source" push
second=$(read_field commit-two revisionCommitRevision revision)
[[ "$first" != "$second" ]]
run create-target "$root/target" repository create "$b"

# Copy *known fixture paths* only. A product importer would instead validate a
# pinned manifest, rejecting special/link entries, path aliases and over-budget input.
expected=$(printf '%064d' 0)
for spec in "first:$first" "second:$second"; do
  label=${spec%:*}
  pin=${spec#*:}
  run "clone-source-$label" "$root" clone "$a" "$root/snapshot-$label" --revision "$pin"
  run "prove-pin-$label" "$root/snapshot-$label" --offline history --oneline 1
  [[ $(read_field "prove-pin-$label" revisionHistoryEntry revision) = "$pin" ]]
  run "before-target-$label" "$root/target" --remote branch info main
  [[ $(read_field "before-target-$label" branchInfo latestRemote) = "$expected" ]]

  mkdir -p "$root/target/docs"
  cp "$root/snapshot-$label/docs/guide.txt" "$root/target/docs/guide.txt"
  if [[ "$label" = first ]]; then
    cp "$root/snapshot-$label/removed.txt" "$root/target/removed.txt"
  else
    rm "$root/target/removed.txt"
  fi
  run "stage-target-$label" "$root/target" stage --scan .
  run "commit-target-$label" "$root/target" commit "Snapshot from $pin"
  revision=$(read_field "commit-target-$label" revisionCommitRevision revision)
  [[ "$revision" != "$pin" ]]
  run "push-target-$label" "$root/target" push
  run "after-target-$label" "$root/target" --remote branch info main
  [[ $(read_field "after-target-$label" branchInfo latestRemote) = "$revision" ]]
  expected=$revision
done
run clone-target "$root" clone "$b" "$root/recheck"
cmp "$root/source/docs/guide.txt" "$root/recheck/docs/guide.txt"
[[ ! -e "$root/recheck/removed.txt" ]]
run target-history "$root/recheck" --remote history --oneline 2
[[ $(jq -s '[.[] | select(.tagName == "revisionHistoryEntry")] | length' "$root/target-history.jsonl") = 2 ]]
grep -q "Snapshot from $first" "$root/target-history.jsonl"
grep -q "Snapshot from $second" "$root/target-history.jsonl"

# An unrelated writer moves the destination after the last imported pin. Its
# revision must never be overwritten by a later scheduled snapshot.
run clone-other-writer "$root" clone "$b" "$root/other"
printf 'independent edit\n' > "$root/other/do-not-overwrite.txt"
run stage-other-writer "$root/other" stage do-not-overwrite.txt
run commit-other-writer "$root/other" commit 'Independent destination edit'
run push-other-writer "$root/other" push
moved=$(read_field commit-other-writer revisionCommitRevision revision)
run detect-divergence "$root/target" --remote branch info main
[[ $(read_field detect-divergence branchInfo latestRemote) = "$moved" && "$moved" != "$expected" ]]
# A normal unforced push also rejects this stale local branch; it cannot
# substitute for the explicit expected-head read above.
printf 'stale candidate\n' > "$root/target/not-published.txt"
run stage-stale "$root/target" stage not-published.txt
run commit-stale "$root/target" commit 'Must not publish'
if run push-stale "$root/target" push; then
  echo 'unexpected stock Lore success for a stale unforced push' >&2
  exit 1
fi
run final-target "$root" clone "$b" "$root/final"
cmp "$root/other/do-not-overwrite.txt" "$root/final/do-not-overwrite.txt"
[[ ! -e "$root/final/not-published.txt" ]]
echo 'PASS: two pinned imports, byte/deletion parity, source pin provenance, independent destination history, and divergent-head protection'
