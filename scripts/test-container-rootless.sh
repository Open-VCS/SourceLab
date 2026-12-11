#!/usr/bin/env bash
set -euo pipefail

image=${1:?pass the local Docker SourceLab image}
legacy=${2:?pass the pinned pre-upgrade SourceLab image}
work=$(mktemp -d)
engine=podman
origin=http://localhost:8080
# shellcheck source=scripts/test-container-upgrade-fixture.sh
source "$(dirname "${BASH_SOURCE[0]}")/test-container-upgrade-fixture.sh"
container="sourcelab-rootless-$$"

cleanup() {
    if [[ ${1:-0} != 0 ]]; then podman logs "$container" >&2 || true; fi
    podman rm -f "$container" >/dev/null 2>&1 || true
    if [[ -d $work/restricted ]]; then podman unshare rm -rf -- "$work/restricted"; fi
    rm -rf -- "$work"
}
trap 'cleanup "$?"' EXIT

test "$(id -u)" -ne 0
test "$(podman info --format '{{.Host.Security.Rootless}}')" = true
docker image save "$image" "$legacy" | podman load

start() {
    local selected_image=$1 mount=$2
    shift 2
    podman run -d --name "$container" --security-opt no-new-privileges --network none \
        --mount "type=bind,src=$mount,dst=/data" "$@" "$selected_image"
    for _ in {1..60}; do
        if podman exec "$container" sourcelab healthcheck --ready; then return; fi
        if [[ $(podman inspect --format '{{.State.Running}}' "$container") != true ]]; then return 1; fi
        sleep 2
    done
    return 1
}
verify_processes() {
    local uid=$1 gid=$2 expected_home=$3
    podman exec "$container" sh -ec '
        test "$(id -u):$(id -g)" = "$1:$2"
        test "$HOME" = "$3"
        test -w "$HOME"
        test "$(stat -c "%a" "$HOME")" = 700
        test -s /data/sourcelab.db
        test -r /data/sourcelab.toml
        test "$(awk '\''$1 == "NoNewPrivs:" {print $2}'\'' /proc/1/status)" = 1
        found=0
        for process in /proc/[0-9]*; do
          name=$(cat "$process/comm" 2>/dev/null) || continue
          if [ "$name" = loreserver ]; then
            test "$(awk '\''$1 == "Uid:" {print $3}'\'' "$process/status")" = "$1"
            test "$(tr "\000" "\n" <"$process/environ" | grep "^HOME=")" = "HOME=$3"
            found=1
          fi
        done
        test "$found" = 1
    ' -- "$uid" "$gid" "$expected_home"
}
request() {
    local action=$1
    local json=$2
    podman exec "$container" curl -fsS -H 'Content-Type: application/json' \
        -H 'Origin: http://localhost:8080' -d "$json" "http://127.0.0.1:8080/api/v1/auth/$action" >/dev/null
}
register() { request register '{"email":"runtime@example.test","username":"runtime","password":"rootless-fixture-password"}'; }
login() { request login '{"email":"runtime@example.test","password":"rootless-fixture-password"}'; }

# Fresh private bind directory: the host data owner maps to the image's
# unprivileged default identity. Nothing calls chown or uses a named volume.
mkdir -m 0700 "$work/fresh" "$work/existing" "$work/home"
start "$image" "$work/fresh" --userns=keep-id:uid=10001,gid=10001
verify_processes 10001 10001 /home/sourcelab
register
podman stop --time 10 "$container" >/dev/null
podman rm -f "$container" >/dev/null
start "$image" "$work/fresh" --userns=keep-id:uid=10001,gid=10001
login
podman stop --time 10 "$container" >/dev/null
podman rm -f "$container" >/dev/null

# Create a real pre-upgrade data tree with the former in-container UID 0
# inside a rootless namespace. It is owned by the unprivileged CI account
# on the host. The current image starts non-root for the actual upgrade.
start "$legacy" "$work/existing"
test "$(podman exec "$container" id -u)" = 0
fixture_seed
podman stop --time 10 "$container" >/dev/null
podman rm -f "$container" >/dev/null
owner=$(stat -c '%u:%g' "$work/existing/sourcelab.toml")
data_hash=$(sha256sum "$work/existing/sourcelab.toml")
native_ca_digest=$(sha256sum "$work/existing/lore/tls/ca.crt")
custom_identity=("--userns=keep-id:uid=65533,gid=65532" --user 65533:65532)
for invalid_home in /home/sourcelab /tmp; do
    if output=$(podman run --rm --network none --security-opt no-new-privileges \
        "${custom_identity[@]}" --env "HOME=$invalid_home" "$image" 2>&1); then
        echo "Expected startup to reject HOME=$invalid_home" >&2
        exit 1
    fi
    grep -Fq "SourceLab container: HOME ($invalid_home)" <<<"$output"
done
start "$image" "$work/existing" "${custom_identity[@]}" \
    --env HOME=/home/custom --mount "type=bind,src=$work/home,dst=/home/custom"
verify_processes 65533 65532 /home/custom
fixture_verify
test "$(sha256sum "$work/existing/lore/tls/ca.crt")" = "$native_ca_digest"
test "$(stat -c '%u:%g' "$work/existing/sourcelab.toml")" = "$owner"
test "$(sha256sum "$work/existing/sourcelab.toml")" = "$data_hash"

# Also prove the explicit command on Podman's default rootless mapping: a
# legacy UID 0 mount fails with the new image until the same image grants access.
podman stop --time 10 "$container" >/dev/null
podman rm "$container" >/dev/null
mkdir -m 0700 "$work/restricted"
start "$legacy" "$work/restricted"
fixture_seed
podman stop --time 10 "$container" >/dev/null
podman rm "$container" >/dev/null
test "$(stat -c '%u:%a' "$work/restricted/sourcelab.toml")" = "$(id -u):600"
test "$(podman image inspect --format '{{.Config.User}}' "$image")" = 10001:10001
if start "$image" "$work/restricted" >"$work/denied.log" 2>&1; then
    echo 'Expected the original private bind to deny the default UID.' >&2
    exit 1
fi
podman logs "$container" 2>&1 | grep -F 'sourcelab.toml: permission denied'
podman rm "$container" >/dev/null
migrate() {
    podman run --rm --network none --read-only --user 0:0 --no-healthcheck --cap-drop ALL \
        --cap-add DAC_OVERRIDE --cap-add FOWNER --security-opt no-new-privileges \
        --mount "type=bind,src=$work/restricted,dst=/data,bind-nonrecursive${2:-}" "$image" migrate-data "$1"
}
migrate --check ,readonly
migrate --apply
migrate --apply
for _ in 1 2; do
    start "$image" "$work/restricted"
    verify_processes 10001 10001 /home/sourcelab
    fixture_verify
    podman stop --time 10 "$container" >/dev/null
    podman rm "$container" >/dev/null
done
