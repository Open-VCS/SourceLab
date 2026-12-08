# Pinned GLB geometry preview

Enable the corresponding [preview plugin](PREVIEW_PLUGINS.md) in Server settings first; previews are off by default.


Open a tracked .glb in the repository browser and select **Open 3D preview**.
Drag to orbit and pinch to zoom, or use the controls below the canvas. Focus
the canvas and use arrow keys to orbit, plus and minus to zoom, and Home to
reset. **Download original** still downloads the exact selected revision.

This is a geometry viewer, not a complete glTF renderer. It accepts a glTF
2.0 binary container with one embedded buffer, one static scene, and ordinary
triangles with tightly packed float positions and optional normals. Colors
show surface direction, not source materials. Use a stripped geometry export.
Authored materials, UVs, URIs, embedded images, extensions, compression, sparse
accessors, morphs, skins, animation, OBJ, .gltf JSON, Unreal assets and 3D diffs
are not supported.

Only the viewer is limited: 8 MiB per file, 256 KiB of JSON, an ordinary file of
at most 16 path components in the repository's own tree, two active native
preview requests, and a 30-second native hydration deadline. The validated
scene budget is 128 nodes (16 levels), 64 draw calls, 100,000 vertices and
triangles counting instances, 16 MiB of declared accessor bytes, and a canvas
of at most one million pixels at device pixel ratio capped at 1.5. A browser
abandons a preview that cannot start within 35 seconds.

The page fetches the immutable revision and transfers verified-length bytes
to an opaque sandboxed frame over a dedicated channel. The frame runs only
hash-authorized Three.js (MIT; licence embedded in the viewer HTML), the
official GLTFLoader and OrbitControls, and SourceLab's admission policy. CSP
blocks connections, images, media, nested frames and workers, and the loader's
URL resolver separately refuses asset URLs. There is no CDN, server-side
scene parser, transcoder or permanent model cache. The viewer renders on
demand and releases graphics resources on close.

The stock integration uses generated geometry and loopback only. To also
exercise the compiled repository page, first build the web app and install
Playwright Chromium, then run from the repository root:

```sh
SOURCELAB_TEST_LORE=/path/to/official/lore \
SOURCELAB_TEST_LORESERVER=/path/to/official/loreserver \
SOURCELAB_TEST_GLB_WEB_ROOT="$PWD/apps/web/build" \
SOURCELAB_TEST_GLB_BROWSER="$PWD/apps/web/scripts/native-glb-browser.mjs" \
go test ./internal/repoapi -run TestOfficialPinnedGLBPreviews -v
```

Optionally set SOURCELAB_TEST_CHROMIUM to a compatible local Chromium executable.
The integration does not upload images or write screenshots to Git.
