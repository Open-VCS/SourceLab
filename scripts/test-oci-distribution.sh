#!/usr/bin/env bash
# Run the local registry contract against the checksum-pinned official binary.
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
version=3.1.4
case "$(uname -s):$(uname -m)" in
  Linux:x86_64) arch=amd64; sum=e8bca42afb26203cab3c82dff2fafdc043d8d7e58e01171fa1726162a4f7d24e ;;
  Linux:aarch64) arch=arm64; sum=5354f954868bf14072f9720d284fa52329ac281339ef427ba844d416935f1bc6 ;;
  *) echo 'The upstream registry drill supports Linux amd64 and arm64.' >&2; exit 1 ;;
esac

scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT
archive="registry_${version}_linux_${arch}.tar.gz"
curl --fail --silent --show-error --location --retry 2 --connect-timeout 10 --max-time 90 \
  --output "$scratch/$archive" "https://github.com/distribution/distribution/releases/download/v$version/$archive"
(cd "$scratch" && printf '%s  %s\n' "$sum" "$archive" | sha256sum -c -)
tar -xzf "$scratch/$archive" -C "$scratch" registry
SOURCELAB_TEST_DISTRIBUTION="$scratch/registry" go test -count=1 -v ./internal/ociregistry
