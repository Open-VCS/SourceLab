#!/bin/sh
# Fetch or install the exact upstream Lore release pinned by this checkout.
set -eu

usage() {
    echo "Usage: $0 download <amd64|arm64> <archive-dir>" >&2
    echo "       $0 install <amd64|arm64> <archive-dir> <bin-dir>" >&2
    exit 2
}

case "${1:-}:$#" in
    download:3|install:4) ;;
    *) usage ;;
esac

repo_root="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
version="$("$repo_root/scripts/lore-version.sh")"
case "$2" in
    amd64)
        suffix=x86_64-unknown-linux-gnu
        cli_digest=f07340b06324b583e130280a0da0f7e3c3d78ed1b48c944ab10d28b52274eb04
        server_digest=326f2044480736b72ad3381e6fce20c806684c6726aeb94635e5565edda1a0a4
        ;;
    arm64)
        suffix=aarch64-unknown-linux-gnu
        cli_digest=333584e8da9307a378f2844c4d279cce691c4ef50a4d6a7f20e5f113e69fba4b
        server_digest=e68a2741a6a49d8fdb34b58a692787067c5cdc8c11cf267e5a9d9feadb6cd953
        ;;
    *) echo "Unsupported Lore target architecture: '$2'" >&2; exit 1 ;;
esac

archives=$3
cli_asset="lore-v$version-$suffix.tar.gz"
server_asset="loreserver-v$version-$suffix.tar.gz"

verify() {
    (
        cd -- "$1"
        for asset in "$cli_asset" "$server_asset"; do
            if [ ! -f "$asset" ]; then
                echo "Missing official Lore archive: $asset" >&2
                exit 1
            fi
        done
        printf '%s  %s\n%s  %s\n' \
            "$cli_digest" "$cli_asset" "$server_digest" "$server_asset" |
            sha256sum --check --strict
    )
}

work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
trap 'exit 1' HUP INT TERM

case "$1" in
    download)
        base="https://github.com/EpicGames/lore/releases/download/v$version"
        curl -fsSLo "$work/$cli_asset" "$base/$cli_asset"
        curl -fsSLo "$work/$server_asset" "$base/$server_asset"
        verify "$work"
        mkdir -p -- "$archives"
        install -m 0644 -- "$work/$cli_asset" "$work/$server_asset" "$archives/"
        ;;
    install)
        # Verify both assets before extracting either or changing the output.
        verify "$archives"
        tar -xzf "$archives/$cli_asset" -C "$work" ./lore
        tar -xzf "$archives/$server_asset" -C "$work" ./loreserver
        mkdir -p -- "$4"
        install -m 0755 -- "$work/lore" "$work/loreserver" "$4/"
        ;;
esac
