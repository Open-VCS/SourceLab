# Unreal Texture2D previews

With the Unreal Engine Asset Inspector plugin enabled, SourceLab can show the saved
editor thumbnail embedded in a supported uncooked Texture2D package. This is the
thumbnail saved by Unreal, not a render of the full-size source image or a
nearby PNG with the same name. The image is labeled with its own dimensions.
Source dimensions, pixel format, source format, compression and sRGB are listed
separately when the package's asset registry recorded them. SourceLab does not
display stored import paths or other local workstation paths.

SourceLab reads only the exact authorized Lore revision and operates within the
existing 4 MiB package budget. The worker accepts at most 256 KiB and 512 pixels
per axis for a single PNG or ordinary JPEG thumbnail; it checks the encoded
dimensions before creating a browser image. It does not make network requests,
hydrate sidecar files, or resolve external texture sources. Unsupported or
missing thumbnails leave verified texture properties and original download
available. Cooked, unversioned and unsupported package versions remain outside
the inspector's existing boundaries.

The fixture script fetches an original MIT GASam Texture2D from Unreal 5.6.1
and the original MIT RealtimeTerrain brush Texture2D from pinned Unreal 5.7.1
and 5.8.2 revisions. It checks each SHA-256 and writes assets only to disposable
test storage.
