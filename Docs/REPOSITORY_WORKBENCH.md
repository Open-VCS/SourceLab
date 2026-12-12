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
- **History**, **Code** and copying the exact revision use VersionLab's actual
  history and native clone information. Supported revision timestamps and
  known author usernames come from Lore metadata and VersionLab accounts.
- **Star**, the repository-scoped **Pull requests** list, **Issues**,
  **Compare**, and permitted **Settings** use their real services and check
  current repository visibility. A star does not grant access.

This is not a GitLab feature clone. It does not display unimplemented CI/CD,
tag management, forks, project-language/storage statistics, or an editor
for authoring README and other files. It also does not invent per-file
last-commit information when a native tree listing has none. All operations
use the unmodified official Lore tooling.

## Browser verification

Browser verification covered the branch picker, nested file search, Markdown README, and the repository layout at mobile, desktop, and ultrawide sizes in both themes.
