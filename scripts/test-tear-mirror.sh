#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
test_dir=$(mktemp -d)
trap 'rm -rf -- "$test_dir"' EXIT
export SOURCELAB_TEAR_MIRROR_BINARY="$test_dir/mirrorjob.test"

npm ci --prefix tools/tear --prefer-offline --no-audit --no-fund

go test -c -o "$SOURCELAB_TEAR_MIRROR_BINARY" ./internal/mirrorjob
if (( $# == 0 )); then
  set -- --runs 100 --seed 31415
fi
if [[ -n ${SOURCELAB_TEAR_REPORT:-} ]]; then
  set -- "$@" --out "$SOURCELAB_TEAR_REPORT"
fi
npm --prefix tools/tear test -- "$@"
