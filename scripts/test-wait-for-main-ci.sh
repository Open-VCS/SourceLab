#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
export FIXTURE="$work"
export EXPECTED=1234567890123456789012345678901234567890
export PATH="$work:$PATH"

cat > "$work/gh" <<'FIXTURE'
#!/usr/bin/env bash
set -euo pipefail
[[ $1 == api && $2 == --method && $3 == GET && $4 == repos/example/forge/actions/workflows/ci.yml/runs ]]
[[ $6 == branch=main && $8 == event=push && ${10} == "head_sha=$EXPECTED" && ${12} == per_page=1 ]]
[[ ${13} == --jq ]]
response=$(head -n 1 "$FIXTURE/queue")
tail -n +2 "$FIXTURE/queue" > "$FIXTURE/remaining"
mv "$FIXTURE/remaining" "$FIXTURE/queue"
printf '%s\n' "$response" >> "$FIXTURE/queries"
case "$response" in
  api-error) exit 14 ;;
  none) printf '{"workflow_runs":[]}' ;;
  *) IFS=, read -r sha branch event status conclusion <<< "$response"
     jq -n --arg sha "$sha" --arg branch "$branch" --arg event "$event" --arg status "$status" --arg conclusion "$conclusion" \
       '{workflow_runs:[{head_sha:$sha,head_branch:$branch,event:$event,status:$status,conclusion:(if $conclusion == "" then null else $conclusion end),html_url:"https://github.com/example/forge/actions/runs/42"}]}' ;;
esac | jq -r "${14}"
FIXTURE
chmod +x "$work/gh"
run() {
  : > "$work/queries"
  printf '%s\n' "$@" > "$work/queue"
  bash scripts/wait-for-main-ci.sh example/forge "$EXPECTED" 5 1 > "$work/output" 2>&1
}
fail() {
  local expected=$1
  shift
  if run "$@"; then
    echo "Unexpected success in $expected" >&2
    exit 1
  fi
  grep -F "$expected" "$work/output"
}
run none "$EXPECTED,main,push,queued," "$EXPECTED,main,push,in_progress," "$EXPECTED,main,push,completed,success"
[[ $(wc -l < "$work/queries") == 4 ]]
grep -F 'Main CI passed' "$work/output"
fail 'finished with failure' "$EXPECTED,main,push,completed,failure"
fail 'finished with cancelled' "$EXPECTED,main,push,completed,cancelled"
fail 'refusing to promote' "$EXPECTED,main,pull_request,completed,success"
fail 'refusing to promote' "$EXPECTED,stable,push,completed,success"
fail 'refusing to promote' "0000000000000000000000000000000000000000,main,push,completed,success"
fail 'Could not look up main CI' api-error
printf 'none\nnone\nnone\n' > "$work/queue"
if bash scripts/wait-for-main-ci.sh example/forge "$EXPECTED" 1 1 > "$work/output" 2>&1; then
  echo 'Missing CI must never promote' >&2
  exit 1
fi
grep -F 'Timed out waiting for main CI' "$work/output"
