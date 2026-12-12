# Pinned raster asset comparisons

Enable the corresponding [preview plugin](PREVIEW_PLUGINS.md) in Server settings first; previews are off by default.


In a pull request’s **Changes** tab or the repository **Compare** page, choose
**Compare image** beside a changed PNG or JPEG. Previews load only when
opened. View both immutable revisions side by side, or choose **Overlay
slider** and move the reveal slider with touch, mouse, or arrow keys. The
overlay centers both images at a shared pixel scale and shows transparency on
a checkerboard instead of compositing it over the old image. Each side is
labeled with its revision and decoded pixel dimensions.

Added and deleted assets preview the side that exists. When Lore identifies a
rename using its structured native revision diff, the old and new paths are
fetched separately at their exact revisions. VersionLab never guesses a former
path from a textual patch. If a side is unavailable, the other side remains
readable and the combined view stays disabled.

Comparison previews accept PNG and JPEG only, with up to 8 MiB per asset,
16,777,216 pixels, and 8,192 pixels on either axis. The same-origin endpoint
checks current repository permissions, requires a full Lore revision, and
verifies the file is in that repository’s own tree (at most 16 path
components, no linked repository mounts), and checks Lore’s tracked file
size before loading it. It then validates the
actual format, dimensions and size before serving it. Its limits
apply to the browser comparison preview only; ordinary raw downloads are
unchanged. SVG, media, 3D formats and other unsupported assets do not load
in this image viewer. For separate WAV and WebM playback, see [Pinned media
playback](MEDIA_PREVIEWS.md).
