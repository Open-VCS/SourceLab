#!/usr/bin/env bash
# Smoke test the real server image without supplying a user override.
set -euo pipefail

image=${1:?pass the local SourceLab image}
helper=${2:?pass the local data access helper image}
legacy=${3:?pass the pinned pre-upgrade SourceLab image}
work=$(mktemp -d)
engine=docker
origin=https://localhost
# shellcheck source=scripts/test-container-upgrade-fixture.sh
source "$(dirname "${BASH_SOURCE[0]}")/test-container-upgrade-fixture.sh"
container="sourcelab-nonroot-${RANDOM}-$$"
cleanup() {
  if [[ ${1:-0} != 0 ]]; then docker logs "$container" >&2 || true; fi
  docker rm -f "$container" >/dev/null 2>&1 || true
  local dir
  for dir in "$work/fresh" "$work/data"; do
    if [[ -d $dir ]]; then sudo chown -R "$(id -u):$(id -g)" "$dir"; fi
  done
  rm -rf -- "$work"
}
trap 'cleanup "$?"' EXIT

test "$(docker image inspect --format '{{.Config.User}}' "$image")" = "10001:10001"
test "$(docker image inspect --format '{{len .Config.Volumes}}' "$image")" = 0
docker compose config --format json |
  jq -e --arg source "$PWD/data" '.services.sourcelab.volumes | length == 1 and
    .[0].type == "bind" and .[0].source == $source and .[0].target == "/data"' >/dev/null
wait_ready() {
  for _ in {1..60}; do
    if docker exec "$container" sourcelab healthcheck --ready; then return; fi
    if [[ $(docker inspect --format '{{.State.Running}}' "$container") != true ]]; then return 1; fi
    sleep 2
  done
  return 1
}
start() {
  docker run -d --name "$container" --env "SOURCELAB_PUBLIC_URL=$origin" --mount "$1" "$image"
  wait_ready
  docker exec "$container" sh -ec '
    test "$(id -u):$(id -g)" = 10001:10001
    test "$HOME" = /home/sourcelab
    test -w "$HOME"
    test "$(stat -c "%u:%g %a" "$HOME")" = "10001:10001 700"
    test -r /data/sourcelab.toml
    test ! -w /usr/local/bin/sourcelab
    source_process=0
    lore_process=0
    for process in /proc/[0-9]*; do
      name=$(cat "$process/comm" 2>/dev/null) || continue
      case "$name" in
        sourcelab|loreserver)
          test "$(awk '\''$1 == "Uid:" {print $3}'\'' "$process/status")" = 10001
          if [ "$name" = sourcelab ]; then source_process=1; else lore_process=1; fi ;;
      esac
    done
    test "$source_process:$lore_process" = 1:1
  '
}

# Use a host directory, just as the shipped Compose file does.
mkdir "$work/data"
printf 'before-upgrade\n' >"$work/data/persistence-probe"
sudo chown -R 10001:10001 "$work/data"
mount="type=bind,source=$work/data,target=/data"
start "$mount"
test "$(docker exec "$container" cat /data/persistence-probe)" = before-upgrade
docker exec "$container" sh -ec 'printf retained >/data/restart-probe'
docker rm -f "$container" >/dev/null
start "$mount"
test "$(docker exec "$container" cat /data/restart-probe)" = retained


# Seed a different bind directory with the actual previously published image.
docker rm -f "$container" >/dev/null
mv "$work/data" "$work/fresh"
mkdir "$work/data"
sudo chown 0:0 "$work/data"
sudo chmod 0700 "$work/data"
docker run -d --name "$container" --env "SOURCELAB_PUBLIC_URL=$origin" --mount "$mount" "$legacy"
wait_ready
test "$(docker exec "$container" id -u)" = 0
fixture_seed
docker stop --time 20 "$container" >/dev/null
docker rm "$container" >/dev/null
ca_key="$work/data/lore/internal-tls/ca.key"
ca_digest=$(sudo sha256sum "$ca_key")
native_ca_digest=$(sudo sha256sum "$work/data/lore/tls/ca.crt")
config_identity=$(sudo stat -c '%u:%g:%i' "$work/data/sourcelab.toml")
printf 'unrelated\n' >"$work/outside"
sudo ln -s /outside "$work/data/outside-link"

timeout 25 docker run --name "$container" --env "SOURCELAB_PUBLIC_URL=$origin" --mount "$mount" "$image" >"$work/broken.log" 2>&1 && {
  echo 'Expected the old root-owned bind mount to fail before migration.' >&2
  exit 1
}
grep -q 'sourcelab.toml: permission denied' "$work/broken.log"
docker rm "$container" >/dev/null

migrate() {
  docker run --rm --network none --read-only --cap-drop ALL \
    --cap-add DAC_OVERRIDE --cap-add FOWNER --security-opt no-new-privileges \
    --mount "$mount,bind-recursive=disabled" "$helper"
}
migrate
migrate
test "$(sudo stat -c '%u:%g:%i' "$work/data/sourcelab.toml")" = "$config_identity"
test "$(sudo stat -c '%u:%g' "$work/data")" = 0:0
start "$mount"
fixture_verify
test "$(sudo sha256sum "$work/data/lore/tls/ca.crt")" = "$native_ca_digest"
test "$(sudo sha256sum "$ca_key")" = "$ca_digest"
test "$(sudo stat -c '%u:%g %a' "$ca_key")" = '10001:10001 600'
