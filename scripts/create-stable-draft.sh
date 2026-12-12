#!/usr/bin/env bash
# Record the tested image in a draft release. Never publish or retarget a draft.
set -euo pipefail
source "$(dirname "${BASH_SOURCE[0]}")/stable-version.sh"

repository=${1:?repository required}
version=${2:?version required}
revision=${3:?revision required}
digest=${4:?digest required}
if ! valid_version "$version" || [[ $version == 0.0.0 ||
      ! $revision =~ ^[0-9a-f]{40}$ || ! $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
  printf 'Invalid Stable release identity or image digest.\n' >&2
  exit 1
fi
tag="v$version"
image="ghcr.io/${repository,,}"
existing=$(gh api "repos/$repository/releases?per_page=100" --paginate |
  jq -sc --arg tag "$tag" '[.[][] | select(.tag_name == $tag)]')
if [[ $existing != '[]' ]]; then
  if ! jq -e --arg revision "$revision" --arg digest "$digest" '
    length == 1 and .[0].target_commitish == $revision and
    (.[0].body // "" | contains($digest))
  ' <<< "$existing" >/dev/null; then
    printf 'An existing release for %s does not match this commit and image; left unchanged.\n' "$tag" >&2
    exit 1
  fi
  printf 'Release for %s already records this commit and image.\n' "$tag"
  exit 0
fi
notes=$(printf 'SourceLab %s\n\nSource commit: `%s`\n\nTested image: `%s@%s`' "$version" "$revision" "$image" "$digest")
gh release create "$tag" --repo "$repository" --draft --target "$revision" \
  --title "SourceLab $version" --generate-notes --notes "$notes"
