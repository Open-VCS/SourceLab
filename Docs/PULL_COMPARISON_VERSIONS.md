# Pull request diff versions

When instance policy allows public browsing, visitors can open **Pull requests** on an active public repository without an account. Use the Open and Closed tabs or search within that repository. A pull request’s canonical link opens its description, published discussion, inline review threads and replies, and current pinned file changes. Personal review history, unpublished drafts, and merge controls are not part of the public view. Disabling pull requests or making the repository private removes anonymous access, including through previously shared links.


Open a pull request’s **Changes → Diff versions** to return to a comparison SourceLab recorded for that pull request. The version fixes both Lore revision hashes. It does not move either branch or change the pull request’s merge pins. Historical comparisons are read-only; reviews and drafts remain tied to their existing pins.

SourceLab records the initial comparison and records another version when the source is refreshed, including on mirror conflict-resolution pull requests. It does not create versions for every commit or branch push. Closing, reopening or merging a pull request does not erase comparison history. Historical comparisons remain subject to current repository access and still need the referenced revisions to be available in Lore.

An upgrade captures existing pull requests’ current complete and distinct pins as a **baseline** in bounded batches. Its timestamp is the capture time, not the original creation or refresh time. Versions before the baseline are not reconstructed from review comments. Legacy pull requests without valid pins gain no synthetic history.

## Instance limit for new versions

In **Server settings → Repository policies**, set **Maximum diff versions per pull request**. Its TOML key is `repositories.pull_max_diff_versions`, with environment override `SOURCELAB_PULL_MAX_DIFF_VERSIONS`. Zero is the default and leaves updates unrestricted. Positive values from 1 to 100,000 apply immediately; no restart is needed.

At the limit, a refresh that would record a new version returns a conflict with an explanation. SourceLab does not change the pull request’s current pins, delete old versions or reset approvals when it refuses a refresh. Recording the same currently pinned head again is a no-op. Lowering the limit does not rewrite existing pull requests or prevent merging the current pins when all normal checks pass; it only blocks a new comparison. The initial version or retained upgrade baseline counts as one.

The cap applies to explicit refreshes on ordinary and mirror conflict-resolution pull requests. A scheduled mirror continues to wait for an eligible resolution; the cap does not permit overwriting branches, bypassing existing mirror conflict rules or silently changing pins. Raise the cap to admit another comparison to that resolution pull request. For ordinary pull requests, opening a new one is also an option.
