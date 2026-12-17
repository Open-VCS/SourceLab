# Pull request merge readiness

SourceLab checks merge readiness automatically when an open pull request is
loaded by someone who can merge it, and checks again if its pinned revisions
change. Drafts show a ready-for-review action instead of the merge panel. Once ready, the Overview shows the merge result and any blocker. Expand **Merge check
details** to see independent results, or choose **Check merge status** for a
fresh check. These checks do not merge or queue the pull request. **Ready to merge**
requires both passing review requirements and a clean Lore file conflict
check for the same pinned revisions. A missing or stale file check is not
reported as ready. Confirming a merge still rechecks everything.

- **Pull request state:** closed and draft requests are not ready.
- **Source and target revisions:** the current native branch revisions must
  match the reviewed pins. A source refresh is offered only where supported.
- **Independent approvals and requests for changes:** counts come from the
  same effective review policy used by the merge operation. Pending inline
  comments are not decisions and do not count.
- **Previous merge attempt:** a recorded candidate may need confirmation or
  reconciliation. The check does not replay or finish a merge.
- **File conflicts:** not checked by this preflight. Stock Lore checks them
  while preparing the actual merge. Passing all other checks is not proof
  that files merge cleanly.

An unhealthy provider or failed check can be retried with **Check merge
status**. Results are point-in-time observations, not permission to bypass any
checks. SourceLab independently revalidates the branches, policies and
permissions during the merge.

Repository administrators can tick **Delete the source branch after merging**
in the merge confirmation. The branch is archived through Lore only after the
merge succeeds, while keeping its revision history. The branch is retained if
it is the default branch, is protected, or has moved past the reviewed source
revision. A failed deletion is reported without undoing the merge, and the
merged pull request only offers **Delete source branch** when SourceLab
can verify that the original Lore branch still exists, is eligible for
archival, and still points to the reviewed revision.

API clients can send `X-SourceLab-Merge-Checklist: 1` to the existing
merge-status GET route. Its `checks` list distinguishes `passed`, `failed`,
`unavailable`, `not_checked`, and `pending`. With this header, a native
dependency error can return a blocked result and still report the independent
checks it could verify. Existing clients without the header keep their
original response and retry status semantics.
