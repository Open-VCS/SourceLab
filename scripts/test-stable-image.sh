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
chmod +x "$fixture/docker"
image=ghcr.io/open-vcs/sourcelab
version=0.2.0
printf -v revision '%040d' 1
printf -v digest 'sha256:%064d' 2
printf -v previous 'sha256:%064d' 3
[[ -z $(bash scripts/stable-image.sh probe "$image:missing") ]]
printf '%s\n' "$digest" > "$fixture/candidate-$version-$revision"
printf '%s\n' "$previous" > "$fixture/latest"
printf '{"linux/amd64":{"config":{"Labels":{"org.opencontainers.image.version":"0.1.0-stable"}}}}\n' > "$fixture/version-label"
reject() {
  if "$@" >/dev/null 2>&1; then
    printf 'Unexpected success: %s\n' "$*" >&2
    exit 1
  fi
}
reject bash scripts/stable-image.sh promote "$image" "$version" "$revision" "wrong digest"
[[ $(cat "$fixture/latest") == "$previous" && ! -e $fixture/copies ]]
bash scripts/stable-image.sh promote "$image" "$version" "$revision" "Tested: $image@$digest"
for tag in latest 0.2.0 v0.2.0; do
  [[ $(cat "$fixture/$tag") == "$digest" ]]
done
[[ $(tail -n 2 "$fixture/copies") == "$image:latest"$'\n'"$image@$digest" ]]
rm "$fixture/copies"
bash scripts/stable-image.sh promote "$image" "$version" "$revision" "Tested: $image@$digest"
[[ ! -e $fixture/copies ]]
printf '{"linux/amd64":{"config":{"Labels":{"org.opencontainers.image.version":"0.3.0"}}}}\n' > "$fixture/version-label"
printf '%s\n' "$previous" > "$fixture/latest"
reject bash scripts/stable-image.sh promote "$image" "$version" "$revision" "Tested: $image@$digest"
[[ $(cat "$fixture/latest") == "$previous" && ! -e $fixture/copies ]]
printf 'Stable image promotion tests passed.\n'
