# Pull request diff versions

Open a pull request’s **Changes → Diff versions** to return to a comparison SourceLab recorded for that pull request. The version fixes both Lore revision hashes. It does not move either branch or change the pull request’s merge pins. Historical comparisons are read-only; reviews and drafts remain tied to their existing pins.

SourceLab records the initial comparison and records another version when the source is refreshed, including on mirror conflict-resolution pull requests. It does not create versions for every commit or branch push. Closing, reopening or merging a pull request does not erase comparison history. Historical comparisons remain subject to current repository access and still need the referenced revisions to be available in Lore.

An upgrade captures existing pull requests’ current complete and distinct pins as a **baseline** in bounded batches. Its timestamp is the capture time, not the original creation or refresh time. Versions before the baseline are not reconstructed from review comments. Legacy pull requests without valid pins gain no synthetic history. This release does not add a version count limit or delete earlier versions.
