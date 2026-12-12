# Mirror snapshot bridge

Use pinned Git or Lore revisions, and spool payloads in a private
quota-backed job workspace. Git imports hydrate and verify LFS pointers.
Git exports evaluate the candidate tree's Git attributes and upload any
LFS objects before an exact-tip ref update. Plain blobs and LFS payloads
are streamed without a fixed VersionLab snapshot size or file-count cap.
The canonical digest hashes paths, executable modes, lengths and bytes,
not Git/Lore revision IDs or LFS pointer representations.
