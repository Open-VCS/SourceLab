# Your work

Sign in and open **Home** to see the workbench. It groups your attention
queue and recent activity on the left and pull requests and quick access
on the right. On narrow screens, the panels stack. The workspace navigation
remembers its collapse state for this user in this browser.

- **Issues** shows assigned open issues and accessible issue listings. Issue
  assignees are managed on the issue itself, using SourceLab's existing
  repository permissions.
- **Pull requests** shows assigned, review requested, and created-by-you
  requests. Open **New pull request**, pick a repository you can write to,
  and select two different Lore branches with commits. For managed
  repositories these choices are read from the actual native Lore remote.
  SourceLab stores the request and the two comparison revision hashes.
- The pull request has a Markdown description, discussion with Markdown
  preview, review requests, assignees, and a **Changes** view backed by
  the official Lore CLI. An authorised reviewer can approve or request
  changes. The summary counts the most recent decisive verdict from each
  eligible reviewer. The author or permitted maintainers can close or reopen
  the request without changing either branch. Reviewing does not push or
  merge anything in Lore.
- **To-do list** stores personal work for later. Add an issue or pull request
  and complete it from the list. Stars and recently viewed resources are
  also saved to the signed-in account, not shared with other users.
- **Organisations** lists the user's memberships and repositories grouped by
  project. **Milestones** shows Open, Closed, and All, name search, due dates,
  and completion from linked issues. Maintainers can create or update a
  milestone in a repository they manage; clicking it opens the repository's
  filtered issue list. Assign or clear a milestone from the issue page.
- **Activity** includes available repository creation, web-published Lore
  revisions, issues opened/closed, issue comments, and pull requests,
  discussion and reviews. Filters show your own authored events, events from
  repos you belong to, starred repositories, or all activity you can access.
  The dedicated timeline also filters by revisions, issues, pull requests,
  comments, submitted reviews, or repository creation.

## Boundaries and upgrades

The dashboard does not invent CI, conflict status, inline review threads or
one-click merging. The activity feed is not a native Lore audit log: branch
changes, direct CLI pushes, and externally performed merges are not inferred
from branch pointers. Existing pull requests without captured revision hashes
retain their discussion but do not show a misleading comparison.

Personal queues, reviews and the web revision ledger use additive SQL
migrations. Existing users and repositories are unchanged. Queries apply
current repository access before returning rows or counts, so stale access
cannot expose private titles or links. The feed and lists are paginated.
No official Lore binaries are changed.

## Visual checks

Captures use a local SourceLab Go server serving the compiled web app,
SQLite, and the stock Lore 0.15.0 server and client. The workbench shows
disposable repositories, issues, comments and a pull request created in
that instance; nothing was loaded from a production instance.

| Viewport | Light | Dark |
| --- | --- | --- |
| 390 × 844 | [Mobile](visual/your-work/dashboard-light-390.webp) | [Mobile](visual/your-work/dashboard-dark-390.webp) |
| 1440 × 1020 | [Desktop](visual/your-work/dashboard-light-1440.webp) | [Desktop](visual/your-work/dashboard-dark-1440.webp) |
| 5120 × 1440 | [Ultrawide](visual/your-work/dashboard-light-5120.webp) | [Ultrawide](visual/your-work/dashboard-dark-5120.webp) |

The [pull request screenshot](visual/your-work/pull-request.webp) shows a
real Lore branch request after someone else submitted an approval.

See also [Milestones](visual/your-work/milestones.webp) and
[Activity](visual/your-work/activity.webp) with the same local data.
