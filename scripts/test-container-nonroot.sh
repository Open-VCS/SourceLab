#!/usr/bin/env bash
# Smoke test the real server image without supplying a user override.
set -euo pipefail

image=${1:?pass the local SourceLab image}
work=$(mktemp -d)
container="sourcelab-nonroot-${RANDOM}-$$"
cleanup() {
  if [[ ${1:-0} != 0 ]]; then docker logs "$container" >&2 || true; fi
  docker rm -f "$container" >/dev/null 2>&1 || true
  if [[ -d $work/data ]]; then sudo chown -R "$(id -u):$(id -g)" "$work/data"; fi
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
  docker run -d --name "$container" --mount "$1" "$image"
  wait_ready
  docker exec "$container" sh -ec '
    test "$(id -u):$(id -g)" = 10001:10001
    test "$(stat -c "%u:%g" /data/sourcelab.toml)" = 10001:10001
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
