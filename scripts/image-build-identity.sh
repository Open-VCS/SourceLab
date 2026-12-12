#!/usr/bin/env bash
# Emit the version and image-channel flags for the exact GitHub source ref.
set -euo pipefail

ref=${1:?usage: image-build-identity.sh <git-ref>}
version=0.1.0-dev
stable=false
dev=false

if [[ $ref == refs/tags/* ]]; then
  number='0|[1-9][0-9]*'
  core="($number)\.($number)\.($number)"
  identifier="($number|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)"
  if [[ ! $ref =~ ^refs/tags/v${core}(-${identifier}(\.${identifier})*)?$ ]]; then
    printf 'Invalid VersionLab release tag: %s\n' "$ref" >&2
    exit 1
  fi
  version=${ref#refs/tags/v}
elif [[ $ref == refs/heads/main ]]; then
  dev=true
elif [[ $ref == refs/heads/stable ]]; then
  stable=true
  version=0.1.0-stable
fi

revision=$(git rev-parse HEAD)
printf 'version=%s\nrevision=%s\nstable=%s\ndev=%s\n' "$version" "$revision" "$stable" "$dev"
