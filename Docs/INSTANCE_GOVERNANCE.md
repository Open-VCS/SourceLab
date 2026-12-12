# Instance administration and governance

## Where a setting belongs

Instance values belong in `sourcelab.toml`. The configuration schema owns
validation, defaults, live/restart semantics and environment precedence.
TeamNamespace and repository values belong to their respective records,
not to a second store for instance settings. Expose local and effective
values separately. A reset removes a local contribution; it does not
copy the current parent value. Enforce restrictions at the operation
boundary, including workers, not only in forms.

## Pull request approval minimums

- **Instance Settings → Repositories:** minimum independent approvals
  for merges by SourceLab (`repositories.minimum_web_merge_approvals`).
  `SOURCELAB_MINIMUM_WEB_MERGE_APPROVALS` takes priority over TOML, as for
  other instance settings.
- **TeamNamespace → Merge policies:** an active owner can add a stricter
  minimum for repositories in that Team. Zero inherits.
- **Repository Settings → Pull requests:** a repository administrator can
  add a stricter minimum or reset to inheritance. The page shows the
  instance and Team minimums and the effective total.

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

## Terms of Service and Privacy Policy

Instance administrators can publish a versioned Markdown policy and require
explicit acceptance before browser users continue. See
[Instance web policy](INSTANCE_WEB_POLICY.md) for configuration, recovery,
and the boundary between browser access and native Lore or machine credentials.

## Milestone audit and remaining work

| Area | Reuse from Dev | Next deliverable and acceptance |
| --- | --- | --- |
| Admin workspace | User, team, repository and runner pages; operational usage and restart markers | Group real routes into a responsive dedicated workspace. Add settings search, useful error states, live health and real queue records. None of the reference pages should imply an unsupported operation. |
| Account and access | Public registration gate, welcome Markdown, account and team invitations with separately configurable expiry, MFA/OIDC, sessions, protected admin lifecycle | Instance invitation and account policies; device credential and browser session lifetimes, revocation and remaining account controls. Prove account, web and stock Lore paths obey the corresponding policy without locking out the last admin. |
| Teams, repositories, issues | Repository/team creation settings, project team allowlists, native ACLs, repository issue default and override, repo metadata | Effective defaults and restrictive override/reset for visibility, creation, quotas, deletion and issue settings. Prove parity for web, API and native operations where supported. Never reclassify existing public/private repositories silently. |
| Pull requests and branches | Merge readiness, branch protection, external checks, merge queue, [source-only commit admission limits](PULL_COMMIT_POLICY.md) | Extend approval inheritance into merge strategies and required checks. Test queued policy changes and publish-time fences; distinguish native push policy. |
| Runners, CI and storage | Instance/team/repo runners; package and artifact storage; size and snapshot settings | Scoped concurrency and retention, operator-visible usage and capacity. Count only actual measured bytes and distinguish logical from physical storage. |
| Mirrors and integrations | Scheduled Git/Lore mirrors, webhook delivery and signed plugin catalog | Operator policy for mirror eligibility, destinations and outbound integrations; test worker revalidation and credentials without exposing them. |
| Backups and recovery | Backup scheduling, retention and restore tooling | Measurable recovery status and restore verification. Keep destructive restores explicitly gated, and confirm backup compatibility with existing data. |
| Maintenance and operations | Health checks, stats sampler, resource settings and worker leases | Define and enforce maintenance across covered mutation paths; preserve health and administrator recovery access. Do not represent an HTTP-only gate as native or worker maintenance. |
| Notifications, audit and branding | In-app notifications, operation-specific audits, instance branding and Labs | SMTP delivery/verification, redacted durable history and retention, announcements and availability policies. Keep secrets out of responses and logs; audit only what the system actually records. |


### Expected source revision

Set `repositories.require_merge_head_revision` to require direct pull request
merge requests to include the exact reviewed, 64-character `head_revision`.
An omitted pin is rejected with HTTP 428 when enabled. A stale supplied pin
is always rejected with HTTP 409. The browser already sends the pin;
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
Refresh returns to the first page. The listing reflects the live queue, so
new or rescheduled jobs can move between pages. It does not expose job
payloads, credentials or worker leases, or retry or cancel jobs.
