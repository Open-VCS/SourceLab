# Pending inline review comments

Open a pull request’s **Changes** tab and select an old-side or new-side line.
For a range, choose an ending line from the same diff hunk. **Save pending
comment** keeps it private and saves it to VersionLab. **Post inline comment**
still publishes a single comment immediately.

Saved comments appear in **Pending inline comments**. They survive a reload and
can be edited or discarded by their author. Choose **Publish pending comments**
to post the current-revision comments together as normal inline review
threads, with their original files, sides, and line ranges. Publication applies
to the whole displayed batch or leaves all comments private.

Pending comments are tied to the exact base and source revisions shown when
you wrote them. If the pull request changes, older drafts stay private and
cannot be published onto the new diff. Copy the text to the new line or range
if it still applies, then discard the orphaned draft. A draft changed in another
tab is not silently published; reload pending comments and check the batch.

Publishing inline comments is not an approval or request for changes. Use the
review actions on **Conversation** separately. Saved drafts are visible only
to their author in VersionLab. Instance operators with database or backup
access can still read this data. Each reviewer can store up to 50 pending
comments per pull request, with up to 16 KiB of text per comment.
