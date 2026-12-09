# Unreal editor package metadata

Enable **Unreal package metadata** in **Server settings → Plugins**, then
open an ordinary, repository-owned `.uasset` or `.umap` at an exact Lore
revision and select **Inspect Unreal package**. This shows the recorded
Unreal Editor version (if present), package name, numeric object version,
and counts and names from the package's import and export tables. At most
64 import and 64 export entries are shown. This is an inspection of one
package header, not a dependency graph, blueprint decompiler, map renderer,
property viewer or change comparison.

The supported first slice is versioned little-endian, uncompressed editor
packages in the tested Unreal 5.1, 5.4, 5.6 and 5.7 header layouts. Tested
fixtures include an Unreal 5.1.0 editor map, editor assets saved by 5.4.4 and
5.6.0, and a verified UE5.7 data table that does not record a writer
version. For that asset the numeric object version is shown, not a guessed
editor release. Cooked, unversioned, unsupported-version, linked, damaged
or oversized files are not inspected. **Raw** and **Download original**
still use the normal permission-checked repository paths.

The 4 MiB limit applies to preview only. SourceLab verifies access and the
exact owned Lore file and its size before staging any bytes. The explicit
action transfers that file and an approximately 96 KiB WASM module to a
browser worker. The worker's policy allows no network; the module has no
imports, is limited to 32 MiB of linear memory, and is terminated after
two seconds of inspection. SourceLab never runs the Unreal parser or a
Rust runtime on the server. Disabling the plugin prevents new preview
requests; no browser parser is started or fetched when the preview is off
or unopened.

## Building and verifying

The official container compiles the module in a separate build stage and
ships only the static browser artifact. When building the frontend
directly from source for a deployment that uses this viewer, install
Rust 1.91.1 with `wasm32-unknown-unknown`, run
`scripts/build-unreal-metadata-wasm.sh`, then build the frontend normally.
The module is generated and ignored by Git. The opt-in setting is
`[preview_plugins] unreal = true` or `SOURCELAB_PREVIEW_UNREAL=true`.

The parser is [rust-uasset 0.2.1](https://docs.rs/rust-uasset/0.2.1/rust_uasset/)
(MIT-0), pinned with checksums in Cargo.lock. Local fixture tests use the
author's crate-supplied data tables and the MIT-licensed
[MassSample](https://github.com/Megafunk/MassSample/blob/ca9825861f35ab4f8e152351de2adb893b51ca70/LICENSE)
project's empty editor map and Mass asset. Download only the pinned
SHA-256-verified fixtures with
`scripts/fetch-unreal-metadata-fixtures.sh /absolute/disposable/directory`.
Set `SOURCELAB_TEST_UNREAL_FIXTURES` to that directory for the browser checks
and the native Lore integration test. No fixture binaries are committed to
SourceLab.
