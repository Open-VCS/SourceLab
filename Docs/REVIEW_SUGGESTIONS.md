# Code suggestions in pull requests

Open **Changes**, create an inline comment on a source-side line or range,
then open **Code suggestion** in that thread. Its author can record one
replacement for the exact selected lines. Leave the field blank to suggest
deleting the selection. Suggestions are attached to published threads;
private pending review comments remain private and unchanged until submitted.
Suggestions do not add approvals or change review status.

A writer can confirm **Apply suggestion** while the pull request still
identifies that revision and its native source branch has exactly the same
tip. VersionLab commits only the selected file on the source branch, not the
target. It preserves the original line endings and all bytes outside the
selection. After applying, use **Refresh source** to review the new revision;
the repository’s existing approval invalidation policy applies on refresh.

This first version supports ordinary managed native Lore repositories, not
mirror resolutions. It accepts UTF-8 text files up to 256 KiB, a replacement
up to 16 KiB and 200 selected lines in a visible source-side hunk. It rejects
binary files, mixed line endings, linked repository trees and unsafe paths.

The stock Lore client checks out the exact source pin in private scratch,
stages just the existing path, and verifies the single parent, one-file
native delta and committed bytes. Plain branch-ID push is non-forced:
VersionLab never overwrites a concurrent native advance. A prepared attempt
survives a retry; success is recorded only if the exact commit is confirmed
on the source branch or its verified first-parent history. The web request is
cancellable and bounded to 90 seconds.
