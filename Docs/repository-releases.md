# Repository releases

Open **Releases** from a repository's About panel. Releases are SourceLab metadata: each one has a version, a title, Markdown notes and a permanent link to an immutable native Lore revision. They do not create an upstream Lore tag or a package registry entry.

Repository owners, administrator collaborators and organisation maintainers can publish a release on an active native repository. In the release form, choose the branch to release. SourceLab asks stock Lore for its current published revision and rejects a stale selection instead of silently publishing the newer head. After publication, only the title and notes can be edited; the version and revision cannot be changed. Versions are unique per repository, ignoring case.

The releases list follows normal repository visibility. Public release notes are readable without an account; private releases are only visible to repository readers. Archived repositories retain their release pages but cannot publish or edit releases.

**Download source ZIP** uses the same verified native snapshot service as Branches. It materializes the original pinned revision, not the current branch head, and inherits the [Branch ZIP limits](REPOSITORY_BRANCHES.md#branch-actions), including 4 GiB of tracked files and 32,768 paths. In authenticated native deployments, sign in to download. There is no attachment upload; if the original tree can no longer be materialized by Lore, the download reports that failure rather than substituting current source.

Release records are added by the existing database migration and included in normal SourceLab database backups.
