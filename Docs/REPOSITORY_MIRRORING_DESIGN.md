# Repository mirroring: snapshot bridge design

This is an implementation design, not an operator guide. Mirroring must not
appear in the product until its transports, scheduler, authorization, and
review flow work end to end. Native Lore forks are separate.

## Experimental commit replay (one-way Git mirrors)

Enable **Server settings → Labs → Mirror commit replay** first (off by default,
applies without a restart), then opt in under **Settings → Mirroring** for each
Lore-to-Git push or Git-to-Lore pull mapping. Snapshot sync remains the
default. Replay is slower and may require more CPU, disk and network
bandwidth for large histories and Git LFS objects. Two-way and overwrite
mappings cannot use replay.

An existing Git branch must have the same projected files as the current Lore
revision; that pair is saved as the baseline, not used to fabricate already
flattened history. An absent Git branch can start from the Lore root. Pull
replay requires an initialized Lore destination. It hydrates Git LFS objects
and pauses on commits that have no projected file changes because stock Lore
does not create an empty revision for them. A supported source revision
becomes one new commit in the original order with its message and file
changes. Commit IDs, identity and timestamps are recreated; native history
is never rewritten. Existing exclusions, Git's file model and LFS attributes
apply.

Replay pauses rather than guessing when exact ancestry cannot be verified, a
merge is in the pending range, there are more than 64 pending commits, or
the destination moved away from its exact last saved pin. It never
overwrites remote commits or falls back to a snapshot in replay mode.
Git candidates and LFS uploads, or Lore candidates in a private cached
checkout, are prepared before one exact guarded push. Stock Lore enforces
its native branch permissions and rejects a stale unforced push. A durable
receipt lets the next run confirm the update without duplicating commits if
a response is lost. Disabling the Labs setting pauses replay mappings without changing
their selected mode.

## First release

- Support one explicitly selected source/target branch pair per mirror.
  Push and pull are independent directions. SourceLab can later support
  multiple branch pairs under one mirror.
- Keep upstream Lore binaries unmodified. If transports cannot exchange
  the original history, copy the selected revision's representable tree
  and make one destination-native commit on top of the previous tip.
  Record the pinned source revision and the resulting destination revision.
- Preserve supported bytes and modes, including deletions. Never silently
  drop objects we cannot represent. Linked repositories, submodules,
  missing or corrupt LFS objects, or unsupported filesystem metadata
  must block the run rather than yield a misleading partial copy.
- Validate the new destination snapshot before recording a sync point.
  Do not commit on matching snapshots, even if native revision IDs differ.
- Treat a missing branch separately from a valid commit with an empty tree.
  Do not turn a removed remote branch into an automated deletion anywhere.

## Conflict behavior

Keep the last snapshot verified equal on both sides and the native revision
that represented it on each side. Update the target only
against the exact destination revision pinned during planning. Retry a lost
response by rereading the actual tips, rather than assuming the write failed.
A resumed job must never publish over a tip it did not observe.

- **One way:** pause if the destination contains changes not in the last
  verified snapshot. The optional **Overwrite destination changes** checkbox
  is off by default. Enabling it replaces the destination tree through an
  ordinary child commit, not a force reset or history rewrite. It does not
  bypass branch protection or the expected-tip check.
- **Two way:** if exactly one side changed from the shared snapshot, copy
  that change to the unchanged side. If both sides differ, pause the pair,
  leave both branches untouched, and add the peer snapshot to a temporary
  SourceLab branch **based on the last common SourceLab revision**, not on
  the current destination tip. Open one resolution PR against the configured
  SourceLab branch. The common base lets the review distinguish peer changes
  from destination-only edits. When the initial pair has no known common
  snapshot, mark that explicitly and require a contributor to reconcile the
  complete trees; do not invent shared ancestry. Persist the pinned
  tips, temporary branch and PR as a single conflict record; retries must
  find/reuse that record, including after a restart. Do not auto-merge.
- **Resume:** verify the resolution PR was merged, then apply the resolved
  snapshot to the other side only if its tip still matches the reviewed
  tip. Matching current file snapshots settle without a write, even if the
  Git commit ID changed. If either tip moved and the files still differ,
  a two-way mapping opens a new review for the current tips while keeping the
  last verified common snapshot and the old merged PR for audit. It does not
  copy either tree automatically. A deleted branch still pauses the mirror.
  An abandoned or closed-unmerged PR does not
  resume mirroring.

## Operational acceptance

Use repo-scoped credentials, recheck access on every run, and keep secrets
out of clone URLs, command arguments, job records, and log output. The
mirror runner must enforce the operator's outbound policy and prevent
redirects from carrying credentials to a different host. Make jobs bounded,
non-overlapping, and retryable, with pause, last run, next run, and
**Sync now**. Use the same run path for timers and manual sync.

Before enabling timers, exercise import and export using the stock Lore
server and a separate real Git remote, including unchanged retry,
non-UTF-8 files, deletions, divergent target, explicit overwrite, a
destination move during a run, revocation and restart. Test a two-way
conflict all the way through PR creation, human merge, and synchronized
post-merge state before exposing two-way configuration.

## Transport, scheduling and reviews

- The Git adapter uses HTTPS, a separately approved exact origin, path-scoped credentials, and no redirects. It fetches a single shallow branch into a private bare workspace. Its exact-tip lease is used only for compare-and-set: new commits must be direct children, so the option to overwrite content never rewinds a branch. It verifies advertisement after publishing. Production provisioning must enforce egress and a workspace disk quota: a malicious or oversized Git pack can otherwise consume space before tree validation.
- The SourceLab-native local adapter reads a pinned Lore revision into a disposable checkout. Writes require an active repository, a current writer, an existing branch, and stock unforced publication against the expected tip. It never stages changes in the shared browse checkout.
- The durable worker stores only credential references. Active workers renew their leases; checkpoint writes are fenced by the lease token. A failure backs off; a crash leaves work retryable after lease expiry. The worker records a conflict intent before external branch or review creation and verifies the original peer revision on retry and resumption.
- SourceLab's review adapter creates a deterministic resolution branch and an ordinary SourceLab PR. With a common local revision the branch starts from that revision, so unrelated local changes survive review. A first-time divergence has no verified common tree and explicitly asks for whole-tree review. Matching tracked trees can close a review without a merge. Pull-only jobs recognise a proven native merge without publishing to the remote; two-way jobs require a verified web merge to propagate a differing resolution. Tests use real Lore and the normal PR merge endpoint.
- Two independent TLS SourceLab fixtures verify native credentials. **Read only** remains the default, including all existing tokens. A repository administrator can explicitly issue a **Mirror write** token from Repository settings → Access tokens. It grants only native read and write for that one active repository, cannot bypass branch protection, provides no instance/web access, and stops working on revocation, expiry, archive, or loss of issuer administration. It applies to unprotected branches in that repository, not to a single branch. Do not use an instance administrator PAT as a mirror credential.

Mirroring is opt-in. The worker does not contact a peer before a repository administrator enables a mirror. Repository administrators can add public Git HTTPS destinations directly, or Lore destinations on trusted instances. An optional [peer manifest](REPOSITORY_MIRROR_CONFIGURATION.md) reloads without a restart. Repository administrators select an approved peer and existing local branch, choose push/pull/two-way and an interval, and can pause, run, or remove the job. Removing a job does not remove committed data, resolution branches, or PRs.

When the Git peer advances immediately after a mirror review merges, SourceLab
uses the prior imported peer revision for the new comparison if the native
merge and the original snapshot can both be verified. This prevents a
Git-only edit from conflicting with an older version already integrated by
the preceding review. Lore-only changes remain on the target, and the worker
does not mark the branches in sync or publish either branch during review.

If an older SourceLab version already opened a follow-up from the stale
baseline, close **only that open mirror review** and select **Sync now**.
When SourceLab can prove which previous merge belongs to the same mapping, it
opens a replacement from the verified base. It does not delete either
review or temporary branch, and does not carry approvals or manual edits
from the closed review to the new one. If the proof is missing or the Lore
target moved, the mirror remains paused for inspection.

A file conflict can be resolved with stock Lore on the temporary resolution branch. Push the fix, select **Refresh resolution branch** on that same PR, then review the new pinned diff. Approvals from older revisions do not count. If both tracked snapshots already match, the worker closes the PR without writing either branch. For differing resolutions the worker verifies the merge and the reviewed peer pin. The temporary branch is retained for audit; automated cleanup does not delete native branches.

Native Lore peers are read with an immutable manifest check followed by a
private pinned checkout, not a separate Lore invocation for each file. The
worker rejects unsupported manifest entries before checkout and validates the
resulting branch, revision and regular files before it uses them. Allow scratch
space for each verified checkout held by an active mirror run.

Mirrors create new destination commits without transferring native IDs or author/timestamp metadata. They stream file payloads through the operator's private scratch volume, with no fixed SourceLab file, snapshot, or file-count ceiling. A job renews its lease as it runs, and a lost lease cancels transfers rather than allowing an old worker to continue. Host quotas, available storage, Git/LFS server policy, and native client/filesystem constraints still apply.

Git LFS imports stream verified bytes for canonical pointers; missing, corrupt, or unsupported objects stop the run. On export, native Git evaluates the pinned Git attributes (including nested rules). Required LFS objects are uploaded and, if the server requests it, verified before Git receives the ref update. SourceLab rejects removal of tracking from a path still being mirrored, rather than silently publishing it as an ordinary blob. The operator, never repository-controlled files, chooses the HTTPS LFS control URL and approved transfer origins.

Mirroring does not synchronize branch deletions, linked repositories, symlinks, submodules, or all branches at once. Lore jobs need an existing local branch with at least one revision; seed a remote Lore branch with a commit before pushing to it. An absent Git branch may be created.


### Native staging diagnostics

If offline Lore staging fails before publishing, the service log records the
staging phase and, when Lore supplies it, the numeric error code. A known
case-rename rejection is identified separately. No native error text, local
paths, credentials, or source filenames are recorded.

### Native empty directories

Lore can explicitly track directories with no files. A file snapshot does
not create a Git commit for changes to empty directories alone. When a mirror
writes new files to Lore it preserves existing empty directories, even with
one-way overwrite enabled. A file conflicting with an existing empty
directory prevents that write rather than removing the directory.

For a disposable native mirror outage and timer retry check, see the
[mirror outage drill](MIRROR_OUTAGE_DRILL.md).
