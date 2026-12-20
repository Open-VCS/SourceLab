# Background pull request merges

In **Server settings**, enable **Background pull request merges**
(`[features] background_pull_merges = true`, or
`SOURCELAB_BACKGROUND_PULL_MERGES=true`). It is off by default. It applies
without a restart. If switched off, no new requests are queued; accepted
jobs can still finish or reconcile.

Review an ordinary native Lore pull request and check readiness as usual.
Confirm **Queue merge** to submit the exact displayed source and target
revisions. You can leave the page after the server confirms the queue
request. Reopening the PR shows the saved status. A repeated submission for
the same pending job by the requesting user does not create another job.
An eligible repository writer can view status; only the requester can
cancel, and only before publication is admitted. A preparation that has
already started may take time to stop; it cannot publish once cancellation
wins. Mirror conflict resolution and prepared legacy merges keep their
existing workflow.

The requester can also choose to delete the source branch after a successful
merge. That choice is stored on the job and requires current repository
administration permission when the job is queued and again before publication.
After the exact merge revision is confirmed, SourceLab archives the source
branch through Lore only if it still points to the reviewed source revision
and is not the default or protected branch. A branch archive failure is
reported on the job without undoing the recorded merge. A repository
administrator can also delete the source branch later from the merged pull
request.

Queued jobs recheck the requesting user's current repository permissions,
approval rules, required status checks, draft state and exact native
branches/revisions. A scoped credential is minted when needed for one
repository and one stage and removed when that stage finishes. Stock Lore
still enforces native protected-branch permissions and the atomic
fast-forward check on the target. The merge always uses the pinned,
reviewed source even if a concurrent direct native writer advances it
immediately after the last preflight. Revoking permission or changing a
review/check after publication has already started cannot recall a push.

Before starting the native push, SourceLab stores the exact candidate and
publication state atomically with the final permission, approval, check
and pin gates. If interrupted after admission, a later worker checks the
native target or up to 100 first-parent revisions. It never automatically
pushes that candidate again. When the worker cannot prove the outcome
(including missing access, a non-verifiable target, or history outside that
window), the job is **Indeterminate** and duplicate/synchronous merge is
blocked. Compare the target with the recorded candidate in Lore before any
operator action. Do not edit the database or assume this status means the
push did not land.

Each repository can have up to eight active queued jobs. A worker processes
at most one merge at a time per process, with durable per-job claims across
workers and up to 15 minutes per attempt. A process killed abruptly can
leave the receipt leased for up to 16 minutes before another worker
reconciles it. Interrupted preparation is reported as failed, without a
push, and may be requested again after checking readiness. The existing
disk preflight and available space safeguards still apply; this feature
removes HTTP/proxy request lifetime from execution, not native storage or
credential lifetimes. A retry after a verified pre-publication failure is
a new explicit user action.

Do not roll back to an older SourceLab binary while a background job is
publishing or has an indeterminate result. Older versions do not consult
the queue. Resolve or complete outstanding jobs before deployment
downgrade.

Dedicated per-job scratch is removed after preparation unwinds or after the
native child exits, even when the publication outcome is indeterminate.
The next process can reconcile a receipt using the managed repository
without the prepared clone. A bounded sweep removes abandoned job scratch
after the lease expires; it skips locked directories and never traverses
legacy merge scratch. Background queue creation requires a platform and
repository filesystem with working advisory directory locks. Disabling new
queue requests does not stop reconciliation or this local cleanup.
