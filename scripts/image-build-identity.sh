#!/usr/bin/env bash
# Emit the version and image-channel flags for the exact GitHub source ref.
set -euo pipefail

ref=${1:?usage: image-build-identity.sh <git-ref> [workflow-run-number]}
version=0.1.0-dev
stable=false
dev=false

if [[ $ref == refs/tags/* ]]; then
  number='0|[1-9][0-9]*'
  core="($number)\.($number)\.($number)"
  identifier="($number|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)"
  if [[ ! $ref =~ ^refs/tags/v${core}(-${identifier}(\.${identifier})*)?$ ]]; then
    printf 'Invalid SourceLab release tag: %s\n' "$ref" >&2
    exit 1
  fi
  version=${ref#refs/tags/v}
elif [[ $ref == refs/heads/main || $ref == refs/heads/stable ]]; then
  run_number=${2:-}
  if [[ ! $run_number =~ ^[1-9][0-9]*$ ]]; then
    printf 'A positive workflow run number is required for %s.\n' "$ref" >&2
    exit 1
  fi
  if [[ $ref == refs/heads/main ]]; then
    dev=true
    version="$version.$run_number"
  else
    stable=true
    version="0.1.0-stable.$run_number"
  fi
fi

revision=$(git rev-parse HEAD)
printf 'version=%s\nrevision=%s\nstable=%s\ndev=%s\n' "$version" "$revision" "$stable" "$dev"
