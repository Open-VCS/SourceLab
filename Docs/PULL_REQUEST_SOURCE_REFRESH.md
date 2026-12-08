# Refresh an ordinary pull request after a native push

A pull request compares two pinned Lore revisions. A push to its source branch
does not silently change the reviewed diff. On an open pull request, someone
with repository write access can choose **Check merge**, then **Refresh source
revision** if the source moved. The diff then uses the new source revision on
the same pull request. The title, discussion, reviews, and target revision are
kept. Refresh does not rebase, merge, or push either branch.

SourceLab checks that the same immutable source branch advanced along its own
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
