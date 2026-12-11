#!/usr/bin/env bash
# Smoke test the real server image without supplying a user override.
set -euo pipefail

image=${1:?pass the local SourceLab image}
legacy=${2:?pass the pinned pre-upgrade SourceLab image}
older=${3:?pass the second published pre-upgrade SourceLab image}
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
  for dir in "$work/fresh" "$work/data" "$work/custom-home"; do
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
  local mount=$1 uid=$2 gid=$3 home=$4
  shift 4
  docker run -d --name "$container" --env "SOURCELAB_PUBLIC_URL=$origin" --mount "$mount" "$@" "$image"
  wait_ready
  docker exec "$container" sh -ec '
    test "$(id -u):$(id -g)" = "$1:$2"
    test "$HOME" = "$3"
    test -w "$HOME"
    test "$(stat -c "%u:%g %a" "$HOME")" = "$1:$2 700"
    test -r /data/sourcelab.toml
    test ! -w /usr/local/bin/sourcelab
    source_process=0
    lore_process=0
    for process in /proc/[0-9]*; do
      name=$(cat "$process/comm" 2>/dev/null) || continue
      case "$name" in
        sourcelab|loreserver)
          test "$(awk '\''$1 == "Uid:" {print $3}'\'' "$process/status")" = "$1"
          if [ "$name" = sourcelab ]; then source_process=1; else lore_process=1; fi ;;
      esac
    done
    test "$source_process:$lore_process" = 1:1
  ' -- "$uid" "$gid" "$home"
}

# Fresh installation and restart with the image default identity.
mkdir "$work/fresh"
printf "before-start\n" >"$work/fresh/persistence-probe"
sudo chown -R 10001:10001 "$work/fresh"
mount="type=bind,source=$work/fresh,target=/data"
start "$mount" 10001 10001 /home/sourcelab
test "$(docker exec "$container" cat /data/persistence-probe)" = before-start
docker exec "$container" sh -ec 'printf retained >/data/restart-probe'
docker stop --time 20 "$container" >/dev/null
docker rm "$container" >/dev/null
start "$mount" 10001 10001 /home/sourcelab
test "$(docker exec "$container" cat /data/restart-probe)" = retained
docker stop --time 20 "$container" >/dev/null
docker rm "$container" >/dev/null

migrate() {
  local bind=$1
  shift
  docker run --rm --network none --read-only --user 0:0 --no-healthcheck --cap-drop ALL \
    --cap-add DAC_OVERRIDE --cap-add FOWNER --security-opt no-new-privileges \
    --mount "$bind,bind-recursive=disabled" "$image" migrate-data "$@"
}

verify_upgrade() {
  local old_image=$1 uid=$2 gid=$3 home=$4 mount checksum after identity error
  shift 4
  local -a opts=("$@")
  # Model the original rootful Docker host directory. The historical image,
  # not the fixture, creates config, database, repositories and TLS files.
  sudo install -d -m 0755 -o 0 -g 0 "$work/data"
  mount="type=bind,source=$work/data,target=/data"
  docker run -d --name "$container" --env "SOURCELAB_PUBLIC_URL=$origin" --mount "$mount" "$old_image"
  wait_ready
  test "$(docker exec "$container" id -u)" = 0
  fixture_seed
  docker exec "$container" sh -ec 'umask 077; printf retained >/data/private-persistent-probe'
  docker stop --time 20 "$container" >/dev/null
  docker rm "$container" >/dev/null

  local config="$work/data/sourcelab.toml" db="$work/data/sourcelab.db" probe="$work/data/private-persistent-probe"
  local auth_key="$work/data/lore/internal-tls/ca.key" native_ca="$work/data/lore/tls/ca.crt"
  test "$(sudo stat -c '%u:%g %a' "$config")" = "0:0 600"
  checksum=$(sudo sha256sum "$config" "$db" "$probe" "$auth_key" "$native_ca")
  identity=$(sudo stat -c '%u:%g:%i' "$config" "$db" "$probe")

  if timeout 25 docker run --name "$container" --env "SOURCELAB_PUBLIC_URL=$origin" \
      --mount "$mount" "${opts[@]}" "$image" >"$work/broken.log" 2>&1; then
    echo 'Expected startup with the original root-only config to fail before migration.' >&2
    exit 1
  fi
  grep -Fq 'sourcelab.toml: permission denied' "$work/broken.log"
  docker rm "$container" >/dev/null

  if error=$(docker run --rm --network none --user 0:0 --mount "$mount" "$image" 2>&1); then return 1; fi
  grep -Fq 'run as a non-root UID' <<<"$error"
  if error=$(migrate "$mount" 2>&1); then return 1; fi
  grep -Fq 'expected --check or --apply' <<<"$error"
  migrate "$mount,readonly" --check --uid "$uid"
  test "$(sudo stat -c '%a' "$config")" = 600
  if error=$(migrate "$mount" --apply --uid 0 2>&1); then return 1; fi
  grep -Fq 'target UID must be' <<<"$error"
  sudo ln "$config" "$work/outside-hardlink"
  if error=$(migrate "$mount" --apply --uid "$uid" 2>&1); then return 1; fi
  grep -Fq 'multiply linked regular file' <<<"$error"
  test "$(sudo stat -c '%a' "$config")" = 600
  sudo rm "$work/outside-hardlink"
  sudo ln -s /outside "$work/data/outside-link"

  migrate "$mount" --apply --uid "$uid"
  migrate "$mount" --apply --uid "$uid"
  after=$(sudo sha256sum "$config" "$db" "$probe" "$auth_key" "$native_ca")
  test "$after" = "$checksum"
  test "$(sudo stat -c '%u:%g:%i' "$config" "$db" "$probe")" = "$identity"
  docker run --rm --user 10002:10002 --entrypoint sh --mount "$mount" "$image" -ec \
    'test ! -r /data/sourcelab.toml; test ! -r /data/private-persistent-probe'

  # Both the first boot and ordinary replacement must work without rerunning migration.
  for _ in 1 2; do
    start "$mount" "$uid" "$gid" "$home" "${opts[@]}"
    fixture_verify
    test "$(docker exec "$container" cat /data/private-persistent-probe)" = retained
    docker stop --time 20 "$container" >/dev/null
    docker rm "$container" >/dev/null
  done
  grep -F -x "$(sudo sha256sum "$native_ca")" <<<"$checksum" >/dev/null
  grep -F -x "$(sudo sha256sum "$auth_key")" <<<"$checksum" >/dev/null
  sudo rm -rf "$work/data"
}

verify_upgrade "$legacy" 10001 10001 /home/sourcelab
sudo install -d -m 0700 -o 10003 -g 10004 "$work/custom-home"
verify_upgrade "$older" 10003 10004 /home/custom --user 10003:10004 --env HOME=/home/custom \
  --mount "type=bind,source=$work/custom-home,target=/home/custom"
