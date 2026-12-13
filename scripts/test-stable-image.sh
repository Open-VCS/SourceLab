#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
fixture=$(mktemp -d)
trap 'rm -rf -- "$fixture"' EXIT
export REGISTRY_TEST="$fixture" PATH="$fixture:$PATH"
cat > "$fixture/docker" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
[[ $1 == buildx && $2 == imagetools ]]
case $3 in
  inspect)
    case $5 in
      '{{.Manifest.Digest}}')
        tag=${6##*:}
        if [[ -f $REGISTRY_TEST/"$tag" ]]; then
          cat "$REGISTRY_TEST/$tag"
        else
          echo 'manifest unknown' >&2
          exit 1
        fi
        ;;
      '{{json .Image}}') cat "$REGISTRY_TEST/version-label" ;;
      *) exit 99 ;;
    esac
    ;;
  create)
    printf '%s\n' "${@:4}" >> "$REGISTRY_TEST/copies"
    source=${!#}
    shift 3
    while [[ $# -gt 1 ]]; do
      [[ $1 == -t ]]
      printf '%s\n' "${source##*@}" > "$REGISTRY_TEST/${2##*:}"
      shift 2
    done
    ;;
  *) exit 99 ;;
esac
MOCK
cat > "$fixture/gh" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
expected=$(cat "$REGISTRY_TEST/approved")
[[ $# == 12 && $1 == attestation && $2 == verify &&
   $3 == "oci://ghcr.io/open-vcs/sourcelab@$expected" &&
   $4 == --repo && $5 == Open-VCS/SourceLab &&
   $6 == --signer-workflow && $7 == Open-VCS/SourceLab/.github/workflows/ci.yml &&
   $8 == --source-ref && $9 == refs/heads/stable &&
   ${10} == --source-digest && ${11} == "$(cat "$REGISTRY_TEST/revision")" &&
   ${12} == --deny-self-hosted-runners ]]
MOCK
chmod +x "$fixture/docker" "$fixture/gh"
repository=Open-VCS/SourceLab
image=ghcr.io/open-vcs/sourcelab
version=0.2.0
printf -v revision '%040d' 1
printf -v digest 'sha256:%064d' 2
printf -v previous 'sha256:%064d' 3
candidate="candidate-$version-$revision"
printf '%s\n' "$previous" > "$fixture/latest"
printf '%s\n' "$revision" > "$fixture/revision"
printf '{"linux/amd64":{"config":{"Labels":{"org.opencontainers.image.version":"0.1.0-stable"}}}}\n' > "$fixture/version-label"
reject() {
  if "$@" >/dev/null 2>&1; then
    printf 'Unexpected success: %s\n' "$*" >&2
    exit 1
  fi
}
run() {
  bash scripts/stable-image.sh "$1" "$repository" "$version" "$revision" "${@:2}"
}
[[ -z $(run probe-candidate) ]]
reject run record-candidate "$digest" # unsigned build is not made reusable
[[ ! -e $fixture/copies && ! -e $fixture/$candidate ]]
printf '%s\n' "$digest" > "$fixture/approved"
run record-candidate "$digest"
[[ $(run probe-candidate) == "$digest" && $(cat "$fixture/latest") == "$previous" ]]
[[ $(cat "$fixture/copies") == "-t"$'\n'"$image:$candidate"$'\n'"$image@$digest" ]]
rm "$fixture/copies"
run record-candidate "$digest"
[[ ! -e $fixture/copies ]]
printf '%s\n' "$previous" > "$fixture/$candidate"
reject run record-candidate "$digest"
reject run promote # tag moved to a digest without this commit's proof
[[ ! -e $fixture/copies && $(cat "$fixture/latest") == "$previous" ]]
printf '%s\n' "$digest" > "$fixture/$candidate"
printf '%040d\n' 9 > "$fixture/revision"
reject run promote # correct bytes, wrong source commit
[[ ! -e $fixture/copies && $(cat "$fixture/latest") == "$previous" ]]
printf '%s\n' "$revision" > "$fixture/revision"
run promote
for tag in latest 0.2.0 v0.2.0; do
  [[ $(cat "$fixture/$tag") == "$digest" ]]
done
[[ $(tail -n 2 "$fixture/copies") == "$image:latest"$'\n'"$image@$digest" ]]
rm "$fixture/copies"
run promote
[[ ! -e $fixture/copies ]]
printf '{"linux/amd64":{"config":{"Labels":{"org.opencontainers.image.version":"0.3.0"}}}}\n' > "$fixture/version-label"
printf '%s\n' "$previous" > "$fixture/latest"
reject run promote
[[ $(cat "$fixture/latest") == "$previous" && ! -e $fixture/copies ]]
printf 'Stable image promotion tests passed.\n'
