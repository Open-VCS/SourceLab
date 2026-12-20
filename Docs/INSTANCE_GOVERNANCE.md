# Instance administration and governance

## Where a setting belongs

Instance values belong in `sourcelab.toml`. The configuration schema owns
validation, defaults, live/restart semantics and environment precedence.
Team and repository values belong to their respective records,
not to a second store for instance settings. Expose local and effective
values separately. A reset removes a local contribution; it does not
copy the current parent value. Enforce restrictions at the operation
boundary, including workers, not only in forms.

## Managed repository deletion

An instance-wide pause takes precedence over the owning shared Team's pause.
A Team can reset to inheritance, not grant an exception. This governs new
SourceLab deletion requests and retries; archive and native authorization are
unchanged. See [Repository deletion policy](MANAGED_REPOSITORY_DELETION.md).

## Pull request approval minimums

- **Instance Settings → Repositories:** minimum independent approvals
  for merges by SourceLab (`repositories.minimum_web_merge_approvals`).
  `SOURCELAB_MINIMUM_WEB_MERGE_APPROVALS` takes priority over TOML, as for
  other instance settings.
- **Team → Merge policies:** an active owner can add a stricter
  minimum for repositories in that Team. Zero inherits.
- **Repository Settings → Pull requests:** a repository administrator can
  add a stricter minimum or reset to inheritance. The page shows the
  instance and Team minimums and the effective total.

In read-only mode, Team owners and repository administrators can still
inspect saved, inherited and effective merge rules. Changes and resets are
disabled at both scopes. If the browser cannot load the instance policy,
use **Retry** to check it again without leaving the settings page.

The greatest of the three minimums wins, not their sum. For example,
instance 1, Team 2 and repository 3 requires three independent
approvals; resetting the repository returns to two. All values allow
0–20; existing values are retained and both new parent minimums default
to zero. The readiness checks, synchronous merge and merge worker
use the effective floor. Queued merges recheck it before publication.
Changes apply live to subsequent authorisation decisions; they cannot
recall a native push already admitted.

This governs SourceLab pull request merges, not direct native Lore
pushes or mirror writes. For a protected target, configure native branch
protection separately. No Lore binary or client modifications are involved.

The team endpoint is
`GET /api/v1/teams/{team_id}/merge-governance`.
`PUT` takes `{"minimum_approvals": 2}`. Both are owner-only. Responses
include `minimum_approvals`, `instance_minimum_approvals` and
`effective_minimum_approvals`. Repository pull settings retain the
existing `minimum_approvals` field and add `approval_policy` with the
instance, team and effective values.

Team owners can also inspect issue and visibility defaults, issue intake, managed
mirroring, and the repository quota while read-only. The saved local value and
effective policy stay visible; controls for changing or resetting them stay
disabled. A pending read-only configuration change takes effect after restart.

## Required external revision checks

The instance, owning Team and repository can each add check contexts. The
strict union is required to report success for the reviewed Lore revision.
Lower scopes cannot waive inherited checks. Readiness, merge admission and
final publication use the effective policy. See [required revision checks](REQUIRED_REVISION_CHECKS.md).

## Terms of Service and Privacy Policy

Instance administrators can publish a versioned Markdown policy and require
explicit acceptance before browser users continue. See
[Instance web policy](INSTANCE_WEB_POLICY.md) for configuration, recovery,
and the boundary between browser access and native Lore or machine credentials.

## Administration coverage

This inventory distinguishes shipped controls from the next work. It is not
a statement that every setting is inheritable or every operation is governed
by the browser.

| Area | Available now | Next independently testable work |
| --- | --- | --- |
| Administration workspace | [Categorised and searchable settings](ADMIN_SETTINGS_NAVIGATION.md), [background job inspection](ADMIN_BACKGROUND_JOBS.md), [resource stats](INSTANCE_STATS.md), [daily observations](INSTANCE_USAGE_TRENDS.md), and instance-wide Users, Access groups and Repositories views | Make operational failures and data freshness clear without inventing missing series or claiming worker health from a stored job state. |
| Accounts and access | [Registration email policy](ADMIN_REGISTRATION_EMAIL_POLICY.md), [invitations](ADMIN_REGISTRATION_INVITATIONS.md), [password rules](ADMIN_LOCAL_PASSWORD_POLICY.md), [browser sessions](WEB_SESSION_POLICY.md), [passkeys](BROWSER_PASSKEYS.md), [external OIDC](EXTERNAL_WEB_OIDC.md), and [machine identities](INSTANCE_SERVICE_ACCOUNTS.md) | Identify which account actions require verified email and prove lockout-safe recovery; document what each action does to web and native credentials. |
| Teams, repositories and issues | [Team governance](TEAM_GOVERNED_REPOSITORIES.md), [public visibility restrictions](REPOSITORY_VISIBILITY_POLICY.md), [personal repository quotas](USER_OWNED_REPOSITORY_QUOTA.md), and the issue default described below | Add policy inheritance only where server checks can enforce it. Prove that overrides and resets preserve existing repositories and that native and background operations respect the documented boundary. |
| Pull requests and branches | Approval floors described above, [native branch protection](NATIVE_BRANCH_PROTECTION.md), [required checks](REQUIRED_REVISION_CHECKS.md), [background merges](BACKGROUND_PULL_MERGES.md), and [source commit limits](PULL_COMMIT_POLICY.md) | Extend effective policies for merge strategies. Changes made after a merge is queued must be enforced before publication. |
| CI/CD and storage | [Runner scopes](SOURCE_LAB_SHARED_RUNNER_DESIGN.md), [CI variables](CI_VARIABLES.md), and [package storage](repository-packages.md) | Introduce scoped concurrency or capacity limits only with matching lease or admission enforcement. Distinguish logical tracked bytes from physical storage. |
| Mirrors, webhooks and extensions | [Managed mirror policy](MANAGED_MIRROR_POLICY.md), [system hooks](SYSTEM_HOOKS.md), and [preview plugins](PREVIEW_PLUGINS.md) | Define enforceable integration availability policies, including revalidation in scheduled workers; never put credentials in inspection results. |
| Backups and recovery | [Scheduling, archive retention, verification and confirmed offline restore](BACKUP_RESTORE.md) | Show verified recovery status only when backed by real results. Restore remains explicit and must preserve existing archives and data. |
| Maintenance and operations | [Metrics](PROMETHEUS.md), [operational logs](OPERATIONAL_LOGS.md) and the administration views above | Define the scope of maintenance before exposing a toggle. Preserve health and admin recovery while testing browser, worker, and stock Lore paths separately. |
| Communications and audit | [SMTP configuration](ADMIN_SMTP.md), [announcements](INSTANCE_ANNOUNCEMENTS.md), [abuse reports](ADMIN_ABUSE_REPORTS.md), and [repository audit events](REPOSITORY_AUDIT_LOG.md) | Expand notification delivery and auditable operations with bounded, redacted retention. An audit view must identify only events actually recorded by SourceLab. |

### Acceptance gates for changes

- Persist instance policy through the TOML schema. Verify precedence,
  validation, existing-install defaults, and live or restart behavior.
- Show inherited, local and effective values distinctly. Test reset and
  denied writes at the API or operation boundary, not only in the UI.
- Verify relevant worker, native Lore and browser behavior before claiming
  parity. Document what is outside the control, such as an already-admitted
  native push. Keep the official Lore binaries unchanged.
- Test new layouts at desktop and narrow mobile widths; use existing
  SourceLab components and expose only supported operations.

### Expected source revision

Set `repositories.require_merge_head_revision` to require direct pull request
merge requests to include the exact reviewed, 64-character `head_revision`.
Team owners and repository administrators can also require the pin under
**Merge policies** or **Pull request settings**. Any of the three scopes can
require it; a lower scope cannot turn off an inherited requirement. Uncheck
and save to remove a local requirement. Settings show the inherited and
saved effective rule. An omitted pin is rejected with HTTP 428 when required
at admission. A stale supplied pin is always rejected with HTTP 409. The browser already sends the pin;
background merge jobs require both source and target pins independently.
This live setting defaults to off for API compatibility and does not
change the official Lore protocol.

### Team invitation lifetime

Under **Administration → Server settings**, set **Team invitation lifetime** to 1–720 hours. The default is seven days (168 hours). Set `teams.invitation_lifetime_hours` in TOML, or use `SOURCELAB_TEAM_INVITATION_LIFETIME_HOURS` to override it at deployment. Changes apply to new Team and access group invitations only. Pending invitations retain the exact expiry shown when they were issued. Account registration links are separate.

### Issue tracking in new repositories

Set **Enable issues in new repositories** under **Administration → Repository policies**. The default is on. It can also be set as `repositories.default_issues_enabled` in TOML or overridden via `SOURCELAB_DEFAULT_REPOSITORY_ISSUES_ENABLED`. The setting applies to new SourceLab-managed repositories immediately and never rewrites existing settings or issues. Repository administrators can override the starting value from repository settings. Pull requests and native Lore operations are unaffected.

### Inspecting background jobs

**Administration → CI/CD → Jobs** lists up to 25 jobs per page.
Search or filter within a queue, then use **Next page** and **Previous page**.
Use the named Status options to find a mirror outcome, or choose **Enter an exact
status code** to filter for a code from an older installation or log.
Refresh keeps the current page; changing the queue or applying filters returns to the first page. Pipeline schedules show the time of the last recorded scheduling decision
separately from the next due time. A retry without a recorded outcome does
not update the decision time. The listing reflects the live queue, so
new or rescheduled jobs can move between pages. Unfinished pipeline and
revision-check attempts and webhook sends with expired leases appear as queued. For revision
checks, the assigned runner stays visible because the assignment persists
across attempts. It does not expose job
payloads, credentials or worker leases, or retry or cancel jobs. When the
instance is running in read-only mode, each queue reports that its work is
paused. The page still shows recorded job states, not live worker status.
Saving a pending read-only change does not change this notice until restart.

### Issue defaults for new team repositories

Team owners can choose **Inherit instance default**, **Enabled**, or **Disabled**
in the team's **Repository creation** section. The page displays the current
effective value. This preference only initializes the issue setting of newly
created repositories. It does not modify existing repositories, and repository
admins retain their existing control of the issue feature. If provisioning
starts and has to be retried, the reserved repository keeps its original issue
setting even if the Team default has changed. Older reservations that did not
store the setting capture the effective default when first retried.

### Fresh approvals after a source revision refresh

The instance setting `repositories.require_refreshed_source_approval` (environment
override `SOURCELAB_REQUIRE_REFRESHED_SOURCE_APPROVAL`) and the Team policy can
require approvals to match the refreshed source revision. Clearing the local
repository preference does not waive a parent requirement. A policy does not
add to the existing approval minimum, which is configured separately.

The setting is off at the instance and Team scopes by default. Existing
repository preferences are retained. Mirror resolution reviews still require
the exact source revision regardless of these settings. Native Lore pushes
are not governed by this web merge policy.

### Resolved review discussions

Enable **Require resolved pull request discussions** in instance repository settings
(`repositories.require_resolved_merge_threads`, with environment override
`SOURCELAB_REQUIRE_RESOLVED_MERGE_THREADS`). Team owners and repository admins
can enforce it for their own scope. Clearing a local checkbox restores inheritance;
neither scope can turn off a parent requirement. The effective rule is visible
before saving other settings.

When enforced, SourceLab blocks direct and queued PR merges while any published
inline review discussion remains unresolved, including discussions anchored to
an older comparison. Unpublished review drafts and general comments do not count.
The merge checklist reports the rule. If the policy tightens after a merge is
prepared, existing discussions may still be resolved so the same candidate can
be retried. Native Lore pushes and already-accepted merges are unchanged.

### Source branch retention on merge

Under **Administration → Repository policies**, enable **Keep source branches
after pull request merges** to disallow the optional branch archive attached
to a SourceLab merge. Set `repositories.retain_merge_source_branch` in
`sourcelab.toml`, or override it with `SOURCELAB_RETAIN_MERGE_SOURCE_BRANCH`.
The setting takes effect live and defaults to off. Team owners and repository
administrators can require retention in **Merge policies** and **Pull request
settings** respectively. The settings show the inherited and effective rules.
Unchecking a local requirement restores inheritance; any enabled scope wins.

The merge dialog explains when retention applies. Direct and background
requests cannot request archival when the effective rule requires retention.
If the setting changes before publication, resubmit without requesting
deletion. If a merge was already published and the rule takes effect before
archival, SourceLab records the successful merge and keeps the branch. The
policy does not change separate manual branch administration or native Lore
commands, and cannot recall an archive already sent to Lore.
