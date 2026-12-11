# SourceLab instance configuration

SourceLab stores instance-wide application settings in `/data/sourcelab.toml`.
With the official container, persist the **directory** `/data` as a volume.
Use `SOURCELAB_CONFIG_FILE` to pick a different path (the bootstrap alias
`SOURCELAB_CONFIG` also works). This is especially useful for a native process
without access to `/data`. The path itself is resolved before loading TOML.

- [Complete official-container example](../config/sourcelab.container.example.toml)
- [Complete native example](../config/sourcelab.example.toml)

To print an example without opening a database or writing any configuration,
run `sourcelab config-example` (add `--container` for the official image profile).

## Custom instance icon

In **Server settings → Instance → Instance icon**, choose a PNG or JPEG and
save your changes. The icon is public and applies immediately to the site
header, browser favicon, and the web app manifest. Existing installed
shortcuts may refresh their icon on the browser's own schedule.

To manage it in TOML instead, set `icon` in the `[instance]` section to a
single-line `data:image/png;base64,...` or `data:image/jpeg;base64,...` string.
Use `icon = ""` or the web **Use default icon** button to restore the bundled
SourceLab icon. SourceLab accepts images up to 64 KiB decoded and 512 pixels
on each side; URLs, SVGs, and other formats are not accepted. A nonempty
`SOURCELAB_INSTANCE_ICON` overrides the TOML value.

## Precedence and defaults

An explicit process environment setting wins over TOML, and TOML wins over
built-in defaults. If a setting has multiple legacy environment aliases, the
first active alias wins; generated comments list the accepted names. Empty
values for most existing environment aliases continue to mean “not supplied.”
Environment settings and mounted secrets are **never copied** into the file.
The admin panel shows which environment variable is controlling a setting and
disables web editing until it is removed and the process restarted.

The official image uses built-in container defaults: web assets and official
Lore binaries are installed in the image, and the SQLite database, repository
storage, Lore data, signing key and managed TLS material stay at their
existing `/data` paths. Those packaged defaults are not recurring environment
overrides. An explicit `environment:` entry in your existing Compose file
continues to take precedence. To hand a setting over to TOML, first store the
intended value there, then remove the corresponding override when recreating
the container. Do not change an existing database or repository path to
“move” data; that selects different storage rather than migrating it.

The schema documents settings the supervised SourceLab server actually uses.
SourceLab controls the official Lore authorization exchange. Some old
low-level `SOURCELAB_LORE_AUTH_*` knobs were always superseded by that exchange
in the managed server; they are not exposed as editable no-op settings.
SourceLab uses the official, unmodified Lore binaries and continues to pin
their release version.

## First start and upgrades

- On a fresh start, the server writes a complete, commented file. Keep each
  setting in its own section; the comments give defaults, allowed values or
  ranges where applicable, and whether a restart is required.
- At startup, SourceLab validates the syntax and types, applies numbered
  `config_version` migrations, and inserts missing keys into their sections.
  Existing values and unrelated comments are retained. Unknown keys are kept
  and reported rather than deleted. Versioned renames and deletions are
  backed up beside the configuration file first (`sourcelab.toml.bak-*`).
  A document written by a newer unsupported schema, a malformed value, or a
  failed write stops startup; SourceLab does not substitute a default file.
- Files are written through a private temporary file in the same directory,
  synchronized, then atomically installed. New files and backups use
  restrictive filesystem permissions. A no-op reconciliation leaves the file
  unchanged. Bind-mount the parent directory, not one file, so that atomic
  replacement and migration backups can work.
- On the first upgrade from database-backed instance policy, SourceLab imports
  the display name, public registration, authentication requirement, and
  default repository visibility **only for missing TOML keys**. Environment
  overrides still win without changing the values stored in TOML. Accounts,
  administrator bootstrap metadata, repository access, and all repository
  data stay where they are. The old database rows are retained as an
  archival rollback snapshot, but the running server no longer reads or
  writes them as policy. A database marker is written after the configuration
  reconciles successfully; repeat starts are safe if startup was interrupted
  between those steps.
- If that database has already migrated and the TOML file goes missing,
  startup stops rather than reopening registration or anonymous access with
  defaults. Restore the same TOML file (or restore it to a new path and point
  `SOURCELAB_CONFIG_FILE` at it).
- Keep a protected backup of TOML and mounted secrets in addition to the
  database/repository backup. Restoring a database archive does not restore
  TOML, external secret mounts or other operator files. Older SourceLab
  binaries still read their old database settings; if rolling back, review
  the archived settings before exposing the downgraded server.

## Administration and live reload

Open **Account menu → Server settings** as an administrator. It shows the
current configuration, where each setting came from, and whether it is live
or restart-only. Sensitive values (including the database URL, JWT/PEM secrets,
and private key paths) are never returned by the API, even to administrators.
Deployment-critical settings such as storage roots, secret sources and
certificate paths are managed directly in TOML or by the deployment. Each
read-only row explains why the web UI cannot change it, and distinguishes
deployment ownership from an environment override or secret redaction.

Save server settings to apply live settings immediately or to stage restart
settings. Changes are validated together and written transactionally from the
panel's point of view: validation failure leaves the file and active policy as
they were. Version checks prevent an outdated panel from overwriting another
save or an operator edit. Authentication policy applies to the next request;
the repository default only affects newly created repositories.

A **Requires restart** badge is not a lock. Save those changes normally;
**Instance restart required** appears at the top of Server settings until
the saved values become active or are changed back to their active values.
Saving does not restart SourceLab.

A **Read-only** badge is separate. For example, the example Compose file
sets `SOURCELAB_PUBLIC_URL` and `SOURCELAB_LORE_PUBLIC_URL`. To manage
those URLs from the panel instead, first put the existing URLs in
`server.public_url` and `lore.public_url` in the mounted TOML file. Remove
the corresponding entries from the container environment, then recreate the
container. Keep any matching reverse-proxy and hostname mappings in place.

For manual TOML edits on Unix, send `SIGHUP` to the SourceLab process
(for example, `docker kill --signal=HUP sourcelab`). A successful reload
applies only the live settings; restart settings are marked pending. The panel’s
refresh action fetches the current snapshot and does not replace a process reload. Invalid
edits are rejected and leave the running configuration intact. Changing
process environment variables requires recreating/restarting the process.
Before disabling public registration on a fresh installation, create the first
administrator while the instance is isolated from untrusted networks.

The existing administrator settings endpoints continue to work as aliases for
the four legacy fields; their writes also go through validation and TOML.
Only non-sensitive public presentation fields are exposed by `/api/v1/instance`.

## Mounted secrets

For a mounted database connection string or legacy JWT secret, set
`SOURCELAB_DATABASE_URL_FILE` or `SOURCELAB_LORE_JWT_SECRET_FILE`, respectively.
For a private signing key mount, use `SOURCELAB_LORE_SIGNING_KEY_SECRET_FILE`.
The older `SOURCELAB_LORE_SIGNING_KEY_FILE` is intentionally different: it
designates the persistent key path that SourceLab may create if absent.
Equivalent file-path settings are in the generated TOML. Use absolute
container paths and mount the secret files read-only. A direct environment
value for a secret takes precedence over its corresponding mounted file.
If a configured secret cannot be loaded, startup fails rather than silently
using another value.

## Adding a setting

Define the key, typed default, help, validation, mutability, reload policy,
and any legacy environment aliases together in
`internal/instanceconfig/schema.go`. Use the typed configuration projection
for consumers; do not add an independent call to `os.Getenv` for application
settings. The schema table drives both first-start generation and reconciliation
and the administrator API. Regenerate both checked-in examples with
`sourcelab config-example` (pass `--container` for the container
example). CI compares the examples with the live schema. For a rename or
removal, add a numbered step to the same file’s `schemaMigrations` registry
and a test proving preservation and backup.

## Browser verification

Browser tests check the signed-in settings forms, changes with and without a restart, environment locks, administrator authorization, and mobile and desktop bounds.


### Instance creation policies

Server settings has two independent, live boolean controls:

- **Repositories → Allow users to create repositories** (`repositories.allow_user_creation`) governs new SourceLab and native Lore repositories.
- **Organisations → Allow users to create teams** (`organisations.allow_user_team_creation`) governs new teams, not new organisations or projects.

Both default to enabled. Disabling one limits that operation to instance administrators, without making them project maintainers or organisation owners. Existing access, team management, and work in existing repositories are unchanged. The deployment overrides are `SOURCELAB_ALLOW_USER_REPOSITORY_CREATION` and `SOURCELAB_ALLOW_USER_TEAM_CREATION`. No restart is needed when saving in Server settings.

### Announcements

Open **Server settings → Announcements** as an instance administrator to
publish plain-text banners on the SourceLab website. The form displays
schedule dates in your browser's timezone. The start is inclusive and the
end is exclusive; a blank start publishes immediately and a blank end keeps
the announcement active until you change or remove it. The site displays up
to five eligible active announcements, most recently started first.
Visitors who are not signed in do not receive signed-in announcements from
the server. Instance-wide sign-in requirements still apply.

A dismissible announcement is hidden in that browser only. Editing an
announcement creates a new revision, so everyone can see the new text.
Open tabs check for changes when they become visible and at least once a
minute while visible. Banners are not sent by email, webhook, Git, or Lore.
Announcements are authored records in the database, not settings in
`sourcelab.toml`, and are included in database backups.

For an integration check with Chromium installed, build the frontend and run
the Go-backed browser test from the repository root:

```sh
npm --prefix apps/web run build
SOURCELAB_TEST_ANNOUNCEMENTS_WEB="$PWD/apps/web/build" \
SOURCELAB_TEST_ANNOUNCEMENTS_BROWSER="$PWD/apps/web/scripts/native-announcements-browser.mjs" \
go test ./cmd/sourcelab -run '^TestAnnouncementsBrowser$'
```
