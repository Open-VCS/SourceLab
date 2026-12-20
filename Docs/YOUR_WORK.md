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
  SourceLab stores the request and the two comparison revision hashes. When you
  start from a repository's **Pull requests** or **Branches** page, creation
  and review stay in that repository. You do not need to pick it again.
- The pull request has a Markdown description, discussion with Markdown
  preview, review requests, assignees, and a **Changes** view backed by
  the official Lore CLI. An authorised reviewer can approve or request
  changes. The summary counts the most recent decisive verdict from each
  eligible reviewer. The author or permitted maintainers can close or reopen
  the request without changing either branch. Reviewing does not push anything.
  With a managed Lore remote, eligible writers can check and merge an
  unchanged reviewed pair. The result is a real native Lore revision.
- **To-do list** stores personal work for later. Add an issue or pull request
  and complete it from the list. Stars and recently viewed resources are
  also saved to the signed-in account, not shared with other users.
- **Teams** lists the user's memberships and repositories grouped by project.
  The signed-in Team profile and work directory both offer **All**, **Active**
  and **Archived**. Archived entries keep their canonical links and permissions.
  Filtering does not change the public Team profile.
- **Milestones** shows Open, Closed, and All, name search, due dates, and
  completion from linked issues. Maintainers can create or update a milestone
  in a repository they manage; clicking it opens the repository's filtered
  issue list. Assign or clear a milestone from the issue page.
- **Activity** includes available repository creation, web-published Lore
  revisions, issues opened/closed, issue comments, and pull requests,
  discussion and reviews. Filters show your own authored events, events from
  repos you belong to, starred repositories, or all activity you can access.
  The dedicated timeline also filters by revisions, issues, pull requests,
  comments, submitted reviews, or repository creation.

## Boundaries and upgrades

The dashboard does not provide built-in CI or a complete audit log. For managed repositories, opening or refreshing **Activity** in a
repository scope establishes a quiet baseline and checks a bounded set of
remote branch tips on subsequent visits. A changed tip not otherwise recorded
appears once, as observed Activity without a claimed pusher, push timestamp,
or guarantee of intermediates. Branch creation/deletion and merges done
externally are not inferred from the tip. Use the recorded PR merge event for
merges made in SourceLab.

Web merge uses unchanged pinned revisions, an isolated checkout, and stock
Lore's non-force conditional push. It does not include a newer source commit
that wins a concurrent push. Lore rejects an outdated target. Linked
repositories and oversized source/target views are not merged here. Resolve
conflicts or update stale branches in Lore and open a new request for the
new hashes; older requests may need recreation to capture stable branch IDs.
SourceLab records a specific candidate before pushing and verifies it at the
target before marking the request merged; a retry reconciles that same
candidate, not a newly generated merge. Existing pull requests without captured revision hashes
retain their discussion but do not show a misleading comparison.

Personal queues, reviews and the web revision ledger use additive SQL
migrations. Existing users and repositories are unchanged. Queries apply
current repository access before returning rows or counts, so stale access
cannot expose private titles or links. The feed and lists are paginated.
No official Lore binaries are changed.

## Browser verification

Browser verification covered the dashboard in both themes at mobile, desktop, and ultrawide sizes; milestones and linked issues; pull request review and merge; and native revision activity.

## Per-repository pull request settings

Repository administrators can open **Settings → Pull request settings** to
enable or disable new pull requests and web merges for a repository, set the
minimum number of independent approvals (0–20), and customize the default
message for new web merge commits. Disabling the feature does not delete
existing pull requests or reviews.

A participant can contribute at most one approval. The author, suspended
users, and users without current repository participation do not count.
SourceLab uses the latest approval or request for changes from each
participant; an ordinary comment does not replace a verdict. Active requests
for changes still block merging even when the minimum is zero. The same rule
is applied at readiness, when reserving a candidate, and again just before
the native push. Recovery can still record a merge already accepted by Lore
even if an administrator subsequently changes the policy.

A blank commit template keeps the built-in message. For example:

```text
Merge %{source_branch} into %{target_branch}: %{title}

SourceLab pull request %{id}
```

The four variables shown above are the only supported names. The expanded
message is passed as literal text to the official Lore client; it is not
a shell command or a script. The saved template applies when SourceLab
prepares a new candidate; retrying an already prepared candidate retains its
original commit hash and message.

These rules apply to **SourceLab web merges**, not direct native Lore pushes.
An existing repository upgrades additively: the approval minimum defaults
to zero and the message stays unchanged until a repository administrator
configures a template. No repository content or review history is rewritten.

### Inline pull request threads

Open **Changes** and jump to a file from the **Changed files** tree. Switch
between **Unified** and **Side by side** without reloading the comparison or
moving review threads to another line. Select an old or new line number to
leave a Markdown comment. Use **Through line** to comment on a range within the same hunk.
Collaborators can reply; the thread author, pull request author, or a contributor
with write access can resolve or reopen a thread. Closed or archived reviews
remain readable but cannot be changed.

Inline threads belong to the original base revision, head revision, file path,
and side. When a pull request is refreshed, older threads appear under
**Threads outside the displayed diff**, rather than being attached to
potentially unrelated lines. Threads do not change merge approval policy.

### Private per-file review progress

In **Changes**, mark a file as reviewed from its diff header or the check
button in the **Changed files** tree. The progress bar counts every changed
file, including binary files. Marks persist when you reload or switch layouts,
but are private to your account; they are not approvals or merge requirements.
If either pinned revision changes, the new comparison starts with no marks.

### Draft pull requests

Select **Create as a draft** to ask for early feedback without opening the
pull request for merging. A draft uses the repository’s normal visibility and
supports comments, reviews, and ordinary source refresh where eligible. The
author, while they still have repository participation, or a repository writer
can **Mark ready for review** or **Convert to
draft** while the pull request is open. Toggling readiness neither changes
the Lore pins nor clears existing approvals; the usual merge policy still
applies. A draft cannot be merged, and an in-flight merge cannot be converted
to draft. Mirror conflict-resolution pull requests cannot be drafts.
