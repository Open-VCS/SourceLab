# Repository workbench

The repository overview puts the navigation on the left, the branch and file
browser in the center, and project information on the right. On narrow
screens, navigation wraps into compact links and project information
flows below the browser. The README renders below the file table.

- **Branches** lists readable native Lore branch tips. Selecting one pins the
  browser, file search, file links, latest entry, and README to its revision.
- **Find file** searches paths across the tracked tree at that revision. The
  server bounds the Lore output and returns up to 100 matches, making an
  incomplete search explicit instead of claiming it searched an oversized
  tree successfully.
- **History**, **Code** and copying the exact revision use SourceLab's actual
  history and native clone information. Supported revision timestamps and
  known author usernames come from Lore metadata and SourceLab accounts.
- **Star**, the repository-scoped **Pull requests** list, **Issues**,
  **Compare**, and permitted **Settings** use their real services and check
  current repository visibility. A star does not grant access.

This is not a GitLab feature clone. It does not display unimplemented CI/CD,
tag management, forks, project-language/storage statistics, or an editor
for authoring README and other files. It also does not invent per-file
last-commit information when a native tree listing has none. All operations
use the unmodified official Lore tooling.

## Repository activity

Repository administrators can open **Activity** for the last 30 UTC calendar
dates, including today. Commit counts include each Lore revision reachable
from reported active branches once, including both parents of merges and
any native, web-created, or mirrored revision in that graph. A replayed Git
commit counts if it actually became its own Lore revision; a snapshot mirror
does not produce separate revisions for every upstream commit. Commits reachable
only from removed or archived branches are not counted.

**Commits by user** uses those same revisions, ordered by most commits first.
An exact authenticated SourceLab web commit can be attributed to its account.
Other safe recorded Lore author labels are shown as unverified; missing
or unsafe author details are grouped as unknown. A mirror’s original author
may not be present in the Lore history.

The report shows when native history was checked. Lore's stock branch
catalogue is eventually consistent, so recently created or changed branches
may not yet be reported. SourceLab uses bounded, authenticated metadata reads
without copying repository files. Activity may be waiting for capacity or
collecting native history. An admitted scan can need several short native
read batches, which continue in the background without further requests.
Each scan is limited to 64 reported branches, 8,192 revisions, and 55 seconds.
If access, branch consistency or traversal limits prevent a usable observation,
the commit data is unavailable or incomplete rather than zero. Issue and pull request totals are separate and
remain available while the commit data is being collected.

## Browser verification

Browser verification covered the branch picker, nested file search, Markdown README, and the repository layout at mobile, desktop, and ultrawide sizes in both themes.

### Close or delete a pull request

Instance administrators, Team owners, repository owners and the author can
close a pull request they can already access. Other repository writers retain
their existing close permissions. Closing preserves the discussion and lets an
authorized user reopen the request. These permissions do not grant anyone new
access to a private repository.

To remove a request and its discussion from normal views, select **Delete
pull request** and confirm. That action is limited to the four roles above;
a generic writer cannot delete someone else's request. An ordinary closed or
merged request can also be deleted. Deleting does not modify Lore branches,
revisions or completed merges. SourceLab retains the request's audit record
and history internally.

Deletion is unavailable in an archived repository or read-only instance,
for mirror-managed reviews retained by synchronization, or while a merge or review suggestion has an unsettled native outcome. Cancel
a queued merge or reconcile the native outcome before trying again. Close a mirror review rather than deleting
it if you want to reject the proposed resolution.


## Instance-wide search

Use the Search box in the header, then choose **Repositories**, **Issues**, or
**Pull requests**. The query stays in the URL when switching result types, so
you can share the search or return to a numbered page with your browser's Back
button. Issue search matches titles and descriptions. Pull request search also
matches source and target branch names. Search terms are literal rather than
SQL patterns.

Only accessible repositories with the corresponding feature enabled contribute
work results or totals. Signed-out visitors can search issues in public
repositories; viewing and searching pull requests require a session. Private
repositories appear only for users with the same grants needed to open each
result. Repository-level searches remain available on each Issues and Pull
requests list; source contents are searched separately in Code search.
