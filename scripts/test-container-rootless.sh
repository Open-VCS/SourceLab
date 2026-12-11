#!/usr/bin/env bash
set -euo pipefail

image=${1:?pass the local Docker SourceLab image}
work=$(mktemp -d)
container="sourcelab-rootless-$$"

cleanup() {
    if [[ ${1:-0} != 0 ]]; then podman logs "$container" >&2 || true; fi
    podman rm -f "$container" >/dev/null 2>&1 || true
    rm -rf -- "$work"
}
trap 'cleanup "$?"' EXIT

test "$(id -u)" -ne 0
test "$(podman info --format '{{.Host.Security.Rootless}}')" = true
docker image save "$image" | podman load

start() {
    local mount=$1
    shift
    podman run -d --name "$container" --security-opt no-new-privileges --network none \
        --mount "type=bind,src=$mount,dst=/data" "$@" "$image"
    for _ in {1..60}; do
        if podman exec "$container" sourcelab healthcheck --ready; then return; fi
        if [[ $(podman inspect --format '{{.State.Running}}' "$container") != true ]]; then return 1; fi
        sleep 2
    done
    return 1
}
verify_processes() {
    local uid=$1
    podman exec "$container" sh -ec '
        test "$(id -u)" = "$1"
        test -s /data/sourcelab.db
        test -r /data/sourcelab.toml
        test "$(awk '\''$1 == "NoNewPrivs:" {print $2}'\'' /proc/1/status)" = 1
        found=0
        for process in /proc/[0-9]*; do
          name=$(cat "$process/comm" 2>/dev/null) || continue
          if [ "$name" = loreserver ]; then
            test "$(awk '\''$1 == "Uid:" {print $3}'\'' "$process/status")" = "$1"
            found=1
          fi
        done
        test "$found" = 1
    ' -- "$uid"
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
mkdir -m 0700 "$work/fresh" "$work/existing"
start "$work/fresh" --userns=keep-id:uid=10001,gid=10001
verify_processes 10001
register
podman stop --time 10 "$container" >/dev/null
podman rm -f "$container" >/dev/null
start "$work/fresh" --userns=keep-id:uid=10001,gid=10001
login
podman stop --time 10 "$container" >/dev/null
podman rm -f "$container" >/dev/null

# Create a real pre-upgrade data tree with the former in-container UID 0
# inside a rootless namespace. It is owned by the unprivileged CI account
# on the host. The current image starts non-root for the actual upgrade.
start "$work/existing" --user 0:0 --entrypoint /usr/local/bin/sourcelab
register
podman stop --time 10 "$container" >/dev/null
podman rm -f "$container" >/dev/null
owner=$(stat -c '%u:%g' "$work/existing/sourcelab.toml")
data_hash=$(sha256sum "$work/existing/sourcelab.toml")
start "$work/existing" --userns=keep-id:uid=65533,gid=65533 --user 65533:65533
verify_processes 65533
login
test "$(stat -c '%u:%g' "$work/existing/sourcelab.toml")" = "$owner"
test "$(sha256sum "$work/existing/sourcelab.toml")" = "$data_hash"
# The default HOME is not owned by this mapped identity; the entrypoint
# assigns a usable private one, visible to SourceLab and its child.
podman exec "$container" sh -ec '
    home=$(tr "\000" "\n" </proc/1/environ | sed -n "s/^HOME=//p")
    test -n "$home" && test -w "$home" && test "$(stat -c "%a" "$home")" = 700
'
