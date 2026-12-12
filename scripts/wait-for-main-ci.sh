#!/usr/bin/env bash
# Wait for main's push CI on one exact commit; never follow a moving ref.
set -euo pipefail

repo=${1:?repository required}
candidate=${2:?full main commit SHA required}
wait_seconds=${3:-5400}
interval=${4:-30}
if [[ ! $candidate =~ ^[0-9a-f]{40}$ || ! $wait_seconds =~ ^[1-9][0-9]*$ || ! $interval =~ ^[1-9][0-9]*$ ]]; then
  printf 'Expected a full commit SHA and positive wait durations.\n' >&2
  exit 1
fi
deadline=$((SECONDS + wait_seconds))
# GitHub can take a moment to queue the push workflow after a merge.
registration_deadline=$((SECONDS + 60))
previous=
seen=false
while :; do
  if ! run=$(gh api --method GET "repos/$repo/actions/workflows/ci.yml/runs" \
    -f branch=main -f event=push -f head_sha="$candidate" -F per_page=1 \
    --jq '.workflow_runs[0] // empty | [.head_sha, .head_branch, .event, .status, (.conclusion // "-"), .html_url] | @tsv'); then
    printf 'Could not look up main CI for %s. Retry the promotion when GitHub Actions is available.\n' "$candidate" >&2
    exit 1
  fi
  if [[ -n $run ]]; then
    seen=true
    IFS=$'\t' read -r sha branch event state result url <<< "$run"
    if [[ $sha != "$candidate" || $branch != main || $event != push ]]; then
      printf 'GitHub did not return main push CI for the requested SHA; refusing to promote.\n' >&2
      exit 1
    fi
    if [[ $state == completed ]]; then
      if [[ $result == success ]]; then
        printf 'Main CI passed for %s: %s\n' "$candidate" "$url"
        exit 0
      fi
      printf 'Main CI for %s finished with %s: %s\n' "$candidate" "$result" "$url" >&2
      printf 'Fix or rerun that CI, or start again with a different tested main commit.\n' >&2
      exit 1
    fi
    if [[ $run != "$previous" ]]; then
      printf 'Waiting for main CI on %s (%s): %s\n' "$candidate" "$state" "$url"
    fi
  elif [[ $seen == false && $SECONDS -ge $registration_deadline ]]; then
    printf 'No main push CI exists for %s. Use the SHA shown on a main push CI run, not a pull request commit SHA.\n' "$candidate" >&2
    exit 1
  elif [[ $seen == false && -z $previous ]]; then
    printf 'Waiting for GitHub to register main push CI for %s.\n' "$candidate"
  fi
  previous=${run:-missing}
  remaining=$((deadline - SECONDS))
  if (( remaining <= 0 )); then
    printf 'Timed out waiting for main CI on %s. Check Actions and retry.\n' "$candidate" >&2
    exit 1
  fi
  sleep "$((interval < remaining ? interval : remaining))"
done
