#!/usr/bin/env bash
# Recover application state between two independently initialized, local-only
# vendor instances. No deployment URL, credential, volume or target is accepted.
set -euo pipefail
umask 077
with_packages=false
if (( $# == 2 )) && [[ $2 == --with-packages ]]; then with_packages=true; fi
case "$#:${1:-}:$with_packages" in
  1:mysql:false|2:mysql:true) image=mysql:8.4; vendor=MYSQL; client=mysql; dump=mysqldump ;;
  1:mariadb:false|2:mariadb:true) image=mariadb:11.8; vendor=MARIADB; client=mariadb; dump=mariadb-dump ;;
  *) echo 'Usage: test-source-mysql-recovery.sh mysql|mariadb [--with-packages]' >&2; exit 2 ;;
esac
for bin in go docker openssl; do command -v "$bin" >/dev/null || { echo "Missing prerequisite: $bin" >&2; exit 2; }; done
for path in "${SOURCELAB_TEST_LORE:-}" "${SOURCELAB_TEST_LORESERVER:-}"; do
  [[ "$path" = /* && -x "$path" ]] || { echo 'Set SOURCELAB_TEST_LORE and SOURCELAB_TEST_LORESERVER to the matching official executables.' >&2; exit 2; }
done
if $with_packages; then
  command -v restic >/dev/null || { echo 'Install restic to qualify package backups.' >&2; exit 2; }
  for name in ${!RESTIC_@}; do unset "$name"; done
  restic version
fi
cd "$(dirname "${BASH_SOURCE[0]}")/.."
# A Docker context can silently select a remote host. Never inherit it.
unset DOCKER_HOST DOCKER_CONTEXT DOCKER_TLS_VERIFY DOCKER_CERT_PATH MYSQL_PWD
socket=/var/run/docker.sock
if [[ -S /run/user/$(id -u)/docker.sock ]]; then socket=/run/user/$(id -u)/docker.sock; fi
[[ -S $socket ]] || { echo 'This rehearsal requires a local Linux Docker daemon.' >&2; exit 2; }
docker=$(command -v docker)
local_docker=("$docker" --host "unix://$socket")
"${local_docker[@]}" pull "$image"
immutable=$("${local_docker[@]}" image inspect --format '{{.Id}}' "$image")
[[ "$immutable" =~ ^sha256:[0-9a-f]{64}$ ]] || exit 2
echo "Fixture vendor image: $image $immutable"
scratch=$(mktemp -d)
ids=()
cleanup() {
  local rc=$?
  trap - EXIT
  if (( ${#ids[@]} )); then "${local_docker[@]}" rm --force --volumes "${ids[@]}" >/dev/null || { echo 'Could not clean up fixture container(s).' >&2; rc=1; }; fi
  rm -rf -- "$scratch"
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
SOURCELAB_DRILL_SQL_ENGINE=$1
SOURCELAB_DRILL_SQL_NONCE=$(openssl rand -hex 12)
SOURCELAB_DRILL_SQL_PASSWORD=$(openssl rand -hex 24)
export SOURCELAB_DRILL_SQL_ENGINE SOURCELAB_DRILL_SQL_NONCE SOURCELAB_DRILL_SQL_PASSWORD
account=drill_${SOURCELAB_DRILL_SQL_NONCE:0:12}; schema=drill_$SOURCELAB_DRILL_SQL_NONCE
mkdir "$scratch/bin"
package_env=()
for role in FROM TO; do
  root_password=$(openssl rand -hex 32)
  {
    printf '%s_ROOT_PASSWORD=%s\n' "$vendor" "$root_password"
    printf '%s_DATABASE=%s\n%s_USER=%s\n%s_PASSWORD=%s\n' "$vendor" "$schema" "$vendor" "$account" "$vendor" "$SOURCELAB_DRILL_SQL_PASSWORD"
  } > "$scratch/setup"
  options=()
  if [[ $1 == mysql ]]; then options+=(--gtid-mode=ON --enforce-gtid-consistency=ON --server-id="$(( 1 + ${#ids[@]} ))"); fi
  id=$("${local_docker[@]}" run --detach --publish 127.0.0.1::3306/tcp --env-file "$scratch/setup" "$immutable" "${options[@]}")
  [[ "$id" =~ ^[0-9a-f]{64}$ ]] || { echo 'Missing unique fixture container ID.' >&2; exit 1; }
  ids+=("$id")
  rm -- "$scratch/setup"
  address=$("${local_docker[@]}" port "$id" 3306/tcp)
  [[ "$address" =~ ^127\.0\.0\.1:([1-9][0-9]{3,4})$ ]] || { echo 'Expected exactly one loopback mapping.' >&2; exit 1; }
  name=SOURCELAB_DRILL_SQL_${role}_PORT
  printf -v "$name" '%s' "${BASH_REMATCH[1]}"; export "$name"
  ping=(env MYSQL_PWD="$SOURCELAB_DRILL_SQL_PASSWORD" "${local_docker[@]}" exec --env MYSQL_PWD "$id" "$client" --no-defaults --protocol=TCP --host=127.0.0.1 --user="$account" "$schema" -e 'SELECT 1')
  for ((i=0;i<120;i++)); do
    if "${ping[@]}" >/dev/null 2>&1; then break; fi
    [[ $("${local_docker[@]}" inspect --format '{{.State.Running}}' "$id") == true ]] || { echo "$role initialization stopped" >&2; exit 1; }
    sleep 1
  done
  "${ping[@]}" >/dev/null
  if $with_packages; then
    # Bootstrap only inside this exact container, over its private socket.
    # SourceLab/restore never receives root credentials. This user's grants
    # cover only these random schemas in ephemeral vendor instances.
    if [[ $role == FROM ]]; then purposes=(SOURCE); else purposes=(FULL RESTIC STANDALONE); fi
    for purpose in "${purposes[@]}"; do
      package_db="${schema}_pkg_${purpose,,}"
      printf "CREATE DATABASE \`%s\` CHARACTER SET utf8mb4; GRANT ALL ON \`%s\`.* TO '%s'@'%%';\n" "$package_db" "$package_db" "$account" |
        env MYSQL_PWD="$root_password" "${local_docker[@]}" exec -i --env MYSQL_PWD "$id" "$client" --no-defaults --protocol=SOCKET --user=root
      package_env+=("SOURCELAB_PACKAGE_TEST_${purpose}_DB=$SOURCELAB_DRILL_SQL_ENGINE://$account:$SOURCELAB_DRILL_SQL_PASSWORD@127.0.0.1:${!name}/$package_db?timeout=5s")
    done
  fi
  unset root_password
done
# Use the actual matching vendor clients, not a parser or a simulated dump.
# Linux host networking preserves the exact host/port that SourceLab supplied.
# Neither client can access host files. Only allow the two generated SQL targets.
for alias in mysql mysqldump; do
  actual=$client; if [[ $alias == mysqldump ]]; then actual=$dump; fi
  {
    printf '#!/usr/bin/env bash\nset -euo pipefail\n'
    printf 'if [[ "$#" != 1 || "$1" != --version ]]; then\n'
    printf '  case " $* " in *" --host=127.0.0.1 "*) ;; *) exit 64;; esac\n'
    printf '  case " $* " in *" --port=%s "*|*" --port=%s "*) ;; *) exit 64;; esac\n' "$SOURCELAB_DRILL_SQL_FROM_PORT" "$SOURCELAB_DRILL_SQL_TO_PORT"
    printf 'fi\n'
    printf 'exec %q --host %q run --rm -i --read-only --cap-drop=ALL --security-opt=no-new-privileges --user %q --network=host --env MYSQL_PWD --entrypoint %q %q --no-defaults "$@"\n' "$docker" "unix://$socket" "$(id -u):$(id -g)" "$actual" "$immutable"
  } > "$scratch/bin/$alias"
  chmod 700 "$scratch/bin/$alias"
done
export PATH="$scratch/bin:$PATH"
export SOURCELAB_DRILL_NEW="$scratch/sourcelab"
go build -o "$SOURCELAB_DRILL_NEW" ./cmd/sourcelab
go test -timeout=10m -count=1 -v ./cmd/sourcelab -run '^TestOfflineMySQLFamilyNativeRestore$' | tee "$scratch/results"
grep -q '^--- PASS: TestOfflineMySQLFamilyNativeRestore ' "$scratch/results"

if $with_packages; then
  test ${#package_env[@]} -eq 4
  env "${package_env[@]}" go test -timeout=7m -count=1 -v ./internal/backup \
    -run '^TestFilesystemPackagesExternalSQLRoundTrip$' | tee "$scratch/package-results"
  for mode in full_archive paired_restic fresh_standalone_sql; do
    grep -qE "^[[:space:]]*--- PASS: TestFilesystemPackagesExternalSQLRoundTrip/$mode " "$scratch/package-results"
  done
fi
