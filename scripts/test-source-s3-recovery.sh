#!/usr/bin/env bash
# Run a loopback-only recovery rehearsal. Never accepts deployment URLs,
# credentials, database names, buckets, certificates, or storage paths.
set -euo pipefail
umask 077
forge=false
case "$#:${1:-}" in
  0:) ;;
  1:--with-lore) forge=true ;;
  *) echo "Usage: $0 [--with-lore]" >&2; exit 2 ;;
esac
if "$forge"; then
  for bin in "${SOURCELAB_TEST_LORE:-}" "${SOURCELAB_TEST_LORESERVER:-}"; do
    [[ "$bin" = /* && -x "$bin" ]] || { echo 'Set absolute paths to both pinned Lore executables.' >&2; exit 2; }
  done
fi
: "${SOURCELAB_TEST_RUSTFS:?Set an absolute path to the RustFS 1.0.7 binary}"
if [[ "$SOURCELAB_TEST_RUSTFS" != /* || ! -x "$SOURCELAB_TEST_RUSTFS" ]]; then
  echo 'RustFS must be an absolute executable path.' >&2
  exit 2
fi
if [[ "$(id -u)" == 0 ]]; then
  echo 'Run as an unprivileged user: PostgreSQL refuses to start as root.' >&2
  exit 2
fi
for bin in go python3 curl openssl initdb postgres pg_dump psql; do
  command -v "$bin" >/dev/null || { echo "Missing prerequisite: $bin" >&2; exit 2; }
done
cd "$(dirname "${BASH_SOURCE[0]}")/.."
scratch="$(mktemp -d)"
pg_pid='' s3_pid=''
cleanup() {
  local status=$?
  trap - EXIT
  for pid in "$s3_pid" "$pg_pid"; do
    if [[ -n "$pid" ]]; then
      kill -INT "$pid" 2>/dev/null || :
      wait "$pid" || :
    fi
  done
  if (( status != 0 )); then
    echo 'Disposable service log tails:' >&2
    tail -n 20 "$scratch"/{postgres,rustfs}.log >&2 || :
  fi
  rm -rf -- "$scratch"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Keep the test independent of inherited libpq/pipeline configuration.
for name in ${!PG@} ${!RUSTFS_@}; do
  unset "$name"
done
read -r pg_port s3_port < <(python3 - <<'PY'
import socket
with socket.socket() as pg, socket.socket() as s3:
    pg.bind(("127.0.0.1", 0))
    s3.bind(("127.0.0.1", 0))
    print(pg.getsockname()[1], s3.getsockname()[1])
PY
)
mkdir "$scratch"/{tls,objects}
password="$(openssl rand -hex 24)"
printf '%s\n' "$password" > "$scratch/password"
initdb -D "$scratch/database" -U sourcelab_fixture --auth-local=scram-sha-256 \
  --auth-host=scram-sha-256 --pwfile="$scratch/password" --no-locale --encoding=UTF8 \
  > "$scratch/postgres.log" 2>&1
rm -f -- "$scratch/password"
postgres -D "$scratch/database" -h 127.0.0.1 -p "$pg_port" -k '' \
  >> "$scratch/postgres.log" 2>&1 &
pg_pid=$!
pg_local=(env PGPASSWORD="$password" psql -X --no-password --host=127.0.0.1 --port="$pg_port" --username=sourcelab_fixture --dbname=postgres --set=ON_ERROR_STOP=1)
for ((attempt=0; attempt<100; attempt++)); do
  if "${pg_local[@]}" -c 'SELECT 1' >/dev/null 2>&1; then break; fi
  kill -0 "$pg_pid"
  sleep 0.1
done
"${pg_local[@]}" <<'SQL'
CREATE DATABASE sourcelab_fixture_source;
CREATE DATABASE sourcelab_fixture_full;
CREATE DATABASE sourcelab_fixture_standalone;
SQL

openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=SourceLab S3 drill' \
  -addext 'subjectAltName=IP:127.0.0.1' -addext 'basicConstraints=critical,CA:TRUE' \
  -keyout "$scratch/tls/rustfs_key.pem" -out "$scratch/tls/rustfs_cert.pem" > /dev/null 2>&1
endpoint="https://127.0.0.1:$s3_port"
access=sourcelab-fixture-access
secret=sourcelab-fixture-secret-for-local-testing
(
  cd "$scratch"
  exec env RUSTFS_ACCESS_KEY="$access" RUSTFS_SECRET_KEY="$secret" RUSTFS_REGION=us-east-1 \
    RUSTFS_CONSOLE_ENABLE=false "$SOURCELAB_TEST_RUSTFS" server \
    --address "127.0.0.1:$s3_port" --tls-path "$scratch/tls" "$scratch/objects"
) > "$scratch/rustfs.log" 2>&1 &
s3_pid=$!
aws=(curl --noproxy '*' --connect-timeout 1 --max-time 3 --silent --show-error --fail
  --cacert "$scratch/tls/rustfs_cert.pem" --aws-sigv4 'aws:amz:us-east-1:s3' --user "$access:$secret")
for ((attempt=0; attempt<100; attempt++)); do
  if "${aws[@]}" "$endpoint/" >/dev/null 2>&1; then break; fi
  kill -0 "$s3_pid"
  sleep 0.1
done
for bucket in sourcelab-primary sourcelab-destination; do
  "${aws[@]}" -X PUT "$endpoint/$bucket" >/dev/null
done
bundle="$scratch/ca-bundle.pem"
if [[ -r "${SSL_CERT_FILE:-/etc/ssl/certs/ca-certificates.crt}" ]]; then
  cat "${SSL_CERT_FILE:-/etc/ssl/certs/ca-certificates.crt}" > "$bundle"
fi
# Some custom CA bundles lack a trailing newline. Keep PEM blocks separate.
printf "\n" >> "$bundle"
cat "$scratch/tls/rustfs_cert.pem" >> "$bundle"
# Only the disposable fixture process inherits these generated credentials.
dsn="postgres://sourcelab_fixture:$password@127.0.0.1:$pg_port"
export SOURCELAB_TEST_S3_PG_SOURCE="$dsn/sourcelab_fixture_source?sslmode=disable"
export SOURCELAB_TEST_S3_PG_FULL="$dsn/sourcelab_fixture_full?sslmode=disable"
export SOURCELAB_TEST_S3_PG_STANDALONE="$dsn/sourcelab_fixture_standalone?sslmode=disable"
export SOURCELAB_TEST_S3_ENDPOINT="$endpoint" SSL_CERT_FILE="$bundle"
export NO_PROXY="${NO_PROXY:+$NO_PROXY,}127.0.0.1" no_proxy="${no_proxy:+$no_proxy,}127.0.0.1"
printf 'SourceLab checkout: %s\n' "$(git rev-parse HEAD)"
go test -timeout=5m -count=1 -v ./internal/backup \
  -run '^TestS3Packages(Postgres)?ArchivingAndRecovery$'

if "$forge"; then
  "${pg_local[@]}" <<'SQL'
CREATE DATABASE sourcelab_fixture_forge_source;
CREATE DATABASE sourcelab_fixture_forge_restored;
SQL
  export SOURCELAB_TEST_PG_FORGE_SOURCE="$dsn/sourcelab_fixture_forge_source?sslmode=disable"
  export SOURCELAB_TEST_PG_FORGE_RESTORED="$dsn/sourcelab_fixture_forge_restored?sslmode=disable"
  export SOURCELAB_TEST_PG_FORGE_CA="$scratch/tls/rustfs_cert.pem"
  export SOURCELAB_TEST_PG_FORGE_BINARY="$scratch/sourcelab"
  go build -o "$SOURCELAB_TEST_PG_FORGE_BINARY" ./cmd/sourcelab
  go test -count=1 -v -timeout=5m ./cmd/sourcelab -run '^TestPostgresS3LocalLoreRecovery$' | tee "$scratch/forge-test.log"
  grep -q '^--- PASS: TestPostgresS3LocalLoreRecovery ' "$scratch/forge-test.log"
fi
