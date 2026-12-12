# Native Lore activity

VersionLab records web pushes with the application caller once the official
Lore command succeeds. Native clients talk to the stock daemon directly.
With Lore 0.15.0, `lore notification subscribe` can deliver
`notificationBranchPushed` live for one repository; its CLI has no replay
cursor, notification history, or instance-wide subscription. The stock default
notification backend is local. VersionLab does not run a permanent CLI process
per repository or infer pushes from authorization requests.

With managed Lore enabled, the first page of the general or revision activity
feed may reconcile up to four repositories in which the current user
participates. It uses the ordinary caller credential and only accepts a
complete, successful `--remote branch list` response, not cached local heads.
Native reads have a 1.5-second deadline; failures do not suppress the stored feed. A persistent
per-repository cursor enforces a 30-second cooldown, rotates older attempts
first, and keeps the first successful scan as an invisible baseline. A newly
seen active remote tip after baseline is recorded once per repository and
revision. Repeated polls and multiple branches pointing to the same revision
do not duplicate it; if a confirmed web push races that read, the web event
wins with its actual author. Unauthorized repositories never enter the
candidate list or the resulting feed.

These are **observations**, not a full push audit. The remote tip listing
does not identify the pusher or exact push time; the feed shows the observation
time and no actor. Existing commits at first scan are not presented as new
pushes. A transient revision that is replaced between dashboard checks, or
an intermediate revision not itself observed at a tip, may not appear.
Archived branches are not tracked, and listings exceeding 512 branches are
skipped rather than used as partial snapshots. No changes to the official binaries or
additional privileged credentials are required.
