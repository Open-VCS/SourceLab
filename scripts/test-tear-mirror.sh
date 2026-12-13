#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
test_dir=$(mktemp -d)
trap 'rm -rf -- "$test_dir"' EXIT
export SOURCELAB_TEAR_MIRROR_BINARY="$test_dir/mirrorjob.test"

go test -c -o "$SOURCELAB_TEAR_MIRROR_BINARY" ./internal/mirrorjob
npm --prefix tools/tear test -- "$@"
