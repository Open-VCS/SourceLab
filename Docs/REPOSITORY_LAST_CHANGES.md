# Last changes in the Code browser

Each file or directory row can show its last verified commit and relative date.
Selecting the commit title opens that exact immutable Lore revision in Commits.
Directories show changes to their subtree, including moves and deletes, not the
same newest repository commit for every row.

The listing loads first. It then requests the annotations for the immutable
revision actually returned by the tree, including when browsing older revisions
or a different branch. VersionLab follows that revision's first-parent history:
a merge is the last change if its result changed the path relative to its first
parent. Renames can affect both their previous and new directories.

The scan reads official Lore metadata and compares changes in bulk per revision,
not per file. It does not sync or read file contents. VersionLab checks repository
read access before measuring or reusing a complete result. Results are scoped to
the same immutable revision and directory. The browser progressively requests batches of up to 16 revisions, with a
four-second deadline per batch and one concurrent scan per instance. It scans
up to 1,024 ancestors and 4,096 file or directory rows as a safety limit. Rows
that cannot be verified within those limits remain blank; verified rows are
still shown.
