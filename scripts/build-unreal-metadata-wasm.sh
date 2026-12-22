#!/usr/bin/env bash
# Build the optional browser asset; no native parser or Rust runtime is shipped.
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
"$root/scripts/prepare-unreal-parser.sh"
toolchain=1.91.1
case "$(rustc +"$toolchain" --version)" in
    "rustc $toolchain "*) ;;
    *) printf 'The Unreal metadata viewer requires Rust %s and wasm32-unknown-unknown.\n' "$toolchain" >&2; exit 1;;
esac
target_dir="${CARGO_TARGET_DIR:-$root/tools/unreal-metadata/target}"
# Stable diagnostic paths keep local paths out of the distributed WASM.
# Cargo's unit separators preserve paths containing spaces as single arguments.
cargo_home="${CARGO_HOME:-$HOME/.cargo}"
if [[ -d "$cargo_home" ]]; then
    cargo_home="$(cd "$cargo_home" && pwd -P)"
fi
printf -v flags '%s\x1f%s\x1f%s\x1f%s' '-C' 'link-arg=--max-memory=33554432' \
    "--remap-path-prefix=$root=/source" "--remap-path-prefix=$cargo_home=/cargo"
CARGO_ENCODED_RUSTFLAGS="$flags" cargo +"$toolchain" build \
    --manifest-path "$root/tools/unreal-metadata/Cargo.toml" --locked --release \
    --target-dir "$target_dir" --target wasm32-unknown-unknown
output="$target_dir/wasm32-unknown-unknown/release/sourcelab_unreal_metadata.wasm"
size="$(wc -c <"$output")"
if [ "$size" -le 0 ] || [ "$size" -gt 524288 ]; then
    printf 'Unreal metadata WASM module exceeds its 512 KiB admission budget.\n' >&2
    exit 1
fi
install -m 0644 "$output" "$root/apps/web/static/unreal-metadata.wasm"
