#!/usr/bin/env bash
# Shared disposable account and repository for both published-image upgrade tests.
fixture_cookies=
fixture_project=
fixture_remote=
fixture_token=
# The two harnesses supply these at runtime before calling any fixture function.
# Set defaults so lint also recognizes the shared API when checked on its own.
engine=${engine:-}
container=${container:-}
origin=${origin:-}
fixture_api() {
  local path=$1 data=${2:-} csrf=${fixture_cookies##*sourcelab_csrf=}
  local -a args=(-fsS -H "Origin: $origin")
  if [[ -n $fixture_cookies ]]; then
    args+=(-H "Cookie: $fixture_cookies" -H "X-CSRF-Token: ${csrf%%;*}")
  fi
  if [[ -n $data ]]; then args+=(-H 'Content-Type: application/json' --data "$data"); fi
  "$engine" exec "$container" curl "${args[@]}" "http://localhost:8080/api/v1/$path"
}
fixture_sign_in() {
  local response payload user_field=
  if [[ $1 == register ]]; then user_field=',"username":"upgrade"'; fi
  payload='{"email":"upgrade@example.test","password":"upgrade-fixture-password"'"$user_field"'}'
  response=$("$engine" exec "$container" curl -fsS -D - -H "Origin: $origin" \
    -H 'Content-Type: application/json' --data "$payload" \
    "http://localhost:8080/api/v1/auth/$1")
  fixture_cookies=$(awk 'tolower($1)=="set-cookie:" {sub(/;.*/, "", $2); printf "%s; ", $2}' <<<"$response")
  [[ $fixture_cookies == *sourcelab_csrf=* ]]
}
fixture_seed() {
  echo "Seeding an account and Lore repository in the published image"
  fixture_sign_in register
  fixture_project=$(fixture_api user/default-project | jq -er .id)
  fixture_remote=$(fixture_api "projects/$fixture_project/repos" \
    '{"slug":"upgrade-fixture","visibility":"private","initialize_readme":true}' |
    jq -er 'select(.provisioning_state == "active").lore_remote_name | select(length > 0)')
  echo "Issuing a read-only native token from the published image"
  fixture_token=$(fixture_api auth/lore-tokens \
    '{"name":"container-upgrade","scopes":"lore:read","expires_in_days":30}' | jq -er .token)
  fixture_read_revision
}
fixture_read_revision() {
  echo "Cloning the private fixture with stock Lore"
  # Variables in this block are expanded inside the container.
  # shellcheck disable=SC2016
  "$engine" exec -i "$container" sh -ec '
    IFS= read -r token
    home=$(mktemp -d "$HOME/.upgrade-fixture.XXXXXXXX")
    trap '\''rm -rf -- "$home"'\'' EXIT
    export HOME="$home" XDG_CONFIG_HOME="$home/config" XDG_DATA_HOME="$home/data"
    # HTTPS authorization and the native transport have separate CAs.
    cat /data/lore/tls/ca.crt >"$home/trusted-cas.pem"
    if [ -f /data/lore/internal-tls/ca.crt ]; then
      cat /data/lore/internal-tls/ca.crt >>"$home/trusted-cas.pem"
    fi
    export SSL_CERT_FILE="$home/trusted-cas.pem"
    lore auth login "$1" --token "$token" --token-type lore --auth-url "$2" \
      --no-browser --non-interactive >/dev/null 2>&1 || {
        echo "Native login with the pre-upgrade token failed" >&2
        exit 1
      }
    lore clone "$1" "$home/clone"
    grep -Fq "upgrade-fixture" "$home/clone/README.md"
  ' -- "lores://localhost:41337/$fixture_remote" "$origin" <<<"$fixture_token"
}
fixture_verify() {
  echo "Checking the account in the upgraded image"
  fixture_sign_in login
  test "$(fixture_api user/default-project | jq -er .id)" = "$fixture_project"
  fixture_read_revision
}
