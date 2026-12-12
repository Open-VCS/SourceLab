# Pinned GLB, glTF and OBJ geometry previews

Enable the corresponding [preview plugin](PREVIEW_PLUGINS.md) in Server settings first; previews are off by default.


Open a tracked `.glb`, self-contained `.gltf`, or geometry-only `.obj` in the repository browser and
select **Open 3D preview**.
Drag to orbit and pinch to zoom, or use the controls below the canvas. Focus
the canvas and use arrow keys to orbit, plus and minus to zoom, and Home to
reset. **Download original** still downloads the exact selected revision.

This is a geometry viewer, not a complete glTF renderer. It accepts glTF
2.0 with one embedded buffer, one static scene, and ordinary
triangles with tightly packed float positions and optional normals. Colors
show surface direction, not source materials. Use a stripped geometry export.
Authored materials, UVs, URIs, embedded images, extensions, compression, sparse
accessors, morphs, skins, animation and Unreal assets are not supported.

For JSON `.gltf`, the one geometry buffer must be an inline base64 data URI
(`application/octet-stream` or `application/gltf-buffer`) containing exactly
the declared bytes. The isolated browser frame normalizes that container
before applying the same scene guards as GLB. The original file is not
modified and a separate `.bin`, texture, MTL or other external resource is
never requested. JSON glTF support is for single-file preview; the
before/after view below is for GLB.

Triangulated OBJ is also supported in the single-file viewer. Export geometry
only: positions, optional normals and UV coordinates, object/group names and
smoothing flags. Faces must be triangles referencing previously declared
coordinates; ordinary positive and relative negative references work. Remove
material and texture statements, and triangulate or remove polygons, curves,
lines and points. UVs are not displayed as textures. No MTL or other resource
is fetched. The browser admits at most 4 MiB of UTF-8 text, 128,000 lines of
up to 512 characters, 100,000 input coordinate records or expanded vertices,
and bounded groups/draw calls before rendering with Three.js OBJLoader.

Only the viewer is limited: 8 MiB per original GLB or glTF file, 256 KiB of JSON metadata
(excluding the inline base64 buffer in `.gltf`), an ordinary file of
at most 16 path components in the repository's own tree, two active native
preview requests, and a 30-second native hydration deadline. The validated
scene budget is 128 nodes (16 levels), 64 draw calls, 100,000 vertices and
triangles counting instances, 16 MiB of declared accessor bytes, and a canvas
of at most one million pixels at device pixel ratio capped at 1.5. A browser
abandons a preview that cannot start within 35 seconds.

The page fetches the immutable revision and transfers verified-length bytes
to an opaque sandboxed frame over a dedicated channel. The frame runs only
hash-authorized Three.js (MIT; licence embedded in the viewer HTML), the
official GLTFLoader and OrbitControls, and VersionLab's admission policy. CSP
blocks connections, images, media, nested frames and workers, and the loader's
URL resolver separately refuses asset URLs. There is no CDN, server-side
scene parser, transcoder or permanent model cache. The viewer renders on
demand and releases graphics resources on close.

## Compare GLB revisions

With the same plugin enabled, choose **Compare 3D geometry** in a repository
comparison or in pull request Changes. Open the Before and After viewers
individually to fetch those exact Lore revisions and paths. Each viewer
reports admitted scene vertices and triangles (counting instances) and the
original axis-aligned bounds in model units. A verified rename uses its old
and new paths; an addition or deletion opens only the side that exists.

Orbit either model, then choose **Match After to Before viewpoint** or the
reverse to copy just the camera angle and distance. Each isolated frame
centers and scales its model independently: matching cameras help compare
shape, not absolute size. Use the original bounds to compare dimensions.
This does not identify changed faces or compare topology, authored materials,
textures, or animation.

The changes view allows one open GLB comparison at a time, with up to two
isolated viewers and the existing per-file and server concurrency budgets.
Opening the comparison alone does not fetch bytes or open frames. Closing it
or disabling the plugin destroys those frames; if either side is unsupported,
the other remains available and the original downloads remain unchanged.

The stock integration uses generated geometry and loopback only. To also
exercise GLB, JSON glTF and OBJ on the compiled repository page and the
two-revision GLB comparison, first build the web app and install
Playwright Chromium, then run from the repository root:

```sh
VERSIONLAB_TEST_LORE=/path/to/official/lore \
VERSIONLAB_TEST_LORESERVER=/path/to/official/loreserver \
VERSIONLAB_TEST_GLB_WEB_ROOT="$PWD/apps/web/build" \
VERSIONLAB_TEST_GLB_BROWSER="$PWD/apps/web/scripts/native-glb-browser.mjs" \
go test ./internal/repoapi -run TestOfficialPinnedGLBPreviews -v
```

Optionally set VERSIONLAB_TEST_CHROMIUM to a compatible local Chromium executable.
The integration does not upload images or write screenshots to Git.
