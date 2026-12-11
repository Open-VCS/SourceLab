# Maximum source-only commits per pull request

In **Server settings → Repository policies**, set **Maximum source-only commits per pull request** (`repositories.pull_max_commits`, environment override `SOURCELAB_PULL_MAX_COMMITS`). It is live and accepts 0–1,000. Zero keeps existing behavior and performs no extra native ancestry reads.

SourceLab counts unique Lore revisions reachable from the selected source pin but not from the selected target pin. Merge commits are included, both parents are followed, and a revision already reachable from the target is never double-counted. The policy applies when creating or refreshing ordinary and mirror resolution pull requests, not when merging already-pinned changes or pushing natively.

SourceLab uses stock Lore revision information, verifies repository identity and complete two-parent records, and rechecks the live limit at admission. A successful check covers the exact pins admitted. Short verified paths that reach the target need not walk the target's older history. Divergent graphs may need broader verification, subject to a 2,048-unique-revision budget and a 12-second traversal budget per request. Incomplete, unavailable, malformed or over-budget ancestry causes an explicit refusal when the policy is enabled, not an estimate or a partial count. Where a comparison would cross the cap, split the changes or ask an instance administrator to raise it. Existing pinned revisions, reviews and versions are not rewritten by policy changes.

A scheduled mirror blocked from opening its resolution pull request reports the instance policy in the mapping status. It retains its checkpoint and never overwrites either branch to bypass the policy.
