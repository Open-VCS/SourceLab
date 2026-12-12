# Web diff display limits

Instance administrators can tune web diff output in **Server settings → Repository policies**, or under `[repositories]` in `versionlab.toml`:

| Setting | What it limits | Environment override |
| --- | --- | --- |
| `diff_max_patch_bytes` | UTF-8 bytes of a single file’s text patch, including patch headers and line breaks | `VERSIONLAB_DIFF_MAX_PATCH_BYTES` |
| `diff_max_files` | Number of changed files displayed, including binary files | `VERSIONLAB_DIFF_MAX_FILES` |
| `diff_max_lines` | Combined text patch lines, including headers and context | `VERSIONLAB_DIFF_MAX_LINES` |

Each accepts zero (no additional display limit, the default) or a positive integer up to 16,777,216. Saving applies to the next request without a server restart. Environment overrides are read-only in the UI.

The limits apply to branch/revision Compare, pull request Changes and non-initial commit diffs. VersionLab shows file names and counts even if a text patch is too large, and reports any files omitted by the file count limit. It never sends partial text patches with invalid review coordinates. If a patch exceeds the remaining line budget, a later smaller patch can still be displayed. Overall file, addition and deletion counts are calculated from the complete comparison accepted from Lore. Existing review discussions on a hidden file or line can still appear outside the displayed diff.

These settings do not restrict repository contents, native Lore commands, merge eligibility or history. They limit what the web API sends to a client, not what Lore computes. The existing 16 MiB native output ceiling and 4,000 rendered lines per file browser bound still apply.
