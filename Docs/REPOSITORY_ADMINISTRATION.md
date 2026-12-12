# Repository administration

Expand **Settings** in the repository sidebar. Each item is a separate page in
the shared repository layout and affects only the selected repository:

- **General:** repository description.
- **Repository:** visibility, enabled features, branch management and the Danger zone.
- **Collaborators:** repository access roles.
- **Access tokens:** repository-scoped, read-only native Lore credentials. See
  [Repository access tokens](repository-access-tokens.md) for scope and revocation.
- **Pull requests:** merge rules and commit message templates.
- **Labels:** repository issue labels.

**Milestones** lives under **Plan**, not in Settings. Administrators can manage
milestones there, and issues can still be attached to a milestone. **Usage** is
its own repository page.

## Pull requests

Open **Pull request rules** from Settings to enable pull requests, require
independent reviewer approvals, or configure the default merge-commit message.
A requirement of zero preserves the existing policy. Only the latest decision
from each eligible person counts, self-approval does not count, and unresolved
change requests still block. These settings are enforced by VersionLab’s web
merge. They are not branch protection for a push performed directly in Lore.

Leave the message template blank to keep VersionLab’s default. Supported
placeholders are `%{title}`, `%{id}`, `%{source_branch}` and
`%{target_branch}`. VersionLab passes the resulting plain text as the
message for the stock Lore merge.

## Usage

Open **Usage** in the same repository sidebar. VersionLab measures the tracked
files at the native default branch’s displayed immutable revision. The
**Locations** view groups sizes by top-level folder or root files.
**File types** groups the same files by their final filename extension:
`texture.PNG` and `texture.png` count together, while `archive.tar.gz`
counts under `.gz`. Names without a suffix and single-dot files such as
`.gitignore` appear as **No extension**. Each row shows file count, tracked
bytes and share of that whole revision.

File types appear in size order, 20 at a time, without rescanning or downloading
file contents. The page also shows excluded entries and the measurement time.
**Recalculate usage** pins the default branch again without writing repository
data. Recalculate if a paged measurement has expired or been evicted.

Logical bytes are not a quota or attribution of the shared physical Lore store.
Deduplicated objects, other branches and revisions, linked repositories, and
GitLab-only storage such as LFS, job artifacts and container registries are
not part of this figure. Incomplete scans and unavailable native storage are
reported as unavailable, not misleading zero values.
