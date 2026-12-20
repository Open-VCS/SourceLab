#!/bin/sh
# Exercise the pin shared by the archive and native test entrypoints offline.
set -eu

root="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp/scripts" "$tmp/config" "$tmp/bin"
for script in lore-version lore-release-archives lore-compatibility-client test-go-lore test-lore-e2e test-native-lore-snapshot-mirror; do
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
    SOURCELAB_TEST_LORE="$tmp/bin/lore" SOURCELAB_TEST_LORESERVER="$tmp/bin/loreserver" \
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

# Compatibility fixtures only accept explicitly pinned official releases.
rm -f "$LORE_TEST_CALLS"
if "$tmp/scripts/lore-compatibility-client.sh" 0.16.0 "$tmp/legacy" > "$tmp/stdout" 2> "$tmp/stderr"; then
    printf 'unexpectedly accepted an unconfigured compatibility release\n' >&2
    exit 1
fi
grep -q 'Unsupported Lore compatibility fixture' "$tmp/stderr"
test ! -e "$LORE_TEST_CALLS"
for legacy in 0.14.0 0.15.0; do
    if "$tmp/scripts/lore-compatibility-client.sh" "$legacy" "$tmp/legacy"; then
        printf 'expected the test curl to stop the fixture download\n' >&2
        exit 1
    fi
    grep -Fxq "https://github.com/EpicGames/lore/releases/download/v$legacy/lore-v$legacy-x86_64-unknown-linux-gnu.tar.gz" "$LORE_TEST_CALLS"
    test ! -e "$tmp/legacy"
done

# Assert the package selection without running the expensive native suite here.
# Standalone use must keep its original pair; the hosted gate runs each package
# once in a single invocation and cannot silently omit server fixtures.
cat > "$tmp/bin/lore" <<'CLI'
#!/bin/sh
test "$1" = --version || exit 1
printf 'lore %s+fixture\n' "$LORE_TEST_VERSION"
CLI
cat > "$tmp/bin/go" <<'GO'
#!/bin/sh
test "$SOURCELAB_TEST_LORE" = "$LORE_TEST_CLI" || exit 1
printf '%s\n' "$*" >> "$LORE_TEST_CALLS"
GO
export LORE_TEST_VERSION="$expected" LORE_TEST_CLI="$tmp/bin/lore"
: > "$LORE_TEST_CALLS"
"$tmp/scripts/test-go-lore.sh" "$LORE_TEST_CLI"
SOURCELAB_TEST_LORESERVER="$tmp/bin/loreserver" \
    "$tmp/scripts/test-go-lore.sh" --with-server "$LORE_TEST_CLI"
if SOURCELAB_TEST_LORESERVER="$tmp/missing" \
    "$tmp/scripts/test-go-lore.sh" --with-server "$LORE_TEST_CLI"; then
    printf 'server suite accepted a missing loreserver\n' >&2
    exit 1
fi
cat > "$tmp/expected" <<'CALLS'
test -count=1 -v ./internal/lore ./cmd/sourcelab
test -count=1 -v ./internal/lore ./cmd/sourcelab ./internal/loreserver ./internal/loreauth ./internal/repoapi
CALLS
diff -u "$tmp/expected" "$LORE_TEST_CALLS"
