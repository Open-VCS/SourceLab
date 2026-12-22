#!/usr/bin/env bash
# Prepare the parser library only. Its published package also contains game assets.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
crate="$root/tools/unreal-metadata"
dest="$crate/.parser"
commit=40e02d401be7689499af355cdd8d326c82733a9c # rust-uasset 0.2.1
base="https://raw.githubusercontent.com/tera8m4/rust-uasset/$commit"
seed="${1:-}"
manifest="$crate/parser-source.sha256"

# Never use an archive, clone, asset directory, or upstream tests. Stage only
# explicit, individually hashed Rust library sources, the manifest and licence.
stage() {
    local digest="$1" file="$2" tmp
    [[ "$digest" =~ ^[a-f0-9]{64}$ ]] &&
        [[ "$file" = Cargo.toml || "$file" = LICENSE || "$file" =~ ^src/([a-z_]+/)*[a-z_]+\.rs$ ]] ||
        { printf 'Unexpected parser source manifest entry\n' >&2; return 1; }
    if [[ -f "$dest/$file" ]] && printf '%s  %s\n' "$digest" "$dest/$file" | sha256sum --check --status; then return; fi
    mkdir -p -- "$dest/$(dirname "$file")"
    tmp="$(mktemp "$dest/.source.XXXXXXXX")"
    if [[ -n "$seed" ]]; then
        cp -- "$seed/$file" "$tmp" || { rm -f -- "$tmp"; return 1; }
    elif [[ "${CARGO_NET_OFFLINE:-false}" == true ]]; then
        rm -f -- "$tmp"; printf 'Offline build: prepare the parser library source first.\n' >&2; return 1
    elif ! curl -q --proto '=https' --proto-redir '=https' --fail --silent --show-error --max-time 60 --retry 2 --max-filesize 1048576 "$base/$file" -o "$tmp"; then
        rm -f -- "$tmp"; return 1
    fi
    if ! printf '%s  %s\n' "$digest" "$tmp" | sha256sum --check --status; then
        rm -f -- "$tmp"; printf 'Checksum verification failed for parser source %s\n' "$file" >&2; return 1
    fi
    chmod 0644 "$tmp"; mv -f -- "$tmp" "$dest/$file"
}
export -f stage
export dest base seed
# A populated build makes no network requests. Limit cold builds to four at once.
xargs -r -n 2 -P 4 bash -euc 'stage "$1" "$2"' -- < "$manifest"
