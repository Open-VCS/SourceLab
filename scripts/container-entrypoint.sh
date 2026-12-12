#!/bin/sh
# The image supplies the default identity; never switch identities or modify
# mounted ownership here. Explicit non-root UID/GID overrides are supported.
set -eu

if [ "$(id -u)" -eq 0 ]; then
    echo 'VersionLab container: run as a non-root UID; this image does not repair host ownership.' >&2
    exit 1
fi

# Keep HOME stable for VersionLab and stock Lore. A different runtime identity
# must be given a directory it can already access; startup never repairs it.
HOME=${HOME:-/home/versionlab}
home_error() {
    printf 'VersionLab container: HOME (%s) must be an absolute, readable and writable directory outside /tmp. Set HOME to a private directory your non-root UID/GID can access, and mount it if needed.\n' "$HOME" >&2
    exit 1
}
case "$HOME" in
    /*) ;;
    *) home_error ;;
esac
resolved_home=$(CDPATH='' cd -P -- "$HOME" 2>/dev/null && pwd -P) || home_error
case "$resolved_home" in
    /tmp|/tmp/*) home_error ;;
esac
if [ ! -r "$resolved_home" ] || [ ! -w "$resolved_home" ] || [ ! -x "$resolved_home" ]; then
    home_error
fi
HOME=$resolved_home
export HOME

exec "$@"
