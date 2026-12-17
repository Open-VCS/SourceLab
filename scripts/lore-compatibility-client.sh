#!/bin/sh
# Stage an earlier, checksum-pinned Linux amd64 CLI for mixed-version tests.
# This never selects the SourceLab runtime or a Runner production binary.
set -eu
if [ "$#" -ne 2 ]; then
    echo "Usage: $0 <0.14.0|0.15.0> <bin-dir>" >&2
    exit 2
fi
case "$1" in
    0.14.0) digest=c2fe93b416a99fd7375ff9e94426c380bf3239fd4f9af9c9673000002fad52c3 ;;
    0.15.0) digest=5da5feb601b350b22e70cd3a97f5da27f70528817f363d83b2583386b2904d20 ;;
    *) echo "Unsupported Lore compatibility fixture: '$1'" >&2; exit 1 ;;
esac

work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
trap 'exit 1' HUP INT TERM
asset="lore-v$1-x86_64-unknown-linux-gnu.tar.gz"
curl -fsSLo "$work/$asset" "https://github.com/EpicGames/lore/releases/download/v$1/$asset"
printf '%s  %s\n' "$digest" "$work/$asset" | sha256sum --check --strict
tar -xzf "$work/$asset" -C "$work" ./lore
mkdir -p -- "$2"
install -m 0755 -- "$work/lore" "$2/lore"
