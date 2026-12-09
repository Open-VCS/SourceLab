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
version="$(tr -d '[:space:]' < "$repo_root/config/lore.version")"
case "$version" in
    ''|*[!0-9.]*)
        echo "Invalid pinned Lore release version: '$version'" >&2
        exit 1
        ;;
esac
case "$2" in
    amd64)
        suffix=x86_64-unknown-linux-gnu
        cli_digest=5da5feb601b350b22e70cd3a97f5da27f70528817f363d83b2583386b2904d20
        server_digest=99e5ea68c9b555ab847d77e678faf3e9b4a57415f33547b3fa87393a0ae525ce
        ;;
    arm64)
        suffix=aarch64-unknown-linux-gnu
        cli_digest=8b5bce73462951e9648fc10f22a2de874ba0ec4cce6ef70d92ca7c9696ac7644
        server_digest=d7220026bdc10df26e7bfa4fced60fb566913114b46d4da595d5f4ce6c3aabc4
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
