# Instance administration: background jobs

Under **Administration → CI/CD → Jobs**, instance administrators can inspect
durable CI pipeline runs, revision checks, web merges, repository mirrors,
and webhook delivery records. Choose the queue, find a repository by name or
enter an exact job, repository, or runner ID, and optionally filter by status.
**Refresh jobs** reads a new snapshot from the durable queues. If refreshing
the same queue, filters and page fails, the page shows the previous snapshot
and is labelled with its original collection time. It is cleared if access
is denied or the view changes.

The snapshot is read-only and returns up to 25 entries. Most queues show the
newest jobs; mirrors show the earliest scheduled runs first (disabled mirrors
are labelled and have no displayed schedule). State reflects stored records or
an active mirror lease, not a live worker health guarantee. Jobs that have been
pruned by the original queue are not retained by this view. It exposes no
credentials, endpoints, worker leases, command output, or payload contents.

For CI pipelines, an unfinished attempt that has lost its runner lease is
shown as **Queued** with no assigned runner, consistent with the repository
pipeline list. State and runner filters use that same view. This does not
change the stored attempt or establish whether the former worker process
has stopped.

A web merge whose preparation lease expired appears as **Queued** because
another worker can reclaim preparation. If the merge already reached
**Publishing**, that status is preserved: SourceLab must verify whether
Lore accepted the publication before recording an outcome. Inspection
never changes a lease or retries the merge.
