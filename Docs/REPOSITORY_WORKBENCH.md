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

## Browser verification

Captures show the production web build served by a local SourceLab Go server,
SQLite, and stock Lore. The repository and revisions shown are disposable
test data rather than the contents of the reference screenshots.

| View | Light | Dark |
| --- | --- | --- |
| Mobile | [390 px](visual/repository-workbench/repository-light-390.webp) | [390 px](visual/repository-workbench/repository-dark-390.webp) |
| Desktop | [1440 px](visual/repository-workbench/repository-light-1440.webp) | [1440 px](visual/repository-workbench/repository-dark-1440.webp) |
| Ultrawide | [5120 × 1440](visual/repository-workbench/repository-light-5120.webp) | [5120 × 1440](visual/repository-workbench/repository-dark-5120.webp) |

[Find file across directories](visual/repository-workbench/repository-find-file.webp) ·
[Lower page and Markdown README](visual/repository-workbench/repository-readme.webp)

[Native branch picker](visual/repository-workbench/repository-branches.webp)
