# Unreal Engine Asset Inspector

Enable **Unreal Engine Asset Inspector** in **Server settings → Plugins**, then
open an ordinary, repository-owned `.uasset` or `.umap` at an exact Lore
revision. The inline inspector shows the recorded
Unreal Editor version (if present), package name, numeric object version,
and counts and names from the package's import and export tables. At most
64 import and 64 export entries are shown. The preview also lists recorded
import packages and soft package or object references, grouped by package
path. Script and engine packages appear alongside project and plugin packages.

In a pull request's **Changes** tab, an enabled comparison opens automatically
when its changed Unreal file is visible. Only one comparison is active at a
time: scroll to another file or select it from **Changed files**. Use **Hide
Unreal comparison** to stop or dismiss a preview. The repository **Compare**
page still opens comparisons on demand. Both use the same bounded worker and
load only the pinned before and after revisions, including the correct paths
for renames.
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

The 4 MiB limit applies to preview only. VersionLab verifies access and the
exact owned Lore file and its size before staging any bytes. Opening an eligible
file transfers it and a bounded WASM module to a browser worker. The worker's policy allows no network; the module has no
imports, is limited to 32 MiB of linear memory, and is terminated after
two seconds of inspection. VersionLab never runs the Unreal parser or a
Rust runtime on the server. Disabling the plugin prevents new preview
requests; no browser parser is started or fetched when the preview is off
or no eligible file is open.

## Building and verifying

The official container compiles the module in a separate build stage and
ships only the static browser artifact. When building the frontend
directly from source for a deployment that uses this viewer, install
Rust 1.91.1 with `wasm32-unknown-unknown`, run
`scripts/build-unreal-metadata-wasm.sh`, then build the frontend normally.
The module is generated and ignored by Git. The opt-in setting is
`[preview_plugins] unreal = true` or `VERSIONLAB_PREVIEW_UNREAL=true`.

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
Set `VERSIONLAB_TEST_UNREAL_FIXTURES` to that directory for the browser checks
and the native Lore integration test. To run the compiled file view against
the real repository API, set the native Lore binary variables and run from
the repository root after building the WASM and web app:

```sh
VERSIONLAB_TEST_UNREAL_WEB_ROOT="$PWD/apps/web/build" \
VERSIONLAB_TEST_UNREAL_BROWSER="$PWD/apps/web/scripts/native-unreal-file-browser.mjs" \
go test ./internal/repoapi -run TestOfficialUnrealPreviewOwnExactRevision -v
```

No fixture binaries are committed to VersionLab.

## Editor graphs and authored material overrides

Enable **Unreal Engine Asset Inspector** in Server settings → Plugins. Open a
supported Unreal package in the repository browser to see the inspector. In repository Compare or pull request Changes, expand the
Unreal comparison to view the exact two Lore revisions. The two panes use
the same zoom and position. Choose a graph, then select a node to inspect
its pin names, types and saved defaults. Drag the canvas with a mouse or
use the keyboard-accessible zoom and pan buttons.

- **Blueprint graphs:** Supported editor K2 graphs show stored node
  identities and coordinates, typed pins, and resolved serialized links.
  Added/removed nodes and wires are marked only when both required snapshots
  decoded completely. On partial snapshots, only changes seen on both
  sides are marked; missing records are not reported as deleted.
- **Materials:** The graph uses saved material expressions and editor
  connections, including their exact linked output slots. It does not
  compile or render a shader or load other packages.
- **Constant material instances:** The comparison shows the parent path and
  directly authored scalar, texture and supported vector overrides keyed
  by name and layer association. It does not evaluate inherited values,
  render textures, or substitute a graph for an instance.
- **Animation and Widget Blueprints:** Supported Animation Graphs include
  saved pose wires. Supported UMG event graphs include saved Blueprint
  pins and connections, not the UMG Designer layout. No animation or widget
  is run or rendered.
- **MetaSounds:** Source graphs use saved frontend nodes, vertices and links.
  Only supported/default pages are shown; audio is not run or previewed.

The viewer uses a request-scoped browser worker and the same authorized,
revision-pinned asset endpoint as metadata inspection. Package bytes are
never executed. Discovery and rendering are opt-in, have bounded record and
byte counts, and do not fetch asset dependencies or launch Unreal Editor.
This is not the Unreal editor: cooked, stripped, unsupported, and oversized
packages may have no graphs or a partial result. The existing raw/download
paths remain available. When a node lacks an editor position, the visualizer
places it for display without recording or comparing a guessed coordinate.

The test fixture script downloads hash-pinned authored packages and their
licences to a temporary directory. It does not add binary assets to Git.
Coverage includes UE 5.7.1/5.8.2 versions of the same Blueprint changing a
saved default without changing its wires, real 5.8.2 material expression
wiring and overrides, two revisions of a UE 5.0.3 MetaSound with stored node moves,
a UE 5.8.0 MetaSound Source, a UE 5.8.4 Animation Blueprint, and an
uncooked UE 5.0.3 Widget Blueprint event graph. Graph support is verified for those fixtures, not all editor or
custom-plugin serialization versions.

## UMG widget hierarchy

The inspector displays the authored widget hierarchy of supported editor
Widget Blueprints. It follows the source Blueprint's `WidgetTree.RootWidget`
and each panel's saved `Slots` and slot `Content`, rather than generated-class
duplicates or a guessed visual arrangement. Inspect the widget name, class,
and slot class in recorded order. If a reference is unreadable or a traversal
limit is reached, the visible tree is marked partial. A hierarchy is displayed
only where a valid authored root is available.

VersionLab does not render the Designer canvas or resolve custom widget classes,
layout defaults, styles, bindings or assets. The current tree is a single
revision view, not a hierarchy diff. The first tested panel fixture is the
MIT Concordia `TackPlayer_HUD` UE 5.0.3 Widget Blueprint, with a Canvas Panel,
a nested Horizontal Box and 12 ordered child widgets. The plugin ID `unreal`,
configuration key, environment variable and existing enablement are unchanged.

### Blueprint graph conflicts in pull requests

When Lore reports a merge conflict for an Unreal file modified at the same
path on both branches, VersionLab uses Lore’s reported common ancestor to
compare the exact ancestor, target and source versions. The side-by-side
Blueprint graph highlights differently changed decoded fields of the same
stored node or pin. Select a conflict to see all three recorded values.
Identical edits and changes to different fields aren’t marked as node
conflicts. Unreadable fields, unknown identities, moves and unsupported graph
formats are not guessed. A native file conflict remains a conflict even when
VersionLab can’t verify an overlapping graph edit. This is review evidence,
not an in-browser Unreal asset merge. The Unreal Asset Inspector must be enabled.
