# Repository audit log

Members with current repository administration permission can inspect the
audit log at `/<owner>/<repository>/audit-log`. The API is
`GET /api/v1/repos/{repo_id}/audit-log` with an optional non-negative
`offset`. It returns up to 25 events, newest first, with a deterministic
tie-break for timestamps that match. Responses are private and not cached.

SourceLab records the following completed database-backed administration
actions when performed through the repository API:

- Repository settings updates, archive/unarchive, and ownership transfer.
- Collaborator additions, removals, and changes of role.
- Pull request settings updates.
- Repository access token creation and revocation.

The mutation and event commit in the same transaction. If the audit event
cannot be persisted, the mutation is rolled back rather than reporting
success without a record. The event stores an action identifier, UTC time,
repository ID, actor ID, and an event ID. No request content, token identifiers
or values, email addresses, IP addresses, or changed values go in the audit
event. The UI resolves the current username when the account still exists.

Records start when this feature is installed: it does not replay older
process logs, track native Lore operations, or claim all administration work
is covered. Repository deletion still uses the operator process log; after
deletion there is no repository page from which to read earlier events.
There is no application route to edit or delete an individual audit entry;
this is not an external tamper-proof compliance log. Repository events remain
in the SQL database and are included in its backups.

SourceLab release publication and edits are also recorded when the write commits. Release notes and payloads are not included.

## Retention

The default is to keep repository audit events indefinitely. To expire them,
set **Server settings → Logging → Repository audit history retention** or set
`logging.repository_audit_retention_days` in `sourcelab.toml`.
`SOURCELAB_REPOSITORY_AUDIT_RETENTION_DAYS` overrides the file and web settings.

A value from **1 to 3650** permanently removes events older than that many
days. Set **0** to stop future cleanup. Changes apply without a restart; a
pass already underway may finish. The worker checks on startup and about once
a minute, removing up to 500 events per pass, and pauses in read-only mode.
It affects only repository audit events in the live database, not configuration
history, operational logs, or existing backup copies. Back up the database
before enabling this policy if you need to preserve older events.
