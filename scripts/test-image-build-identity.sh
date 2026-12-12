#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

revision=$(git rev-parse HEAD)
check() {
  local ref=$1 version=$2 stable=$3 dev=$4 expected actual
  printf -v expected 'version=%s\nrevision=%s\nstable=%s\ndev=%s' "$version" "$revision" "$stable" "$dev"
  actual=$(bash scripts/image-build-identity.sh "$ref")
  if [[ $actual != "$expected" ]]; then
    printf 'Unexpected build identity for %s:\n%s\n' "$ref" "$actual" >&2
    exit 1
  fi
}

check refs/heads/Dev 0.1.0-dev false false
check refs/heads/dev 0.1.0-dev false false
check refs/heads/main 0.1.0-dev false true
check refs/heads/stable 0.1.0-stable true false
check refs/tags/v0.1.0-alpha.1 0.1.0-alpha.1 false false
check refs/tags/v0.1.0-rc.10 0.1.0-rc.10 false false
check refs/tags/v0.1.0 0.1.0 false false
check refs/tags/v12.10.3 12.10.3 false false

for ref in refs/tags/v01.1.0 refs/tags/v1.02.3 refs/tags/v1.2.03 \
  refs/tags/v1.2.3-rc.01 refs/tags/v1.2.3- refs/tags/v1.2.3+build \
  refs/tags/v1.2 refs/tags/1.2.3; do
  if bash scripts/image-build-identity.sh "$ref" >/dev/null 2>&1; then
    printf 'Accepted invalid release tag: %s\n' "$ref" >&2
    exit 1
  fi
done
printf 'VersionLab image channel assertions passed.\n'
