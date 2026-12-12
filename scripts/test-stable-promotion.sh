#!/usr/bin/env bash
set -euo pipefail
scripts=$(cd "$(dirname "$0")" && pwd)
fixture=$(mktemp -d)
trap 'rm -rf -- "$fixture"' EXIT
cd "$fixture"
git init -q -b main
git config user.name 'Stable promotion test'
git config user.email stable@example.test
mkdir -p config scripts
cp "$scripts"/{image-build-identity,prepare-stable-promotion,stable-version}.sh scripts/
printf 'original\n' > shared
git add .
git commit -qm initial
initial=$(git rev-parse HEAD)

git switch -qc stable
printf 'Stable-only hotfix\n' > hotfix
git add hotfix
git commit -qm hotfix
stable=$(git rev-parse HEAD)

git switch -q main
printf 'selected features\n' > features
git add features
git commit -qm features
candidate=$(git rev-parse HEAD)
printf 'not selected\n' > later
git add later
git commit -qm later
main=$(git rev-parse HEAD)

reject() {
  if "$@" >/dev/null 2>&1; then
    printf 'Unexpected success: %s\n' "$*" >&2
    exit 1
  fi
}

reject bash scripts/prepare-stable-promotion.sh "$stable" "$stable" 0.1.0 "$main"
reject bash scripts/prepare-stable-promotion.sh "$initial" "$stable" 0.1.0 "$main"
reject bash scripts/image-build-identity.sh refs/heads/stable
reject bash scripts/stable-version.sh check "$stable" 01.0.0
reject bash scripts/stable-version.sh check "$stable" 0.0.0
reject bash scripts/stable-version.sh check "$stable" 0.1.0-rc.1
bash scripts/prepare-stable-promotion.sh "$candidate" "$stable" 0.1.0 "$main"
[[ $(git show -s --format=%P HEAD) == "$stable $candidate" ]]
[[ $(bash scripts/stable-version.sh read HEAD) == 0.1.0 ]]
identity=$(bash scripts/image-build-identity.sh refs/heads/stable)
grep -Fxq 'version=0.1.0' <<< "$identity"
grep -Fxq 'stable=true' <<< "$identity"
grep -Fxq 'dev=false' <<< "$identity"
grep -Fxq "revision=$(git rev-parse HEAD)" <<< "$identity"
[[ -f hotfix && -f features && ! -e later ]]
[[ $(git rev-parse stable) == "$stable" && $(git rev-parse main) == "$main" ]]
reject bash scripts/stable-version.sh check HEAD 0.1.0
reject bash scripts/stable-version.sh check HEAD 0.0.99
for version in 0.1.1 0.2.0 1.0.0; do
  bash scripts/stable-version.sh check HEAD "$version"
done

git switch -q stable
printf 'changed on Stable\n' > shared
git commit -qam stable-change
conflicting_stable=$(git rev-parse HEAD)
git switch -q main
printf 'changed on main\n' > shared
git commit -qam main-change
conflicting_main=$(git rev-parse HEAD)
reject bash scripts/prepare-stable-promotion.sh "$conflicting_main" "$conflicting_stable" 1.0.0 "$conflicting_main"
[[ $(git rev-parse HEAD) == "$conflicting_stable" && -z $(git status --short) ]]
printf 'Stable promotion tests passed.\n'
