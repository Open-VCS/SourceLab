# Pull request merge readiness

On a pull request, choose **Check merge** to see the conditions VersionLab can
verify at that moment. The checklist keeps independent results visible when
more than one check blocks the merge, or when Lore is unavailable but
VersionLab can still read the review rules.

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
checks. VersionLab independently revalidates the branches, policies and
permissions during the merge.

API clients can send `X-VersionLab-Merge-Checklist: 1` to the existing
merge-status GET route. Its `checks` list distinguishes `passed`, `failed`,
`unavailable`, `not_checked`, and `pending`. With this header, a native
dependency error can return a blocked result and still report the independent
checks it could verify. Existing clients without the header keep their
original response and retry status semantics.
