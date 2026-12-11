#!/usr/bin/env bash
# Run on a disposable CI host after the subordinate UID/GID prerequisites.
set -euo pipefail
image=${1:?pass the local SourceLab image}
legacy=${2:?pass the pinned pre-upgrade SourceLab image}
engine=docker
origin=http://localhost:8080
container="sourcelab-rootless-docker-$$"
# shellcheck source=scripts/test-container-upgrade-fixture.sh
source "$(dirname "${BASH_SOURCE[0]}")/test-container-upgrade-fixture.sh"

test "$(id -u)" != 0
work=$(mktemp -d)
export XDG_RUNTIME_DIR="$work/runtime"
mkdir -m 0700 "$XDG_RUNTIME_DIR" "$work/data"
docker_host="unix://$XDG_RUNTIME_DIR/docker.sock"
# The CI user has no delegated systemd session. Rootless Docker uses no
# cgroup management when the systemd driver is not selected.
dockerd-rootless.sh --host "$docker_host" --data-root "$work/engine" --exec-opt native.cgroupdriver=cgroupfs \
  --exec-root "$work/exec" --pidfile "$work/docker.pid" --bridge=none --iptables=false \
  >"$work/daemon.log" 2>&1 &
daemon_pid=$!
cleanup() {
  if [[ ${1:-0} != 0 ]]; then
    DOCKER_HOST="$docker_host" docker logs "$container" >&2 || true
    cat "$work/daemon.log" >&2 || true
  fi
  DOCKER_HOST="$docker_host" docker rm -f "$container" >/dev/null 2>&1 || true
  kill "$daemon_pid" 2>/dev/null || true
  wait "$daemon_pid" 2>/dev/null || true
  # The remaining private fixture files are on the disposable CI worker.
}
trap 'cleanup "$?"' EXIT
for _ in {1..40}; do
  if DOCKER_HOST="$docker_host" docker info >/dev/null 2>&1; then break; fi
  kill -0 "$daemon_pid"
  sleep 1
done
DOCKER_HOST="$docker_host" docker info --format '{{json .SecurityOptions}}' | grep -Fq rootless
docker image save "$image" "$legacy" | DOCKER_HOST="$docker_host" docker image load
export DOCKER_HOST="$docker_host"
bind="type=bind,src=$work/data,dst=/data"

start() {
  docker run -d --network none --security-opt no-new-privileges --name "$container" --mount "$bind" "$1"
  for _ in {1..60}; do
    if docker exec "$container" sourcelab healthcheck --ready; then return; fi
    if [[ $(docker inspect --format '{{.State.Running}}' "$container") != true ]]; then return 1; fi
    sleep 2
  done
  return 1
}
stop() {
  docker stop --time 20 "$container" >/dev/null
  docker rm "$container" >/dev/null
}
start "$legacy"
test "$(docker exec "$container" id -u)" = 0
fixture_seed
stop
test "$(stat -c '%u:%a' "$work/data/sourcelab.toml")" = "$(id -u):600"
if start "$image" >"$work/denied.log" 2>&1; then
  echo 'Expected the non-root server to reject the original private mount.' >&2
  exit 1
fi
docker logs "$container" 2>&1 | grep -F 'sourcelab.toml: permission denied'
docker rm "$container" >/dev/null
migrate() {
  docker run --rm --network none --read-only --user 0:0 --no-healthcheck --cap-drop ALL \
    --cap-add DAC_OVERRIDE --cap-add FOWNER --security-opt no-new-privileges \
    --mount "$bind,bind-recursive=disabled${MIGRATION_READONLY:-}" "$image" migrate-data "$@"
}
MIGRATION_READONLY=,readonly migrate --check
migrate --apply
migrate --apply
start "$image"
docker exec "$container" sh -ec 'test "$(id -u):$(id -g)" = 10001:10001; test "$HOME" = /home/sourcelab'
fixture_verify
stop
start "$image"
fixture_verify
stop
