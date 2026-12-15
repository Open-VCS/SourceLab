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

# The CI entry point compares independent, credential-free shallow checkouts.
# Neither checkout needs to have obtained the other's commit.
(
  checkouts=$(mktemp -d)
  trap 'rm -rf -- "$checkouts"' EXIT
  release=$(git rev-parse HEAD)
  git branch initial-release "$release"
  git clone -q --depth 1 --branch stable "file://$fixture" "$checkouts/prior"
  git clone -q --depth 1 --branch initial-release "file://$fixture" "$checkouts/candidate"
  cd "$checkouts/candidate"
  reject git cat-file -e "$stable^{commit}"
  bash "$scripts/stable-version.sh" check-checkout "$checkouts/prior" "$stable"
  reject git cat-file -e "$stable^{commit}"
  reject bash "$scripts/stable-version.sh" check-checkout "$checkouts/prior" "$release"
  reject bash "$scripts/stable-version.sh" check-checkout "$checkouts/prior" 0000000000000000000000000000000000000000
  reject bash "$scripts/stable-version.sh" check-checkout "$checkouts/missing" "$stable"
  git clone -q --depth 1 --branch initial-release "file://$fixture" "$checkouts/already-released"
  reject bash "$scripts/stable-version.sh" check-checkout "$checkouts/already-released" "$release"
)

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

# Hosted PR creation policy must never hide an unexpected failure.
cat > "$fixture/gh" <<'FIXTURE'
#!/usr/bin/env bash
set -euo pipefail
[[ $1 == pr && $2 == create && $3 == --repo && $4 == example/forge ]]
[[ $5 == --base && $6 == stable && $7 == --head && $8 == promote/stable-0.1.0-42 ]]
case "$GH_FIXTURE" in
  success) printf 'https://github.com/example/forge/pull/23\n' ;;
  blocked) printf 'pull request create failed: GraphQL: GitHub Actions is not permitted to create or approve pull requests (createPullRequest)\n' >&2; exit 1 ;;
  other) printf 'unexpected API failure\n' >&2; exit 1 ;;
esac
FIXTURE
chmod +x "$fixture/gh"
export PATH="$fixture:$PATH" GITHUB_STEP_SUMMARY="$fixture/summary"
open_pr() {
  GH_FIXTURE="$1" bash "$scripts/open-stable-promotion-pr.sh" \
    example/forge promote/stable-0.1.0-42 "$candidate" 0.1.0
}
open_pr success
grep -F 'Opened Stable promotion PR: https://github.com/example/forge/pull/23' "$GITHUB_STEP_SUMMARY"
open_pr blocked
grep -F 'https://github.com/example/forge/compare/stable...promote/stable-0.1.0-42?expand=1' "$GITHUB_STEP_SUMMARY"
if open_pr other; then
  echo 'Unexpected PR creation failure must not be treated as success' >&2
  exit 1
fi
