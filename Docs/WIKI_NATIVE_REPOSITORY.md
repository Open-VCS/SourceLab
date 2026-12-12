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

## Creating and editing the Home page

An administrator can open the parent repository's **Wiki** tab and publish
the first Markdown page. SourceLab reserves the name and ID, uses the same
verified initialization procedure as a native repository, then makes the
wiki readable only after verifying the first revision. If an attempt is
interrupted, retry with the identical Markdown. SourceLab never adopts an
unrelated repository already using the native name. Web repository creation
and renaming cannot claim a new name ending in `.wiki`.

The Home page displays the latest verified revision of the native default
branch. After cloning the URL in the Wiki tab, edit `Home.md` and push with
stock Lore. **Refresh wiki** reads the new revision. Repository writers can
also choose **Edit Home** in the browser. The edit is committed against the
exact revision they opened, in a private sparse checkout that leaves other
pages and attachments untouched. If the native branch advances, SourceLab
keeps the draft and asks the writer to review the newer revision. It never
force-pushes. Nested navigation and wiki history are not offered in this
version. Administrators can disable and reenable access without changing
the underlying native data.

The disposable integration tests use official Lore, verify exact first-page
bytes and live native edits, reject adoption on a name collision, and exercise
parent collaborator permissions, archival, disablement and deletion guards.
