#!/usr/bin/env bash
# Registry operations for the exact, already-built Stable candidate.
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/stable-version.sh"

image_digest() {
  local reference=$1 output
  if ! output=$(docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$reference" 2>&1); then
    if [[ $output == *'not found'* || $output == *'manifest unknown'* ]]; then
      return 3
    fi
    printf '%s\n' "$output" >&2
    return 1
  fi
  if [[ ! $output =~ ^sha256:[0-9a-f]{64}$ ]]; then
    printf 'Unexpected digest for %s.\n' "$reference" >&2
    return 1
  fi
  printf '%s\n' "$output"
}

existing_digest() {
  local reference=$1 result status
  if result=$(image_digest "$reference"); then
    printf '%s\n' "$result"
  else
    status=$?
    if [[ $status != 3 ]]; then return "$status"; fi
  fi
}

case ${1:-} in
  probe)
    existing_digest "${2:?image reference required}"
    ;;
  promote)
    image=${2:?image repository required}
    version=${3:?version required}
    revision=${4:?revision required}
    body=${5:-}
    if ! valid_version "$version" || [[ $version == 0.0.0 || ! $revision =~ ^[0-9a-f]{40}$ ]]; then
      printf 'Invalid Stable release identity.\n' >&2
      exit 1
    fi
    digest=$(image_digest "$image:candidate-$version-$revision")
    if [[ $body != *"$image@$digest"* ]]; then
      printf 'Release notes must retain the verified candidate digest.\n' >&2
      exit 1
    fi
    for tag in "$version" "v$version"; do
      existing=$(existing_digest "$image:$tag")
      if [[ -n $existing && $existing != "$digest" ]]; then
        printf 'Version tag %s already points to a different image.\n' "$tag" >&2
        exit 1
      fi
    done
    latest=$(existing_digest "$image:latest")
    if [[ $latest == "$digest" && $existing == "$digest" && $(image_digest "$image:$version") == "$digest" ]]; then
      printf 'Stable image is already at %s.\n' "$digest"
      exit 0
    fi
    if [[ -n $latest && $latest != "$digest" ]]; then
      current=$(docker buildx imagetools inspect --format '{{json .Image}}' "$image@$latest" |
        jq -er '(."linux/amd64" // .).config.Labels["org.opencontainers.image.version"]')
      case "$current" in
        0.1.0-stable) ;; # legacy pre-versioned :latest
        *)
          if ! valid_version "$current" || ! version_advances "$current" "$version"; then
            printf 'Not replacing :latest at %s with %s.\n' "$current" "$version" >&2
            exit 1
          fi
          ;;
      esac
    fi
    # Copy the existing multi-platform index. Write :latest last, only after
    # both exact version tags are present and verified at the same digest.
    docker buildx imagetools create -t "$image:$version" -t "$image:v$version" "$image@$digest"
    [[ $(image_digest "$image:$version") == "$digest" && $(image_digest "$image:v$version") == "$digest" ]]
    docker buildx imagetools create -t "$image:latest" "$image@$digest"
    [[ $(image_digest "$image:latest") == "$digest" ]]
    ;;
  *)
    printf 'Usage: stable-image.sh probe <image-ref> | promote <image> <version> <commit> <release-notes>\n' >&2
    exit 2
    ;;
esac
