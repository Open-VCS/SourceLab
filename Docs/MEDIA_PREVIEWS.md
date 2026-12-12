# Pinned media playback

Enable the corresponding [preview plugin](PREVIEW_PLUGINS.md) in Server settings first; previews are off by default.


Open a tracked WebM file in the repository browser to see a paused inline
player. WAV retains the **Open audio preview** button. The browser plays, pauses
and seeks the exact Lore revision, and never starts playback automatically.
Chromium was verified with PCM WAV and VP9 WebM; other codec/browser combinations
may not play. VersionLab does not transcode or generate captions. Use
**Download original** to keep the exact file.

The optional player is capped at **32 MiB per file** with at most two active media preview responses per VersionLab process. This cap does not affect raw downloads, repository storage, or mirroring. Only ordinary files in the exact repository and immutable revision's native tree qualify, with at most 16 path components. A linked repository must be opened separately. Every media request rechecks repository visibility; results are same-origin and not retained by HTTP caches. The endpoint validates the declared format against the file signature before serving the fixed MIME, rejects multipart ranges and uses one browser byte range per response.

Stock Lore 0.15 exposes pinned file hydration to a destination, not byte range reads. VersionLab must therefore hydrate the complete bounded file to temporary server disk after checking the pinned tree node's size, even if the browser only requested a range. The server validates the received size, serves the appropriate range from disk, and removes the temporary file when the response ends. It does not hold a server-side media cache or manufacture a browser-side blob. Native reads have a 30-second budget; streaming responses have a separate write deadline. Concurrent requests can receive a retry response when the preview slots are occupied.

## Local verification

The ordinary Go tests check media format admission. Run the stock native suite with `VERSIONLAB_TEST_LORE` and `VERSIONLAB_TEST_LORESERVER` pointing to the official local binaries:

```sh
go test ./internal/repoapi -run 'TestMediaPreviewHeaders|TestOfficialPinnedMediaPreviewRanges' -v
```

The native test generates WAV, verifies exact historical range bytes, private access control, link refusal and bounds. To also run the production-compiled VersionLab page with Chromium against the same stock fixture, run `npm run build` in `apps/web` and provide the optional local inputs below. Example VP9 fixture generation (not a runtime dependency):

```sh
ffmpeg -v error -f lavfi -i testsrc2=size=480x270:rate=24 -t 32 \
  -c:v libvpx-vp9 -b:v 2M -g 24 -deadline realtime -cpu-used 5 -an /tmp/versionlab-demo.webm
VERSIONLAB_TEST_WEBM=/tmp/versionlab-demo.webm \
VERSIONLAB_TEST_MEDIA_WEB_ROOT="$PWD/apps/web/build" \
VERSIONLAB_TEST_MEDIA_BROWSER="$PWD/apps/web/scripts/native-media-browser.mjs" \
go test ./internal/repoapi -run TestOfficialPinnedMediaPreviewRanges -v
```

Chromium may be installed with Playwright; optionally set `VERSIONLAB_TEST_CHROMIUM` to a compatible local executable. The test serves the actual built app and repository API on loopback with a seeded test principal. It asserts the paused initial player on desktop and mobile, then explicitly plays
and seeks over real HTTP 206 responses. Do not commit media test output or screenshots.

## Compare revisions

The same **Media playback** plugin adds **Compare media** in the repository
Compare view and in pull request Changes. Select **Load before** or
**Load after** to fetch just that revision's WAV or WebM. The two players
show independent durations and, for video, dimensions. Starting one pauses
the other. After both load, copy either playback position to the other side
to compare the same point; if one clip is shorter, the position stops at
its end. Additions and deletions show just the side that exists, and verified
renames use the corresponding path on each side. Each side also has its own
original download.

Opening or scrolling the changes view does not fetch media. The same exact
Lore revision, repository visibility, supported format, existing 32 MiB
per-file, and concurrent preview limits apply independently to each
explicitly loaded player. This compares playback, not waveforms, pixel
differences, or transcoded media.

To run the stock Lore browser integration locally, build the web app, install
Playwright Chromium, and point `VERSIONLAB_TEST_LORE` and
`VERSIONLAB_TEST_LORESERVER` to the pinned official binaries. From the
repository root, run:

```sh
VERSIONLAB_TEST_MEDIA_WEB_ROOT="$PWD/apps/web/build" \
VERSIONLAB_TEST_MEDIA_BROWSER="$PWD/apps/web/scripts/check-pinned-media-comparison.mjs" \
go test -count=1 -v -run '^TestOfficialPinnedMediaPreviewRanges$' ./internal/repoapi
```

The fixture generates both WAV revisions. For optional WebM checks, provide
`VERSIONLAB_TEST_WEBM` (160 × 120 px, over 8 KiB) and
`VERSIONLAB_TEST_WEBM_AFTER` (256 × 144 px), for example two short VP9 clips.
