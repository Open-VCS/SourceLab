# Native Linux release rehearsal

Use this rehearsal to build a SourceLab checkout from staged dependencies, without
requiring an OCI image build, registry push, or GitHub during the **build**. The
result is a native Linux amd64/arm64 tarball containing the SourceLab server,
`sourcelabctl`, the production SvelteKit frontend with its compiled Unreal WASM,
the two unchanged official Lore executables, and a SHA-256 file manifest.
The script builds for the host architecture. It does not publish a release, build
an OCI image, start a service, migrate an instance, or attest the source revision.

## Stage reviewed inputs

Use a dedicated Linux build host or a digest-pinned runner image. Match the
Go version in `go.mod`, Node.js 24 with npm, and Rust 1.91.1 with
`wasm32-unknown-unknown`. The build uses Bash, GNU coreutils/findutils, tar and gzip.
Provide a writable executable scratch location with several GiB of headroom for
the compiler caches and working files. The compiler package cache directories used
during preparation must also be available during the build.

While connected, populate the caches for the **same source revision and
architecture**. Use the same Go module cache, npm cache and Cargo home in the
offline build:

```sh
GOTOOLCHAIN=local go mod download
PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm --prefix apps/web ci --no-audit --no-fund
rustup target add --toolchain 1.91.1 wasm32-unknown-unknown
scripts/prepare-unreal-parser.sh
cargo +1.91.1 fetch --locked --target wasm32-unknown-unknown \
  --manifest-path tools/unreal-metadata/Cargo.toml
```

Stage the two official release archives for the runner's architecture using
the same checksum-verified release inputs as the
[production image](DEPLOYMENT.md#build-with-pre-staged-official-lore-archives):

```sh
scripts/lore-release-archives.sh download amd64 /path/to/lore-archives
```

Copy the unchanged archives into the disconnected builder. The packager uses
the same installer as the production image to verify both archive SHA-256 pins
before extracting, then checks the reported versions against
`config/lore.version`. It never downloads Lore or uses binaries from `PATH`.

## Build and verify

From the checkout with the staged caches available, run:

```sh
mkdir -p /path/to/release-output
scripts/build-linux-bundle.sh /path/to/lore-archives \
  /path/to/release-output/sourcelab-linux-amd64.tar.gz
```

The script uses Go, npm and Cargo offline modes and does not require a Git
checkout. Its build workspaces are temporary and separate from the source. For
a strict network-disabled rehearsal, run it in the existing no-network Runner
container; offline language-tool flags are not an OS network boundary for code
run by a compiler or package lifecycle script.

Keep the printed outer archive digest with the exact Lore revision and pinned
build image ID in the run log. Before using the bundle, match the expected
outer digest and verify the content manifest in a disposable extraction:

```sh
mkdir unpacked
tar -xzf /path/to/release-output/sourcelab-linux-amd64.tar.gz -C unpacked
cd unpacked/sourcelab-linux-amd64
sha256sum -c SHA256SUMS
bin/lore --version
bin/loreserver --version
```

To check the assembled application in a disposable directory, configure
`SOURCELAB_CONFIG_FILE`, `SOURCELAB_WEB_DIR`, `SOURCELAB_LORE_BIN` and
`SOURCELAB_LORE_SERVER_BINARY` to absolute paths and run `bin/sourcelab` on
loopback. Use a fresh database and Lore store, not deployment data. To test
native TLS authentication, pushes and read-only denial against these exact
packaged Lore binaries, run the existing integration from the source checkout:

```sh
SOURCELAB_TEST_LORE=/absolute/path/to/unpacked/sourcelab-linux-amd64/bin/lore \
SOURCELAB_TEST_LORESERVER=/absolute/path/to/unpacked/sourcelab-linux-amd64/bin/loreserver \
  go test ./cmd/sourcelab -run '^TestOfficialLoreTLSDiscoveryPATClonePushAndScope$' -count=1 -v
```

## Run it in SourceLab Runner

Preload the build image and bake in only the staged, non-secret inputs and
toolchains. Do not mount a Docker socket or registry credentials in the build.
In the image's build command, set the cache environment and copy any cache
that needs writes into the job's private, writable work directory. Put `TMPDIR`
there too: the runner's `/tmp` is small and non-executable. Use
`SOURCELAB_ARTIFACT_DIR` for the final archive, not for intermediate build files.

On a dedicated, operator-trusted runner, a version 2 pinned repository pipeline
can call the script as a stage after lint/test. Commit the following shape only
once the image provides all its inputs and cache environment. The explicit
shell is for expanding the runner-provided artifact path:

```yaml
version: 2
stages: [package]
jobs:
  - name: native-bundle
    stage: package
    steps:
      - [sh, -ec, 'scripts/build-linux-bundle.sh /inputs/lore-archives "$SOURCELAB_ARTIFACT_DIR/sourcelab-linux.tar.gz"']
```

Configure memory, work tmpfs, timeout and local artifact retention for this build
size, and leave headroom for the native checkout on the runner host. The full
tarball exceeds the current 4 MiB forge-managed artifact upload limit; retrieve
it from the runner's private local artifacts instead. This is a package
rehearsal, not evidence that a given physical runner, its Docker resource
controllers, release publishing or storage integration is working.
