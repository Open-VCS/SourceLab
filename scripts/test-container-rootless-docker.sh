#!/usr/bin/env bash
# Run on a disposable CI host after the subordinate UID/GID prerequisites.
set -euo pipefail
image=${1:?pass the local VersionLab image}
test "$(id -u)" != 0
work=$(mktemp -d)
export XDG_RUNTIME_DIR="$work/runtime"
mkdir -m 0700 "$XDG_RUNTIME_DIR"
docker_host="unix://$XDG_RUNTIME_DIR/docker.sock"
# The CI user has no delegated systemd session. Rootless Docker uses no
# cgroup management when the systemd driver is not selected.
dockerd-rootless.sh --host "$docker_host" --data-root "$work/engine" --exec-opt native.cgroupdriver=cgroupfs \
  --exec-root "$work/exec" --pidfile "$work/docker.pid" --bridge=none --iptables=false \
  >"$work/daemon.log" 2>&1 &
daemon_pid=$!
cleanup() {
  if [[ ${1:-0} != 0 ]]; then
    cat "$work/daemon.log" >&2 || true
  fi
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
docker image save "$image" | DOCKER_HOST="$docker_host" docker image load
DOCKER_HOST="$docker_host" bash "$(dirname "${BASH_SOURCE[0]}")/test-container-nonroot.sh" "$image" rootless-docker
