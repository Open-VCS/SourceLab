#!/usr/bin/env bash
# Run on the Docker host, from the deployed Compose project directory.
set -Eeuo pipefail
umask 077

service=${VERSIONLAB_COMPOSE_SERVICE:-versionlab}
if [[ ! $service =~ ^[A-Za-z0-9][A-Za-z0-9_.-]*$ ]]; then
    printf 'Invalid Compose service name.\n' >&2
    exit 2
fi
compose=(docker compose)
command -v flock >/dev/null
exec 9>./.versionlab-backup-host.lock
flock -n 9 || exit 0

due=$("${compose[@]}" run --rm -T --no-deps --pull never "$service" versionlab scheduled-backup due)
case "$due" in
    not-due) exit 0 ;;
    due) ;;
    *) printf 'Unexpected scheduled-backup due output.\n' >&2; exit 1 ;;
esac

was_running=$("${compose[@]}" ps --status running --quiet "$service")
restart_on_exit() {
    local rc=$?
    trap - EXIT INT TERM HUP
    if [[ -n $was_running ]]; then
        "${compose[@]}" start "$service" || rc=1
    fi
    exit "$rc"
}
trap restart_on_exit EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

if [[ -n $was_running ]]; then
    # Longer than the managed daemon's usual graceful shutdown budget.
    "${compose[@]}" stop --timeout 120 "$service"
    # A forced stop can leave unflushed Lore state; refuse to claim a
    # consistent repository snapshot on an unclean exit.
    for id in $was_running; do
        status=$(docker inspect --format '{{.State.Status}}:{{.State.ExitCode}}' "$id")
        if [[ $status != exited:0 ]]; then
            printf 'VersionLab did not exit cleanly (%s); full backup skipped.\n' "$status" >&2
            exit 1
        fi
    done
else
    # A manually stopped service still has to be known to have stopped cleanly.
    stopped=$("${compose[@]}" ps --all --quiet "$service")
    if [[ -z $stopped ]]; then
        printf 'No existing VersionLab container; cannot confirm a clean shutdown.\n' >&2
        exit 1
    fi
    for id in $stopped; do
        status=$(docker inspect --format '{{.State.Status}}:{{.State.ExitCode}}' "$id")
        if [[ $status != exited:0 ]]; then
            printf 'VersionLab does not have a clean stopped state (%s); full backup skipped.\n' "$status" >&2
            exit 1
        fi
    done
fi

"${compose[@]}" run --rm -T --no-deps --pull never "$service" versionlab scheduled-backup run --offline
