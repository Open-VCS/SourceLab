#!/usr/bin/env bash
# Form a proposed Stable merge without touching a remote ref.
set -euo pipefail

candidate=${1:?candidate SHA required}
stable=${2:?stable SHA required}
version=${3:?version required}
main=${4:?main SHA required}
for revision in "$candidate" "$stable" "$main"; do
  if [[ ! $revision =~ ^[0-9a-f]{40}$ ]]; then
    printf 'Expected full commit SHAs.\n' >&2
    exit 1
  fi
done
if ! git merge-base --is-ancestor "$candidate" "$main"; then
  printf 'The chosen commit is not on main.\n' >&2
  exit 1
fi
if git merge-base --is-ancestor "$candidate" "$stable"; then
  printf 'That commit is already included in Stable.\n' >&2
  exit 1
fi
bash scripts/stable-version.sh check "$stable" "$version"
export GIT_AUTHOR_NAME='github-actions[bot]' GIT_COMMITTER_NAME='github-actions[bot]'
export GIT_AUTHOR_EMAIL='41898282+github-actions[bot]@users.noreply.github.com'
export GIT_COMMITTER_EMAIL=$GIT_AUTHOR_EMAIL
git switch --detach "$stable"
if ! git merge --no-ff --no-commit "$candidate"; then
  # Only the version file has a known resolution: the operator's input.
  if ! git rev-parse -q --verify MERGE_HEAD >/dev/null; then
    exit 1
  fi
  if [[ $(git diff --name-only --diff-filter=U) != config/stable.version ]]; then
    printf 'Stable and the selected commit conflict. Open a reviewed PR to reconcile the changes.\n' >&2
    git merge --abort
    exit 1
  fi
fi
# This file selects the release; don't inherit it from a past Stable-to-main merge.
printf '%s\n' "$version" > config/stable.version
git add -- config/stable.version
git commit -m "Promote SourceLab $version to Stable"
