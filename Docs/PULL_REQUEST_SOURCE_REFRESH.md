# Refresh an ordinary pull request after a native push

A pull request compares two pinned Lore revisions. A push to its source branch
does not silently change the reviewed diff. When a signed-in reader opens an
ordinary native PR, VersionLab checks the exact remote branch tip in the
background. The review remains usable while the check runs. **The source
branch has moved** means the observed native tip differs from the pinned
revision, not that the source necessarily descends from it. An unavailable
check is not evidence that the branch matches. Select **Check source again**
to obtain another observation; VersionLab does not poll or fetch file contents.

Someone with repository write access can follow **Review refresh options**
to the Merge section. Choose **Check merge**, then **Refresh source revision**
if the source can be refreshed. The diff then uses the new source revision on
the same pull request. The title, discussion, reviews, and target revision are
kept. Refresh does not rebase, merge, or push either branch.

VersionLab checks that the same immutable source branch advanced along its own
history and that the target is still at the recorded base. It verifies up to
100 first-parent history entries. If the history cannot be verified, the target
moved, the branch was archived, or a merge is in progress, refresh does not
change the pins. Check the PR and branch state before trying again; when the
target changed or the source no longer descends from the old pin, open a pull
request for the current revisions. A later native push can move the source
again; merge independently rechecks both pins.

## Review and approval policy

**Repository Settings → Pull request rules → Merge checks** includes
**Require fresh approvals when the source revision is refreshed**. It defaults
to on. After an ordinary pull request is refreshed, only approvals explicitly
submitted for its current source revision count. Older approvals remain
visible in the discussion, and older pull requests that have not been
refreshed keep their existing approvals. Turning this rule off lets otherwise
eligible approvals from earlier revisions count; turning it back on requires
an approval for the current revision again.

A request for changes still blocks the merge after refresh and when the rule
is off, until that reviewer changes their verdict or no longer participates.
Mirror conflict resolution pull requests use their separate **Refresh
resolution branch** action and always require approvals for their current
revision.

## Large native web merges

The ordinary web merge uses the stock Lore client's streaming operations for
the exact reviewed source and target. It has no fixed 512 MiB file or tree
ceiling. It validates the inputs and the locally merged tree, and confirms
that native Lore created a commit with the pinned parents before storing an
immutable candidate for a non-forced push. It rechecks both branch tips,
reviews, and permissions just before push; Lore refuses a racing target
update. A native commit already
accepted by Lore is reconciled by its exact revision, even after a restart.

One web merge can run per VersionLab process. Ordinary web requests have a
15-minute deadline and cancel on disconnect. Reverse proxies can impose
shorter limits, and very slow native operations can still outlive a single
short-lived credential; VersionLab obtains a fresh credential between native
phases without extending credential lifetime. This is not a background job.

Place repository storage on a volume with working space for both immutable
trees and Lore's local fragment cache. The preflight estimates twice the
tracked bytes across both trees, per-entry overhead, plus a 1 GiB free-space
reserve. VersionLab stops ordinary preparation if free space drops below that
reserve. This is not a filesystem reservation and cannot guarantee capacity
against other concurrent writers or quotas; filesystem failures stop
preparation without publishing. The native tree metadata budget is 128 MiB per tree, and
unsupported links and unsafe or aliased paths are refused. Use stock Lore
for trees or deployments that cannot finish within these web constraints.
