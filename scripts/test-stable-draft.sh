#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
fixture=$(mktemp -d)
trap 'rm -rf -- "$fixture"' EXIT
export GH_FIXTURE="$fixture" PATH="$fixture:$PATH"
cat > "$fixture/gh" <<'MOCK'
#!/usr/bin/env bash
set -euo pipefail
case "$1 $2" in
  "api repos/Open-VCS/SourceLab/releases?per_page=100") cat "$GH_FIXTURE/releases" ;;
  "release create") printf '%s\n' "$@" >> "$GH_FIXTURE/created" ;;
  *) exit 99 ;;
esac
MOCK
chmod +x "$fixture/gh"
version=0.2.0
printf -v revision '%040d' 1
printf -v digest 'sha256:%064d' 2
printf '[]\n' > "$fixture/releases"
run() { bash scripts/create-stable-draft.sh Open-VCS/SourceLab "$version" "$revision" "$digest"; }
run
grep -Fxq -- '--draft' "$fixture/created"
grep -Fxq -- 'v0.2.0' "$fixture/created"
grep -Fxq -- "$revision" "$fixture/created"
grep -Fq -- "ghcr.io/open-vcs/sourcelab@$digest" "$fixture/created"
rm "$fixture/created"
printf '[{"tag_name":"v0.2.0","target_commitish":"%s","body":"Release notes edited","draft":true}]\n' "$revision" > "$fixture/releases"
run
[[ ! -e $fixture/created ]]
printf '[{"tag_name":"v0.2.0","target_commitish":"different-commit","body":"%s","draft":true}]\n' "$digest" > "$fixture/releases"
if run; then echo 'Accepted a conflicting existing draft.' >&2; exit 1; fi
[[ ! -e $fixture/created ]]
printf 'Stable draft tests passed.\n'
