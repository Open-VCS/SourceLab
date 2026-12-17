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

Repository administrators can open **Activity** in the repository sidebar.
It is separate from **Usage** (tracked storage), and opening Activity never
scans Lore.

The charts and **Exact daily counts** report the last 30 UTC dates, including
today. They count issues opened, pull requests opened, and web commits
SourceLab successfully recorded. Closing or merging an item does not remove
its creation from the report. Deleted items are not counted; disabling Issues
or Pull requests hides that category, rather than showing it as zero. The
report is calculated from retained records, so counts can change if records
are removed or features are enabled or disabled. Zero means no matching
records, not proof that nothing happened on that date.

The report is private, rechecks current repository permissions and is not
cached. It adds no analytics collection, new retention or tracking of
individuals. It does not include native Lore pushes, mirrors, browser
visits, unique visitors or clones. This is not an audit or traffic report.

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
