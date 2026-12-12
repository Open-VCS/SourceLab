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

The integration test uses a disposable SourceLab and official Lore daemon.
It verifies exact-ID collision behavior, native enumeration, a direct clone,
live parent collaborator changes, archive enforcement, non-destructive
disablement and deletion guards. The bindings in the test are fixtures. This
boundary does not expose wiki provisioning, editing, browsing, or deletion
controls yet.
