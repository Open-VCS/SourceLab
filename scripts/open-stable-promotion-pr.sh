#!/usr/bin/env bash
# Open a PR for a prepared branch, or hand it to the operator if required.
set -euo pipefail

repo=${1:?repository required}
branch=${2:?prepared branch required}
candidate=${3:?candidate SHA required}
version=${4:?version required}
server=${GITHUB_SERVER_URL:-https://github.com}
body=$(printf 'Promotes tested main commit `%s` into Stable as `%s`.\n\nReview the diff and run the PR checks before merging. This workflow does not merge or publish.' "$candidate" "$version")

report() {
  printf '%s\n' "$1"
  if [[ -n ${GITHUB_STEP_SUMMARY:-} ]]; then
    printf '%s\n' "$1" >> "$GITHUB_STEP_SUMMARY"
  fi
}

if result=$(gh pr create --repo "$repo" --base stable --head "$branch" --title "Release SourceLab $version" --body "$body" 2>&1); then
  report "Opened Stable promotion PR: $result"
elif [[ $result == *"GitHub Actions is not permitted to create or approve pull requests"* ]]; then
  link="$server/$repo/compare/stable...$branch?expand=1"
  printf '::notice::Promotion branch is ready. Repository policy requires a person to open the PR: %s\n' "$link"
  report "Repository policy requires a person to open the PR. [Open the prepared Stable PR]($link). Nothing was merged or published."
else
  printf '%s\n' "$result" >&2
  exit 1
fi
