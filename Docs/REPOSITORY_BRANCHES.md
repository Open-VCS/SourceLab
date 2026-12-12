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
VersionLab reports success. Local-only deployments cannot publish branches.
## Branch actions

Branch rows show exact behind/ahead counts against the default branch when
VersionLab can verify both ancestry graphs. Both parents of merge revisions
are followed. Comparisons are capped at 1,024 revisions, 16 bounded native
queries and six seconds; unresolved results are left blank instead of
guessing. This bound includes shared ancestors, so a large shared history may
leave counts unavailable even for a small divergence. New pull request, ZIP snapshot and the row menu sit beside the
counts. The menu includes Browse and, for differing tips, Compare.

The browser downloads the ZIP for the displayed immutable Lore revision;
it does not buffer the archive in page memory. VersionLab checks the remote
manifest and exact native checkout first. It rejects unsupported links and
unsafe or aliased paths, and excludes Lore's administrative metadata. If
preparation fails, the download tab shows the error instead of a partial ZIP.
Releases use the same service.

The default is **4 GiB of tracked bytes, 32,768 paths** (including implicit
directories), and ten minutes of preparation. Instance administrators can
change **ZIP snapshot tracked bytes**, **ZIP snapshot paths**, and **ZIP
snapshot preparation timeout** in **Server settings → Repositories**. The
settings apply to new downloads without a restart. Typical TOML defaults:

```toml
[repositories]
snapshot_max_bytes = 4294967296
snapshot_max_paths = 32768
snapshot_timeout_seconds = 600
```

The maximum configurable values are 64 GiB, 262,144 paths and one hour.
Path metadata remains bounded (16 MiB at the default path limit, up to
128 MiB). An over-limit snapshot returns **413** before checkout. The ZIP
writer also caps the archive itself using verified manifest bytes plus a
bounded allowance for compression and entry headers.

VersionLab prepares the ZIP in private operation scratch (normally beside
the repository root, outside managed backup trees). Two downloads at
most can prepare or send concurrently per VersionLab process. Before
checkout, VersionLab checks there is room for the working tree, temporary
Lore objects, the whole ZIP, and 1 GiB of free space; concurrent snapshots
are counted against this estimate. It cancels staging if free space drops
below that reserve. Insufficient scratch space returns **507**. These are
conservative free-space checks, not a hard volume quota or a safeguard
against sudden writes by other processes; use an OS or volume quota to
enforce such a limit. The native Lore compaction threshold is not a quota.

A response that stops writing is disconnected after 30 seconds. Reverse
proxies must allow the configured preparation time, and upstream
credential lifetimes may still constrain very large checkouts. Use the
official Lore client for linked repositories or snapshots that exceed the
instance's practical capacity.

Repository administrators can archive a non-default, unprotected native
branch after confirming its revision. The archive removes the branch from
the active listing without deleting its revision history. VersionLab
checks the default branch, protection and unchanged tip before using
stock Lore's non-forced archive operation. Lore itself rejects protected
branches. The native API does not offer an atomic compare-and-archive by
revision; coordinate archive with concurrent native writers. Branch
protection is displayed but changed using the official Lore client.
