# Repository branches

Open **Branches** in the repository navigation, the code branch picker, or the
project information panel. Overview shows the first five branches in each
activity group. Active, Stale, and All are separately linkable views. Search
matches the full native branch name, including its category.

The catalog comes from the unmodified Lore server and identifies the actual
native default branch. A branch is stale when both its creation and last
known revision date are more than 90 days old. The default branch always
appears under Active. When Lore cannot supply tip metadata, an old branch
with an unknown activity date is shown under All, not labelled stale.
Metadata is loaded with one native request at a time in bounded batches.

Use **Browse** to open an immutable revision, **Compare** to compare that
revision with the default branch, and **Pull request** to preselect both
branches in the new pull request form. The copy button copies the complete
branch name. Compare and pull request actions are hidden when the selected
and default branches have the same revision.

Repository writers can publish a new branch from a current source tip. The
server checks the user's permissions, clones the pinned source into an
isolated temporary workspace, verifies the repository and branch identities,
and uses a normal Lore push for the new branch only. It never force-pushes
or changes the source. The remote must confirm the published tip before
SourceLab reports success. Local-only deployments cannot publish branches.
## Branch actions

Branch rows show exact behind/ahead counts against the default branch when
SourceLab can verify both ancestry graphs. Both parents of merge revisions
are followed. Comparisons are capped at 1,024 revisions, 16 bounded native
queries and six seconds; unresolved results are left blank instead of
guessing. This bound includes shared ancestors, so a large shared history may
leave counts unavailable even for a small divergence. New pull request, ZIP snapshot and the row menu sit beside the
counts. The menu includes Browse and, for differing tips, Compare.

The browser downloads the ZIP for the displayed immutable Lore revision;
it does not buffer the archive in page memory. SourceLab checks the remote
manifest and exact native checkout first. It rejects unsupported links and
unsafe or aliased paths, and excludes Lore's administrative metadata. If
preparation fails, the download tab shows the error instead of a partial ZIP.
Releases use the same service.

A download supports up to 4 GiB of tracked files, 32,768 paths (including
directories), and 16 MiB of path metadata. ZIP staging is capped at 4 GiB
plus 128 MiB for headers and compression overhead. SourceLab prepares the
archive in private operation scratch (normally beside the repository root,
outside managed backup trees) before sending it, allows two concurrent
requests per process, and limits preparation to ten minutes. A stalled
response is disconnected after 30 seconds without write progress.
Allow room for both the checkout and completed ZIP plus the native client's
temporary store and filesystem overhead. The native store's compaction
threshold is not a filesystem quota; use a quota-managed volume if you need
a hard disk limit including Lore metadata. Upstream credential TTL and reverse
proxy timeouts can also limit large downloads. Use the official Lore client
for larger, linked, or repeatedly timing-out repositories.

Repository administrators can archive a non-default, unprotected native
branch after confirming its revision. The archive removes the branch from
the active listing without deleting its revision history. SourceLab
checks the default branch, protection and unchanged tip before using
stock Lore's non-forced archive operation. Lore itself rejects protected
branches. The native API does not offer an atomic compare-and-archive by
revision; coordinate archive with concurrent native writers. Branch
protection is displayed but changed using the official Lore client.
