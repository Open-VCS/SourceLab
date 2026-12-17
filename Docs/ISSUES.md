# Creating and discussing issues

Open the repository's **Issues** tab and choose **New issue**. The composer
opens over the issue list, leaving the current search, filters, and scroll
position in place. Choose **Cancel**, press Esc, or use the close button to
return to the list; reopening the modal on that page restores the in-memory
draft. The `/OWNER/REPO/issues/new` route still works as a direct link and uses
the same form.

Use the formatting controls in **Write** to insert Markdown, or type Markdown
directly. **Preview** shows the same rendering used after saving. Formatting
includes headings, bold, italic, strikethrough, quotes, bullet lists, links,
inline code, code blocks, and tables. Issue comments have the same editor and
preview. Raw HTML is displayed as text, not executed.

With repository write permission, select one or more existing labels, pick
an open milestone, or assign yourself or another registered user before
creating the issue. These fields are optional, and save together with the
issue in one transaction. Reporters can still create a title and description
without setting metadata they cannot edit. Archived repositories do not
accept new issues.

An instance administrator can turn **Allow new issues** off under
**Administration → Repository policies** to pause submissions across all teams
and repositories. Existing issues and comments remain usable, and the setting
does not change what features are enabled on any repository. Repository or team
owners cannot bypass the pause. Turn the control back on to restore existing
submission permissions without a restart. For deployments managed through
environment variables, set `SOURCELAB_ALLOW_NEW_ISSUES=false` instead.

To exercise the composer in a browser, run
`npx playwright test --project=preview tests/playwright/issue-composer.spec.ts`
from `apps/web` after installing Playwright Chromium.

### Repository work pages

Repository **Issues** and **Pull requests** show 20 results per page by default.
Use the numbered links to navigate while keeping the selected status and
search. You can bookmark a page; filters apply to the whole repository list,
not just the current page.

Instance administrators can change **Work items per page** under
**Administration → Repository policies** (1–100). It takes effect on the next
request without a restart. The TOML setting is
`[repositories] work_items_per_page`, and
`SOURCELAB_REPOSITORY_WORK_ITEMS_PER_PAGE` overrides it when set. This does not
affect comments, boards or the work dashboard.

### Team issue intake

Team owners can pause new issues across the Team from **Issue board → New issue
intake**. Existing issues and their comments remain available. Choose
**Inherit instance default** to remove the Team restriction. A Team cannot
allow new issues when an instance administrator has paused them. Repository
issue feature switches and existing permissions are unchanged.

### Repository issue intake

Under **Repository settings → Visibility and features**, repository administrators
can select **Pause new issues**. Existing issues, comments and boards remain
available. Clearing the checkbox restores inheritance, so an active Team or
instance pause still applies and is explained before saving. This setting
does not change whether the repository's Issues feature is enabled.

For API clients, set `pause_new_issues` through the existing repository PATCH
endpoint. The repository settings response exposes the local choice and
the inherited and effective restrictions in `issue_intake`.

### Administrative moderation without repository access

An instance administrator without repository access can still close or delete
one exact issue. In **Administration → Repositories**, find the repository and
choose **Manage issue**. Paste the UUID from the end of the issue link shared
by someone who can access it, then choose and confirm the action. Closing
preserves the discussion; deletion is permanent. This workflow doesn't list
private issues or disclose their titles, discussions or repository contents.

Both actions require the issue to belong to the selected, unarchived
repository with Issues enabled. Neither action is available on a read-only
instance. Completed changes are recorded in the repository audit log; the
operational log records the administrator, repository and issue IDs and action
only.

### Parent issues and sub-issues

Open an issue and find **Issue relationships** below its description. With
repository write access, use **Set parent issue** or **Add sub-issue** to
search for an existing issue in the same repository. Links work in both
directions and show the original issue number and state. **Remove** unlinks
the relationship without deleting the issue or changing its state.

An issue can have one parent and up to 100 immediate sub-issues. A link
cannot create a cycle. To move an existing sub-issue, remove its current
parent first. Closing either issue does not automatically close the other.
Deleted issues are unlinked from their parent and children. Existing links remain visible to readers in archived repositories and on
read-only instances. Neither allows link changes.

### Duplicate issues

Repository writers can select **Mark as duplicate** on an issue and find its
canonical issue in the same repository by `#number`, title, or description.
The duplicate links directly to the canonical issue, which lists its duplicates
in numbered pages. A duplicate has one canonical issue; a canonical issue
cannot itself be a duplicate while linked duplicates remain. Remove an
existing link explicitly to change it. Adding or removing a link never changes
either issue's status, comments, or labels.

To delete a canonical issue, remove its duplicate links first. Deleting a
duplicate cleans up its link but leaves the canonical issue untouched.
Repository access, archive and instance read-only rules still apply.

### Blocking dependencies

Use **Add blocking issue** when the current issue depends on another issue, or
**Add blocked issue** when the current issue is the blocker. Both issues show
the same relationship from opposite directions. You can remove it from either
issue. This is separate from parent issues and sub-issues.

Dependencies are informational: closing or reopening either issue does not
change the other's status, and deleting an issue removes its blocking links.
Both issues must belong to the same repository. A repository writer can edit
these links; archived repositories and read-only instances show links without
editing. Duplicate, self-blocking, and circular dependencies are rejected.
Each issue supports up to 100 dependencies in each direction.

### Custom issue fields

Repository administrators can open **Settings → Issue fields** to define
optional short text, a bounded whole number (−1,000,000,000 to 1,000,000,000),
Yes/No, ISO calendar date or single-select metadata. The field type does not
change after creation. Edit or archive a definition without losing earlier
issue values. Choices keep the same IDs when renamed or archived; readers
can still see an archived choice where it was selected before. An archived
field is visible on issues where it has a saved value, and cannot be edited
there until restored.

Use **Issue metadata → Issue fields** on the existing issue to set or clear a
value. Clear is separate from No or zero. Repository writers can edit;
other authorized readers can inspect the data. Archive and instance read-only
mode still allow inspection, but block saves. The API requires the exact
definition and value revisions; if either changed, reload before trying again.
Definitions and individual values do not widen access to an issue.

Each repository can have at most 24 definitions including archived ones, and
each single-select field at most 30 choices including archived ones. The audit
log records the type of change and actor, not the field value. This feature
does not change issue creation, status, listing, search or board behavior.

## Automation

See [Repository label bots](ISSUE_LABEL_BOTS.md) for adding one pre-approved
issue label with a repository-scoped machine identity.
