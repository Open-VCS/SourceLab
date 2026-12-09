# Unreal editor package metadata

Enable **Unreal package metadata** in **Server settings → Plugins**, then
open an ordinary, repository-owned `.uasset` or `.umap` at an exact Lore
revision and select **Inspect Unreal package**. This shows the recorded
Unreal Editor version (if present), package name, numeric object version,
and counts and names from the package's import and export tables. At most
64 import and 64 export entries are shown. The preview also lists recorded
import packages and soft package or object references, grouped by package
path. Script and engine packages appear alongside project and plugin packages.

On a repository **Compare** page or a pull request's **Changes** tab, choose
**Compare Unreal dependencies and properties** for a changed Unreal package. SourceLab loads
only the exact before and after pins (including different paths for renames)
and lists added, removed or differently referenced packages. The operation is
opt-in and uses the same bounded worker and repository file checks above.
A real deletion or addition can have one side; a failed/unsupported read is
not treated as a missing package. If either dependency list exceeds the
256-package comparison budget or cannot be read, no diff is shown.

These are package header references, not a transitive dependency graph or
dependency discovery inside Blueprint logic or property payloads. This is
not a Blueprint decompiler or map renderer. A separate property section
compares supported scalar and object-reference values on exported assets,
Blueprint class-default objects and data table rows when the package parser
can decode them. Nested values, geometry, Blueprint graphs, asset
properties inherited from another package and non-recorded defaults are
not included. The viewer does not load referenced packages or execute
project code. If the supported property parse fails or exceeds 16 selected
exports or 128 values, no scalar comparison is shown. Long or control-character
values and unsupported field types are not rendered as scalar changes.

The supported first slice is versioned little-endian, uncompressed editor
packages in the tested Unreal 5.1, 5.4, 5.6, 5.7 and 5.8 header layouts. Tested
fixtures include an Unreal 5.1.0 editor map, editor assets saved by 5.4.4 and
5.6.0, a verified UE5.7 data table that does not record a writer version,
and a Blueprint package and map stamped UE 5.8.2. For that asset the numeric object version is shown, not a guessed
editor release. Cooked, unversioned, unsupported-version, linked, damaged
or oversized files are not inspected. **Raw** and **Download original**
still use the normal permission-checked repository paths.

The 4 MiB limit applies to preview only. SourceLab verifies access and the
exact owned Lore file and its size before staging any bytes. The explicit
action transfers that file and a bounded WASM module to a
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
project's empty editor map and Mass asset. The UE 5.8.2 fixtures are the
original GRT manager Blueprint and startup map from the MIT-licensed
[RealtimeTerrain project](https://github.com/manndevani/RealtimeTerrain/blob/c279f5f2500bdac6e5a9cdcf7c453a0869539010/LICENSE).
Download only the pinned
SHA-256-verified fixtures with
`scripts/fetch-unreal-metadata-fixtures.sh /absolute/disposable/directory`.
Set `SOURCELAB_TEST_UNREAL_FIXTURES` to that directory for the browser checks
and the native Lore integration test. No fixture binaries are committed to
SourceLab.
