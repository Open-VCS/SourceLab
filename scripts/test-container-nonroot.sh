#!/usr/bin/env bash
# Smoke test the real server image without supplying a user override.
set -euo pipefail

image=${1:?pass the local SourceLab image}
work=$(mktemp -d)
volume="sourcelab-nonroot-${RANDOM}-$$"
container="$volume"
cleanup() {
  if [[ ${1:-0} != 0 ]]; then docker logs "$container" >&2 || true; fi
  docker rm -f "$container" >/dev/null 2>&1 || true
  docker volume rm "$volume" >/dev/null 2>&1 || true
  if [[ -d $work/data ]]; then sudo chown -R "$(id -u):$(id -g)" "$work/data"; fi
  rm -rf -- "$work"
}
trap 'cleanup "$?"' EXIT

test "$(docker image inspect --format '{{.Config.User}}' "$image")" = "10001:10001"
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

docker volume create "$volume" >/dev/null
start "type=volume,source=$volume,target=/data"
docker exec "$container" sh -ec 'printf retained >/data/persistence-probe'
docker rm -f "$container" >/dev/null
start "type=volume,source=$volume,target=/data"
test "$(docker exec "$container" cat /data/persistence-probe)" = retained
docker rm -f "$container" >/dev/null

# Model a pre-existing host bind mount after the documented one-time host change.
# The application still runs as its image user rather than repairing ownership.
mkdir "$work/data"
printf 'before-upgrade\n' >"$work/data/persistence-probe"
sudo chown -R 10001:10001 "$work/data"
start "type=bind,source=$work/data,target=/data"
test "$(docker exec "$container" cat /data/persistence-probe)" = before-upgrade
