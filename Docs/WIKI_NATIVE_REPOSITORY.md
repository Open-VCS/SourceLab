# Native wiki repository boundary

SourceLab's companion identity is a binding to an ordinary native Lore
repository. The human-readable name derives from the parent's immutable
native remote name: for example `studio/game.wiki`. The parent SourceLab ID
and the child's native ID determine authorization; the suffix alone does not
grant any rights. A native repository already using that name with a
different ID cannot be adopted as the wiki.

An active binding grants only native read/write rights inherited from the
parent. It does not grant independent ownership, administration, or
obliteration. Native listing still shows only the parent, while authorized
users can clone a known companion name. Archiving the parent preserves reads
but prevents pushes; disabling a binding denies access without deleting data.
A parent with a bound wiki cannot be deleted through the repository UI, and
native deletion of a bound wiki is denied.

## Wiki attachment downloads

Keep attachments in the native wiki repository. After pushing them with Lore,
link to them from Markdown with a regular link such as
`[Reference PDF](assets/Reference%20Guide.pdf)`. Downloads inherit the parent's
read permissions and are served as files, not embedded previews. The browser
supports regular visible files up to 16 MiB; use a native clone for larger
files. If the wiki changed after opening the page, refresh it before retrying
the download.

## Creating and editing wiki pages

An administrator can open the parent repository's **Wiki** tab and publish
the first Markdown page. SourceLab reserves the name and ID, uses the same
verified initialization procedure as a native repository, then makes the
wiki readable only after verifying the first revision. If an attempt is
interrupted, retry with the identical Markdown. SourceLab never adopts an
unrelated repository already using the native name. Web repository creation
and renaming cannot claim a new name ending in `.wiki`.

The Wiki tab displays the latest verified revision of the native default
branch. After cloning its URL, add Markdown files with stock Lore and push.
For example, `Guides/Set up.md` appears alongside Home in the page list.
On an open, visible wiki page, SourceLab checks the current native revision
about every twenty seconds and reloads the Markdown only when the revision
changes. An already-open editor keeps its draft and asks the writer to review
new native content. **Refresh wiki** reads the latest revision immediately. Repository writers can edit existing
pages in the browser. The edit is committed against the
exact revision they opened, in a private sparse checkout that leaves other
pages and attachments untouched. If the native branch advances, SourceLab
keeps the draft and asks the writer to review the newer revision. It never
force-pushes. Administrators can disable and reenable access without changing
the underlying native data.

Repository writers can use **New page** and enter a path such as
`Guides/Build/Windows.md`. The browser saves only if the exact native revision
has not changed and the path is unused, including alternate letter case. A tree
with more than 4,096 entries is too large to prove path availability through
this web flow; add the page using stock Lore in that case.

The browser lists up to 200 regular Markdown pages of at most 256 KiB each.
If the index is incomplete, a known page still has a direct link, such as
`/studio/game/wiki?page=Guides%2FSet+up.md`. Paths accepted by the browser use
letters, numbers, spaces, underscores, dots and hyphens. Use ordinary relative
Markdown links, such as `[Setup](Guides/Set%20up.md#linux)` from Home or
`[Home](../Home.md)` from inside `Guides/`. These open the latest wiki pages.
Hidden paths are not listed. Additional page paths are native Lore Markdown
files.

The disposable integration tests use official Lore, verify exact first-page
bytes and live native edits, reject adoption on a name collision, and exercise
parent collaborator permissions, archival, disablement and deletion guards.


## Recent page history

**History** checks up to 16 first-parent revisions at the current native
branch pin and lists only commits that changed the selected page path.
It does not follow previous filenames. If earlier changes are outside the
verified window, the panel says so. Ordinary page reads do not open history.
