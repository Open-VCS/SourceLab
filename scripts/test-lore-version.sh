#!/bin/sh
# Exercise the pin shared by the archive and native test entrypoints offline.
set -eu

root="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp/scripts" "$tmp/config" "$tmp/bin"
for script in lore-version lore-release-archives test-go-lore test-lore-e2e test-native-lore-snapshot-mirror; do
    cp -- "$root/scripts/$script.sh" "$tmp/scripts/"
done

for command in curl lore loreserver go; do
    cat > "$tmp/bin/$command" <<'SPY'
#!/bin/sh
printf '%s\n' "${0##*/}" "$@" >> "$LORE_TEST_CALLS"
exit 97
SPY
    chmod +x "$tmp/bin/$command"
done
PATH="$tmp/bin:$PATH"
export PATH LORE_TEST_CALLS="$tmp/calls"

reject() {
    if "$@" > "$tmp/stdout" 2> "$tmp/stderr"; then
        printf 'unexpectedly accepted malformed pin: %s\n' "$1" >&2
        exit 1
    fi
    test ! -s "$tmp/stdout"
    grep -q 'config/lore.version must contain one stable Lore release version' "$tmp/stderr"
    test ! -e "$LORE_TEST_CALLS"
}

printf '%s\n' '' . 1.2 1..2 1.2.3.4 01.2.3 1.2.3-beta.1 1.2.3+99 '1. 2.3' '../1.2.3' |
while IFS= read -r malformed; do
    printf '%s\n' "$malformed" > "$tmp/config/lore.version"
    reject "$tmp/scripts/lore-version.sh"
    reject "$tmp/scripts/lore-release-archives.sh" download amd64 "$tmp/archives"
    reject "$tmp/scripts/lore-release-archives.sh" install arm64 "$tmp/archives" "$tmp/out"
    reject "$tmp/scripts/test-go-lore.sh" "$tmp/bin/lore"
    reject "$tmp/scripts/test-lore-e2e.sh" "$tmp/bin/lore" "$tmp/bin/loreserver"
    VERSIONLAB_TEST_LORE="$tmp/bin/lore" VERSIONLAB_TEST_LORESERVER="$tmp/bin/loreserver" \
        reject "$tmp/scripts/test-native-lore-snapshot-mirror.sh"
done
printf '1.2.\n3\n' > "$tmp/config/lore.version"
reject "$tmp/scripts/lore-release-archives.sh" download amd64 "$tmp/archives"

printf '  1.2.3\r\n' > "$tmp/config/lore.version"
test "$("$tmp/scripts/lore-version.sh")" = 1.2.3
cp -- "$root/config/lore.version" "$tmp/config/lore.version"
expected="$("$root/scripts/lore-version.sh")"
test "$("$tmp/scripts/lore-version.sh")" = "$expected"
for target in 'amd64 x86_64' 'arm64 aarch64'; do
    arch=${target%% *}
    machine=${target#* }
    if "$tmp/scripts/lore-release-archives.sh" download "$arch" "$tmp/archives"; then
        printf 'expected the test curl to stop the archive download\n' >&2
        exit 1
    fi
    grep -Fxq "https://github.com/EpicGames/lore/releases/download/v$expected/lore-v$expected-$machine-unknown-linux-gnu.tar.gz" "$LORE_TEST_CALLS"
done

# The refactor must not bypass the archive integrity gate or publish files
# after failed verification.
mkdir "$tmp/archives"
printf 'invalid archive bytes\n' > "$tmp/archives/lore-v$expected-x86_64-unknown-linux-gnu.tar.gz"
printf 'invalid archive bytes\n' > "$tmp/archives/loreserver-v$expected-x86_64-unknown-linux-gnu.tar.gz"
if "$tmp/scripts/lore-release-archives.sh" install amd64 "$tmp/archives" "$tmp/out" > "$tmp/stdout" 2> "$tmp/stderr"; then
    printf 'unexpectedly accepted archives with invalid checksums\n' >&2
    exit 1
fi
grep -q 'FAILED' "$tmp/stdout"
test ! -e "$tmp/out"
