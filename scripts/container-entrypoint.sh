#!/bin/sh
# The image USER is non-root. Honor other non-root UID/GID mappings without
# pretending they can access an unrelated host user's bind-mounted files.
set -eu

if [ "$(id -u)" -eq 0 ]; then
    echo 'SourceLab container: run as a non-root UID; this image does not repair host ownership.' >&2
    exit 1
fi

# When an operator maps a different UID, the image's /home/sourcelab is
# intentionally not writable by it. Give subprocesses a private home rather
# than using root-owned image paths or the application data directory.
if [ -z "${HOME:-}" ] || [ ! -d "$HOME" ] || [ ! -w "$HOME" ] || [ ! -x "$HOME" ]; then
    HOME=$(mktemp -d /tmp/sourcelab-home.XXXXXXXX)
    export HOME
fi

exec "$@"
