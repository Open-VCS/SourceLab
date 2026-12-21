#!/usr/bin/env bash
# Recover application state between two independently initialized, local-only
# vendor instances. No deployment URL, credential, volume or target is accepted.
set -euo pipefail
umask 077
mode=normal
case "${2:-}" in --with-packages) mode=packages;; --historical) mode=historical;; esac
case "$#:${1:-}:$mode" in
  1:mysql:normal|2:mysql:packages|2:mysql:historical) image=mysql:8.4; vendor=MYSQL; client=mysql; dump=mysqldump ;;
  1:mariadb:normal|2:mariadb:packages|2:mariadb:historical) image=mariadb:11.8; vendor=MARIADB; client=mariadb; dump=mariadb-dump ;;
  *) echo 'Usage: test-source-mysql-recovery.sh mysql|mariadb [--with-packages|--historical]' >&2; exit 2 ;;
esac
with_packages=false; if [[ $mode == packages ]]; then with_packages=true; fi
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
for role in FROM TO; do
  root_password=$(openssl rand -hex 32)
  {
    printf '%s_ROOT_PASSWORD=%s\n' "$vendor" "$root_password"
    printf '%s_DATABASE=%s\n%s_USER=%s\n%s_PASSWORD=%s\n' "$vendor" "$schema" "$vendor" "$account" "$vendor" "$SOURCELAB_DRILL_SQL_PASSWORD"
  } > "$scratch/setup"
  options=()
  if [[ $1 == mysql ]]; then
    # The old binary predates safe GTID handling. Reproduce its supported
    # single-server default on FROM; TO and the normal drill keep GTIDs ON.
    gtid=ON
    if [[ $mode == historical && $role == FROM ]]; then gtid=OFF; fi
    options+=(--gtid-mode="$gtid" --enforce-gtid-consistency=ON --server-id="$(( 1 + ${#ids[@]} ))")
  fi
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
export SOURCELAB_DRILL_SQL_UPGRADE=0
if [[ $mode == historical ]]; then
  baseline=b38ebd532b9ed9b51061656c4fa67f5f7bc4805a
  git merge-base --is-ancestor "$baseline" HEAD
  mkdir "$scratch/historical"
  git archive "$baseline" | tar -xf - -C "$scratch/historical"
  export SOURCELAB_DRILL_SQL_UPGRADE=1 SOURCELAB_DRILL_OLD="$scratch/sourcelab-old"
  SOURCELAB_DRILL_BASELINE_LORE_VERSION=$("$scratch/historical/scripts/lore-version.sh")
  export SOURCELAB_DRILL_BASELINE_LORE_VERSION
  (cd "$scratch/historical"; go build -buildvcs=false -o "$SOURCELAB_DRILL_OLD" ./cmd/sourcelab)
  printf 'Historical SourceLab %s with Lore %s → %s with Lore %s (same engine series)\n' "$baseline" "$SOURCELAB_DRILL_BASELINE_LORE_VERSION" "$(git rev-parse HEAD)" "$(scripts/lore-version.sh)"
fi
export SOURCELAB_DRILL_NEW="$scratch/sourcelab"
go build -o "$SOURCELAB_DRILL_NEW" ./cmd/sourcelab
go test -timeout=10m -count=1 -v ./cmd/sourcelab -run '^TestOfflineMySQLFamilyNativeRestore$' | tee "$scratch/results"
grep -q '^--- PASS: TestOfflineMySQLFamilyNativeRestore ' "$scratch/results"

if $with_packages; then
  go test -timeout=7m -count=1 -v ./internal/backup \
    -run '^TestFilesystemPackagesExternalSQLRoundTrip$' | tee "$scratch/package-results"
  for mode in full_archive paired_restic fresh_standalone_sql; do
    grep -qE "^[[:space:]]*--- PASS: TestFilesystemPackagesExternalSQLRoundTrip/$mode " "$scratch/package-results"
  done
fi
