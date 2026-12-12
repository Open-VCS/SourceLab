# Repository languages

**Languages** is always visible in the Code page's Project information sidebar
after the tree loads. The chart and legend automatically measure recognised
source bytes at the revision shown, without blocking the initial tree load.

Classification is filename-based (not source parsing or GitLab Linguist).
Unknown/non-source extensions, symlinks and Lore links are omitted. Percentages
are calculated over recognised source bytes, not all repository contents or
physical disk usage. Recognised files are measured as tracked, including
generated and vendored source if it uses a recognised extension. The six
largest languages get named segments; remaining languages are grouped as Other.

The API checks repository read access for every request and measures only an
explicit, immutable Lore revision. It reads bounded native tree metadata without
downloading file contents, syncing, or creating a checkout. Code supplies the
revision reported by Lore when loading the tree. Successful summaries are
reused in a bounded per-instance cache keyed by storage ID and revision, not
by branch name. Older revisions may require a metadata-only remote request.
On timeout, output limits, an unverifiable tree, or a busy scanner, VersionLab
shows an unavailable state instead of a partial breakdown.
