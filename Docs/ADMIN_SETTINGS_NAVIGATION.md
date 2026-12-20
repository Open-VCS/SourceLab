# Navigate instance settings

Server settings groups the sections that actually exist in the current
instance: General, Account and access, Repositories and mirrors, Storage
and recovery, Network and native Lore, Metrics and logging, Extensions
and experiments. A schema section without a group remains discoverable
under Other settings. The settings panel and mobile selector use the same
categories.

The URL identifies the active section, for example
`/admin/settings?section=authentication`. Opening that URL or using Back
and Forward shows the selected section. Moving between sections does not
discard edits; the save button still submits one validated TOML update.
Search spans all sections and accepts words from category, name,
description, key or environment variable. It does not search setting values.

When a setting requires a restart, saving it does not change the running
process. Its row shows **Currently running** and **After restart** until
you restart SourceLab or save the original value again. Environment
overrides still take precedence. Secret values are never displayed.

## Reference coverage

The GitLab screens are workflow and navigation references, not a request
to duplicate GitLab's storage architecture or present unsupported controls.

- **Instance overview:** meaningful repository, user, and team inventories.
  GitLab's “Groups” maps to **Teams** in the administration interface.
  Follow up with topics and repository navigation only where entities exist.
- **CI/CD:** runners and actual jobs. Distinguish tracked pipeline runs
  from individual executor steps that are not persisted.
- **Analytics and monitoring:** system health, storage and resources,
  live background jobs, and usage trends using real observed history.
  Do not infer historical totals from present rows or invent peer benchmarks.
- **Messages and moderation:** scheduled broadcast banners, abuse triage
  for real reportable targets, and configurable default issue labels.
- **Integrations:** signed system webhooks with bounded dispatch and
  visible delivery outcomes. Hosting a file hook is a separate, operator
  capability with a different trust boundary; never upload or run
  arbitrary scripts just because a reference screen lists file hooks.
- **Visibility and limits:** build enforceable repository creation,
  publication, quotas, retention, attachment/content and resource limits.
  Keep existing installations unchanged until an operator opts in.
- **Accounts and credentials:** build real web/session policies,
  account lifecycle controls, scoped service identities, token expiry
  and Lore device/authentication rules. Do not copy unimplemented
  OAuth registration, Git SSH key selectors, feed tokens or browser MCP
  controls into the settings list. Add them only when the corresponding
  SourceLab mechanism and enforcement exist.
