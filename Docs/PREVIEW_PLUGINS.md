# Built-in preview plugins

Instance administrators can select **Server settings → Plugins** to
enable or disable raster images, WAV/WebM playback, and static 3D geometry independently.
The 3D plugin supports GLB, self-contained glTF and geometry-only OBJ.
All three are off by default, including when upgrading an existing installation.
Changes made through the settings page apply immediately; no restart is needed.
The corresponding persistent settings are:

```toml
[preview_plugins]
raster = false
media = false
glb = false
unreal = false
```

[Unreal Engine Asset Inspector](UNREAL_METADATA_PREVIEW.md) is another independent
preview and is also off by default.

The usual environment override rules apply to `VERSIONLAB_PREVIEW_RASTER`,
`VERSIONLAB_PREVIEW_MEDIA`, `VERSIONLAB_PREVIEW_GLB` and `VERSIONLAB_PREVIEW_UNREAL`. Turn on only the previews
your users need. These are compiled-in features, not third-party code loading;
turning off a preview does not shrink the container image.

The repository page and compare views show only previews enabled by the instance.
Opening an eligible repository file shows its raster image, paused WebM player or
Unreal inspection inline. WAV, 3D geometry and comparisons retain their explicit
preview controls. Repository permissions and exact revision checks apply to every
preview request. Authorized public repository
visitors can use enabled previews without an account. Disabling a plugin
blocks new requests to its preview endpoints before scheduling preview hydration
or decoding, and blocks new GLB viewer document or Unreal parser requests. Requests already in
flight may finish; a browser that has already downloaded an asset cannot be
made to forget it. The browser refreshes availability when navigating to a viewer or returning to a visible tab.

Ordinary downloads, raw file URLs and repository browsing still work. Those
routes retain their existing behavior and can use Lore, especially if a user
chooses to download an original. Raster preview is restricted to pinned
ordinary file paths and an 8 MiB asset limit. PNG/JPEG comparisons retain their
dimension and pixel limits. Media and 3D geometry keep their separate preview budgets.
No preview plugin starts any background container process when disabled.


## How the repository file page loads an asset

For a supported asset filename from a verified repository tree or an exact
revision link, the file page uses pinned Lore tree metadata for its path,
revision and size, without materializing the original. After the instance catalog
confirms a preview is enabled, any inline renderer starts a separate, bounded
request to the pinned preview endpoint. Without an enabled inline preview, the
metadata view still transfers no original bytes until you request them. Use
**View file contents**, **Raw** or **Download original** to access the source. A filename only suggests a
viewer; it does not prove the file format. Linked, unpinned, unsupported or
otherwise unverifiable paths still use the existing file view and permissions.

## Extension boundary

The registry uses stable plugin IDs and concrete preview entry points (raster
file view, raster comparison, media playback, isolated GLB view and Unreal metadata). There is
no downloadable plugin format or installation surface yet. A separate extension
system must define compatibility versions, review/permissions for capabilities
such as repository access and outbound network, and an isolation and resource
model before allowing third-party formats, integrations or AI extensions.

## Repository Markdown layout and images

A README or opened repository Markdown file supports common, allowlisted HTML
elements for layout, text, headings, links and images, including centered text
and heading fragments. Scripts, embedded documents, forms, inline SVG,
author-defined IDs, styles and event handlers cannot become DOM nodes or
attributes. Markdown in discussions still displays author HTML as text.

With **Raster image preview** enabled, relative PNG, JPEG and passive SVG
images use the same repository and exact immutable revision as the document.
The preview checks the reader's repository access. SVG previews are limited to
256 KiB of passive shapes and text; scripts, stylesheets, embedded images and
links are not rendered inline. File downloads are unchanged.

Raster preview also allows simple static Shields.io badges. The exact public
VersionLab Dev workflow badge uses the corresponding Shields.io status image
because GitHub's image response does not enable cross-origin credential-free
loading. Its link still points to GitHub. These browser requests go only to
the allowlisted Shields.io routes and omit credentials and the referrer. The
browser still sends its origin for CORS. VersionLab does not proxy external
images. Other external images display their alt text, as do all images when
Raster preview is disabled.
