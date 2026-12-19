# Instance administration: background jobs

Under **Administration → CI/CD → Jobs**, instance administrators can inspect
durable CI pipeline runs, pipeline schedules, revision checks, web merges, repository mirrors,
and webhook delivery records. Choose the queue, find a repository by name or
enter an exact job, repository, or runner ID, and optionally filter by status.
**Refresh jobs** reads a new snapshot from the durable queues. If refreshing
the same queue, filters and page fails, the page shows the previous snapshot
with its original collection time. For watched issue email, the saved counts
remain visible, but the page does not report a current pause reason until a
refresh succeeds. The snapshot is cleared if access is denied or the view changes.

The snapshot is read-only and returns up to 25 entries. Most queues show the
newest jobs; mirrors and pipeline schedules show the earliest saved due time first (disabled mirrors
are labelled and have no displayed schedule). State reflects stored records or
an active mirror lease, not a live worker health guarantee. Jobs that have been
pruned by the original queue are not retained by this view. It exposes no
credentials, endpoints, worker leases, command output, or payload contents.

For CI pipelines, an unfinished attempt that has lost its runner lease is
shown as **Queued** with no assigned runner, consistent with the repository
pipeline list. State and runner filters use that same view. This does not
change the stored attempt or establish whether the former worker process
has stopped.

The merge queue distinguishes **Waiting for required checks** from **Queued**
and **Preparing**. When a preparation lease expires, the job shows
**Preparation expired** until the worker records it as failed. Preparation
is not retried automatically; refresh the pull request’s merge readiness
before requesting another attempt. Once the merge reaches **Publishing**,
that label remains until SourceLab verifies whether Lore accepted the
publication. Inspection never changes a lease or retries the merge.


**Pipeline schedules** shows each repository's next scheduled time and last
scheduling result. A repository-paused schedule instead shows **Paused for this
repository** and retains its last result and decision time. Rows still sort by
the saved schedule, not by whether the repository is paused. For example, a schedule can report that a previous run is
still pending or that the selected revision requires deployment approval.
The **Last scheduling result** filter lists all current outcomes, including
incompatible parallel plans and an unavailable shared runner service. Use
**Enter an exact status code** for older results.
It shows **No attempt yet** for an unused schedule and shows **Paused** when
instance policy stops scheduling. This is not a measure of a runner's live
health. Manage an individual schedule from that repository's **Pipelines** page.

**Repository mirrors** shows why an enabled mirror cannot schedule its next
run. Instance read-only mode or an instance-wide mirror pause takes precedence,
followed by a pause from the owning Team, then the repository itself. A mirror
that was already admitted can still show **Running** while its next run is
paused. Disabled mirrors show **Not scheduled**. Pauses do not discard the last
result or the saved schedule, and rows still sort by that saved time.
Manage the policy in the relevant instance, Team or repository settings and
select **Refresh jobs** to see the current result.

**Webhook deliveries** separates queued deliveries eligible at collection from
retries with a future due time (UTC). An expired send is eligible to be
reclaimed; this does not mean it has been sent again. When outbound delivery
is paused or the instance is read-only, the queued entries show **Paused**
instead of a next attempt. Active sends and finished attempts do not show a
next attempt. The displayed time is queue eligibility, not a delivery guarantee.

**Watched issue email** shows retained queue counts, the oldest pending event,
and any reason delivery is paused. It does not show message bodies, addresses,
repository details or IDs. **Accepted by relay** means the relay acknowledged
the message, not that it arrived in the inbox. **Acceptance unknown** means
SourceLab cannot know whether the relay accepted it and will not automatically
send it again. **No longer eligible** includes unwatch, permission or mailbox
changes and withdrawal of consent. Pending mail expires after 24 hours.
Terminal records are retained for seven days; counts are not lifetime totals.
