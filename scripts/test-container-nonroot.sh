#!/usr/bin/env bash
# Exercise a fresh production image, not historical images or host data.
set -euo pipefail
image=${1:?pass the local SourceLab image}
mode=${2:?pass docker, rootless-docker or podman}
engine=docker
case "$mode" in
    docker|rootless-docker) ;;
    podman) engine=podman ;;
    *) exit 2 ;;
esac
work=$(mktemp -d)
name="sourcelab-runtime-$RANDOM-$$"
cleanup() {
    if [[ ${1:-0} != 0 ]]; then "$engine" logs "$name" >&2 || true; fi
    "$engine" rm -f "$name" >/dev/null 2>&1 || true
    "$engine" volume rm "$name" >/dev/null 2>&1 || true
    if [[ $mode == podman ]]; then rm -rf -- "$work"; else sudo rm -rf -- "$work"; fi
}
trap 'cleanup "$?"' EXIT

test "$("$engine" image inspect --format '{{.Config.User}}' "$image")" = 1000:1000
"$engine" volume create "$name" >/dev/null
volume="type=volume,src=$name,dst=/data"
start() {
    "$engine" run -d --name "$name" --network none --security-opt no-new-privileges --cap-drop ALL "$@" "$image"
    for _ in {1..60}; do
        if "$engine" exec "$name" sourcelab healthcheck --ready; then return; fi
        if [[ $("$engine" inspect --format '{{.State.Running}}' "$name") != true ]]; then return 1; fi
        sleep 2
    done
    return 1
}
stop() {
    "$engine" stop --time 20 "$name" >/dev/null
    "$engine" rm "$name" >/dev/null
}
assert_build_identity() {
    local version revision path
    version=$("$engine" image inspect --format '{{index .Config.Labels "org.opencontainers.image.version"}}' "$image")
    revision=$("$engine" image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")
    test "$version" = "${EXPECTED_BUILD_VERSION:-$version}"
    test "$revision" = "${EXPECTED_BUILD_REVISION:-$revision}"
    for path in health ready; do
        "$engine" exec "$name" curl -fsS "http://localhost:8080/$path" |
            jq -e --arg version "$version" --arg revision "$revision" '.version == $version and .revision == $revision' >/dev/null
    done
}
assert_operator_cli() {
    local stdout="$work/operator-stdout" stderr="$work/operator-stderr" help_text status=0
    if ! timeout 25 "$@" help >"$stdout" 2>"$stderr" ||
        test -s "$stderr" ||
        ! grep -Fxq '  sourcelabctl passwd <username>' "$stdout" ||
        ! grep -Fxq '  sourcelabctl metadata <https-origin> <repository-id>' "$stdout"; then
        echo 'Expected sourcelabctl help to succeed with operator usage on stdout only.' >&2
        cat "$stdout" "$stderr" >&2
        return 1
    fi
    help_text=$(<"$stdout")

    timeout 25 "$@" no-such-operator-command >"$stdout" 2>"$stderr" || status=$?
    # Existing CLI usage adds a trailing newline on error. Compare the
    # same usage text without treating that newline as a behavior change.
    if [[ "$status" != 2 || -s "$stdout" || "$(<"$stderr")" != "$help_text" ]]; then
        printf 'Expected sourcelabctl to exit 2 with usage on stderr only; got %s.\n' "$status" >&2
        cat "$stdout" "$stderr" >&2
        return 1
    fi
}
assert_runtime() {
    # This script is evaluated inside the container, not by the host shell.
    # shellcheck disable=SC2016
    "$engine" exec "$name" sh -ec '
        test "$(id -u):$(id -g)" = "$1:$2"
        test "$HOME" = "$3"
        test "$(stat -c "%u:%g:%a" "$HOME")" = "$1:$2:700"
        test "$(stat -c "%u:%g:%a" /data/sourcelab.toml)" = "$1:$2:600"
        test -s /data/sourcelab.db
        test ! -w /usr/local/bin/sourcelab
        grep -Eq "^NoNewPrivs:[[:space:]]+1$" /proc/1/status
        found=0
        for proc in /proc/[0-9]*; do
            process=$(cat "$proc/comm" 2>/dev/null) || continue
            case "$process" in
                sourcelab|loreserver)
                    test "$(stat -c "%u:%g" "$proc")" = "$1:$2"
                    grep -Eq "^NoNewPrivs:[[:space:]]+1$" "$proc/status"
                    grep -Eq "^CapBnd:[[:space:]]+0+$" "$proc/status"
                    grep -Eq "^CapEff:[[:space:]]+0+$" "$proc/status"
                    test "$(tr "\000" "\n" <"$proc/environ" | grep "^HOME=")" = "HOME=$3"
                    found=$((found+1)) ;;
            esac
        done
        test "$found" -ge 2
    ' -- "$@"
}
sign_in() {
    "$engine" exec "$name" curl -fsS -H 'Origin: http://localhost:8080'         -H 'Content-Type: application/json' --data "$2" "http://localhost:8080/api/v1/auth/$1" >/dev/null
}

# A new named volume must work with no permission commands or uid override.
start --mount "$volume"
assert_runtime 1000 1000 /home/sourcelab
assert_build_identity
# Exercise the operator command through the image entrypoint and through
# the legacy docker exec invocation without making a maintenance change.
assert_operator_cli "$engine" run --rm --network none --security-opt no-new-privileges --cap-drop ALL "$image" sourcelabctl
assert_operator_cli "$engine" exec "$name" sourcelabctl
sign_in register '{"email":"runtime@example.test","username":"runtime","password":"fixture-password-only"}'
cert=$("$engine" exec "$name" sha256sum /data/lore/tls/ca.crt)
stop
start --mount "$volume"
assert_runtime 1000 1000 /home/sourcelab
sign_in login '{"email":"runtime@example.test","password":"fixture-password-only"}'
test "$("$engine" exec "$name" sha256sum /data/lore/tls/ca.crt)" = "$cert"
stop

# A fresh bind mount for an arbitrary non-root identity is provisioned by the
# operator. This only prepares empty disposable test directories.
custom_uid=10003
custom_gid=10004
mkdir -m 0700 "$work/home" "$work/data" "$work/locked"
identity=(--user "$custom_uid:$custom_gid")
map_id() {
    "$engine" run --rm --network none --entrypoint cat "$image" "/proc/self/$1_map" |
        awk -v id="$2" '$1 <= id && id < $1 + $3 { print $2 + id - $1; found=1 } END { if (!found) exit 1 }'
}
case "$mode" in
    docker) sudo chown "$custom_uid:$custom_gid" "$work/home" "$work/data" ;;
    rootless-docker)
        sudo chown "$(map_id uid "$custom_uid"):$(map_id gid "$custom_gid")" "$work/home" "$work/data" ;;
    podman) identity+=("--userns=keep-id:uid=$custom_uid,gid=$custom_gid") ;;
esac
custom_mount="type=bind,src=$work/home,dst=/home/custom"
start "${identity[@]}" --env HOME=/home/custom --mount "$custom_mount"     --mount "type=bind,src=$work/data,dst=/data"
assert_runtime "$custom_uid" "$custom_gid" /home/custom
stop

# Refuse root, invalid HOME and inaccessible data without modifying the mount.
reject() {
    local expected=$1 output
    shift
    if output=$(timeout 25 "$engine" run --rm --network none "$@" "$image" 2>&1); then
        echo "Expected startup to reject: $expected" >&2
        return 1
    fi
    if ! grep -Fq "$expected" <<<"$output"; then
        printf '%s\n' "$output" >&2
        return 1
    fi
}
reject 'run as a non-root UID' --user 0:0
reject 'HOME (/tmp)' --env HOME=/tmp
reject 'HOME (/home/sourcelab)' "${identity[@]}"
# The fixture was not created by an older image. The runtime must not modify
# an inaccessible configuration, regardless of the engine's host mapping.
chmod 0755 "$work/locked"
(umask 077; printf '%s\n' 'untouched' >"$work/locked/sourcelab.toml")
if [[ $mode == docker ]]; then sudo chown 0:0 "$work/locked/sourcelab.toml"; fi
reject 'cannot access the mounted configuration' --mount "type=bind,src=$work/locked,dst=/data"
if [[ $mode == docker ]]; then
    test "$(sudo cat "$work/locked/sourcelab.toml")" = untouched
else
    test "$(cat "$work/locked/sourcelab.toml")" = untouched
fi
test "$(stat -c %a "$work/locked/sourcelab.toml")" = 600
