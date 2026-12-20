#!/usr/bin/env bash
# Verify SourceLab CI artifact operations against a disposable, TLS-verified RustFS.
set -euo pipefail
umask 077
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
: "${SOURCELAB_TEST_RUSTFS:?Set the absolute path to the official RustFS 1.0.7 binary}"
if [[ "$SOURCELAB_TEST_RUSTFS" != /* || ! -x "$SOURCELAB_TEST_RUSTFS" || "$(id -u)" == 0 ]]; then
  echo 'Use an absolute RustFS executable path and run as an unprivileged user.' >&2
  exit 2
fi
if ! "$SOURCELAB_TEST_RUSTFS" --version | grep -Fq '1.0.7'; then
  echo 'The fixture requires the official RustFS 1.0.7 release.' >&2
  exit 2
fi
for bin in python3 openssl curl; do
  command -v "$bin" >/dev/null || { echo "Missing fixture prerequisite: $bin" >&2; exit 2; }
done
scratch=$(mktemp -d)
pid=''
cleanup() {
  local status=$?
  trap - EXIT
  if [[ -n $pid ]]; then kill -INT "$pid" 2>/dev/null || :; wait "$pid" || :; fi
  if (( status != 0 )); then tail -n 30 "$scratch/rustfs.log" >&2 || :; fi
  rm -rf -- "$scratch"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
port=$(python3 - <<'PY'
import socket
with socket.socket() as s:
    s.bind(("127.0.0.1", 0))
    print(s.getsockname()[1])
PY
)
mkdir -- "$scratch/tls" "$scratch/objects"
cert="$scratch/tls/rustfs_cert.pem"
key="$scratch/tls/rustfs_key.pem"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=SourceLab CI artifact fixture' \
  -addext 'subjectAltName=IP:127.0.0.1' -addext 'basicConstraints=critical,CA:TRUE' \
  -keyout "$key" -out "$cert" >/dev/null 2>&1
access=sourcelab-fixture-access
secret=sourcelab-fixture-secret-for-local-testing
(
  cd -- "$scratch"
  exec env -i PATH="$PATH" HOME="$scratch" RUSTFS_ACCESS_KEY="$access" RUSTFS_SECRET_KEY="$secret" \
    RUSTFS_REGION=us-east-1 RUSTFS_CONSOLE_ENABLE=false "$SOURCELAB_TEST_RUSTFS" server \
    --address "127.0.0.1:$port" --tls-path "$scratch/tls" "$scratch/objects"
) >"$scratch/rustfs.log" 2>&1 &
pid=$!
endpoint="https://127.0.0.1:$port"
aws=(curl --noproxy '*' --connect-timeout 1 --max-time 3 --silent --show-error --fail
  --cacert "$cert" --aws-sigv4 'aws:amz:us-east-1:s3' --user "$access:$secret")
for ((attempt=0; attempt<100; attempt++)); do
  if "${aws[@]}" "$endpoint/" >/dev/null 2>&1; then break; fi
  kill -0 "$pid"
  sleep 0.1
done
"${aws[@]}" -X PUT "$endpoint/sourcelab-ci-artifacts" >/dev/null
bundle="$scratch/ca-bundle.pem"
if [[ -r ${SSL_CERT_FILE:-/etc/ssl/certs/ca-certificates.crt} ]]; then
  cat -- "${SSL_CERT_FILE:-/etc/ssl/certs/ca-certificates.crt}" >"$bundle"
fi
printf '\n' >>"$bundle"
cat -- "$cert" >>"$bundle"
export SSL_CERT_FILE="$bundle" SOURCELAB_TEST_S3_CA_BUNDLE="$bundle" SOURCELAB_TEST_S3_ENDPOINT="$endpoint"
export NO_PROXY="${NO_PROXY:+$NO_PROXY,}127.0.0.1" no_proxy="${no_proxy:+$no_proxy,}127.0.0.1"
go test -v -count=1 -run '^TestCIPoolDAGS3' ./internal/repoapi

if [[ -n "${SOURCELAB_TEST_LORE:-}" || -n "${SOURCELAB_TEST_LORESERVER:-}" ]]; then
  : "${SOURCELAB_TEST_LORE:?Set both official Lore paths for the process-restart proof}"
  : "${SOURCELAB_TEST_LORESERVER:?Set both official Lore paths for the process-restart proof}"
  go test -v -count=1 -run '^TestOfficialLoreS3CIArtifactSurvivesProcessRestart$' ./cmd/sourcelab
fi
