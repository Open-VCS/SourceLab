#!/usr/bin/env bash
# Build a native SourceLab release from this checkout using pre-staged inputs.
set -euo pipefail

die() { printf 'build-linux-bundle: %s\n' "$*" >&2; exit 1; }

if [[ $# -ne 2 ]]; then
    printf 'Usage: %s <staged-lore-archive-directory> <new-output.tar.gz>\n' "$0" >&2
    exit 2
fi

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
archives="$(realpath -e -- "$1")"
output="$(realpath -m -- "$(dirname -- "$2")")/$(basename -- "$2")"
[[ -d "$archives" ]] || die 'provide the staged official Lore archives'
[[ "$output" == *.tar.gz && -d "$(dirname -- "$output")" ]] || die 'output must be a .tar.gz file in an existing directory'
[[ ! -e "$output" && ! -L "$output" ]] || die 'output already exists'
[[ "$(uname -s)" == Linux ]] || die 'this is a native Linux build'
case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64) arch=arm64 ;;
    *) die 'only Linux amd64 and arm64 are supported' ;;
esac

export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOVCS='*:off' GOWORK=off GOFLAGS=''
export CARGO_NET_OFFLINE=true PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1
export npm_config_offline=true npm_config_audit=false npm_config_fund=false npm_config_update_notifier=false
export CGO_ENABLED=0 GOOS=linux GOARCH="$arch"
go_version="$(awk '$1 == "go" {print $2; exit}' "$root/go.mod")"
[[ "$(go env GOVERSION)" == "go$go_version" ]] || die "pre-stage Go $go_version"
case "$(node --version)" in
    v24.*) ;;
    *) die 'pre-stage Node.js 24 with npm' ;;
esac

# Build products and npm's install go to a private scratch directory, not the
# checkout. TMPDIR must be writable and allow executing build tools.
work="$(mktemp -d)"
partial=''
cleanup() {
    [[ -z "$partial" ]] || rm -f -- "$partial"
    rm -rf -- "$work"
}
trap cleanup EXIT

bundle="$work/sourcelab-linux-$arch"
mkdir -p "$bundle/bin" "$work/apps/web" "$work/scripts" "$work/tools"
# Reuse the production archive allowlist; both stock archive checksums must
# match before obtaining and executing either packaged binary.
"$root/scripts/lore-release-archives.sh" install "$arch" "$archives" "$bundle/bin"
lore_version="$("$root/scripts/lore-version.sh")"
for name in lore loreserver; do
    reported="$("$bundle/bin/$name" --version)"
    case "$reported" in
        "$name $lore_version"|"$name $lore_version+"*) ;;
        *) die "staged $name does not report version $lore_version" ;;
    esac
done

(
    cd "$root"
    go build -mod=readonly -buildvcs=false -trimpath -ldflags='-s -w' -o "$bundle/bin/sourcelab" ./cmd/sourcelab
    go build -mod=readonly -buildvcs=false -trimpath -ldflags='-s -w' -o "$bundle/bin/sourcelabctl" ./cmd/sourcelabctl
)

# Use the same build entry points and inputs as the production image.
cp -- "$root/scripts/"{build-unreal-metadata-wasm,prepare-unreal-parser}.sh "$work/scripts/"
mkdir "$work/tools/unreal-metadata"
cp -a -- "$root/tools/unreal-metadata/"{Cargo.toml,Cargo.lock,parser-source.sha256,src} "$work/tools/unreal-metadata/"
bash "$work/scripts/prepare-unreal-parser.sh" "$root/tools/unreal-metadata/.parser"
cp -a -- "$root/apps/web/"{package.json,package-lock.json,sveltekit-options.ts,tsconfig.json,vite.config.ts,vite-glb-frame.ts,src,static} "$work/apps/web/"
CARGO_TARGET_DIR="$work/cargo-target" bash "$work/scripts/build-unreal-metadata-wasm.sh"
(
    cd "$work/apps/web"
    npm ci --offline --no-audit --no-fund
    # SvelteKit normally uses wall-clock time for its update identity.
    # Include production source and build inputs rather than build time.
    fingerprint="$(LC_ALL=C find . -path ./node_modules -prune -o -type f -print0 |
        LC_ALL=C sort -z | xargs -0 -r sha256sum | sha256sum)"
    SOURCELAB_WEB_BUILD_VERSION="${fingerprint%% *}" npm run build
)
mv -- "$work/apps/web/build" "$bundle/web"
test -s "$bundle/web/index.html"
cmp -s "$work/apps/web/static/unreal-metadata.wasm" "$bundle/web/unreal-metadata.wasm" || die 'the production web build did not contain the compiled Unreal WASM'
install -m 0644 -- "$root/LICENSE" "$bundle/LICENSE"
printf 'platform=linux/%s\nlore=%s\ngo=%s\nnode=%s\nnpm=%s\n' \
    "$arch" "$lore_version" "$go_version" "$(node --version)" "$(npm --version)" > "$bundle/BUILD-INFO"

(
    cd "$bundle"
    [[ -z "$(find . ! -type d ! -type f -print -quit)" ]] || die 'bundle contains a link or special file'
    LC_ALL=C find . -type f ! -path './SHA256SUMS' -print0 | LC_ALL=C sort -z | xargs -0 -r sha256sum > SHA256SUMS
    sha256sum --quiet -c SHA256SUMS
)

# Finish and verify the archive before publishing, and never replace a
# previous release if another build finishes first.
partial="$(mktemp -- "$output.part.XXXXXXXX")"
LC_ALL=C tar --format=ustar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner \
    -C "$work" -cf - "$(basename -- "$bundle")" | gzip -n > "$partial"
gzip -t -- "$partial"
ln -T -- "$partial" "$output"
printf 'Wrote %s\n' "$output"
sha256sum -- "$output"
