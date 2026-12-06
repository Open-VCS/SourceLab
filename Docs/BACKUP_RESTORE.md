# Backup and Restore

SourceLab stores application metadata in its SQL database and repository content
in the configured repository storage roots. A complete backup therefore has two
parts, and the CLI captures both in one archive.

```sh
sourcelab backup  /backups/sourcelab-2026-12-06.tar.gz
sourcelab verify  /backups/sourcelab-2026-12-06.tar.gz
sourcelab restore /backups/sourcelab-2026-12-06.tar.gz --confirm
```

The commands read the same configuration as `serve`: `SOURCELAB_DATABASE_URL`,
`SOURCELAB_REPOSITORY_ROOT`, and `SOURCELAB_LORE_DATA_ROOT`. Stop SourceLab
before taking a production backup so repository writes are quiescent; the
database snapshot itself is consistent while the service is running.

## What the archive contains

| Path | Contents |
| --- | --- |
| `manifest.json` | Format version, creation time, SourceLab and pinned Lore versions, database backend, archive layout, entry counts, and SHA-256 checksums |
| `database/sourcelab.db` | SQLite snapshot made with `VACUUM INTO` |
| `database/postgres.sql` | PostgreSQL logical dump made with `pg_dump` |
| `database/mysql.sql` | MySQL/MariaDB logical dump made with `mysqldump` or `mariadb-dump` |
| `repositories/...` | The configured repository root (`SOURCELAB_REPOSITORY_ROOT`, default `.data/go-lore/repos`) |
| `lore-data/...` | The configured Lore data root (`SOURCELAB_LORE_DATA_ROOT`, default `.data/lore`) |

The archive is a gzip-compressed tar stream. Every file carries a SHA-256
checksum in the manifest, and `verify` recomputes every checksum and compares
the exact entry set before reporting success. The manifest is written last so
backups and verification both stream without loading repositories into memory.

### Deliberately excluded

- Database credentials, connection strings, and environment variables.
- The Lore signing key (`SOURCELAB_LORE_SIGNING_KEY_FILE`, default
  `.data/lore-signing-key.pem`). Back it up separately with the same care as the
  database; losing it invalidates tokens already issued to native Lore clients.
- Files outside the configured repository and Lore data roots.

The archive still contains sensitive application data, including user password
hashes, session rows, private repository content, and issue text. It is created
with mode `0600`. Encrypt it at rest with your normal backup tooling and apply
the same access controls as the database.

## Consistency and live services

- **SQLite** uses `VACUUM INTO`, which reads a consistent snapshot including
  committed WAL content.
- **PostgreSQL** uses `pg_dump --format=plain --no-owner --no-privileges`. Use
  `pg_dump` from the same or a newer PostgreSQL major version than the server.
- **MySQL/MariaDB** uses `mysqldump` or `mariadb-dump` with
  `--single-transaction --skip-lock-tables --routines --triggers`.
- **Repository and Lore data** are read directly from disk. Stop SourceLab (or
  at least quiesce repository writes) if you need a point-in-time match between
  the database and repository trees. A running service can otherwise record a
  repository row and finish writing its workspace during the archive walk.

The backup output path must be outside both storage roots. SourceLab refuses to
write an archive into repository internals, and it refuses a SQLite database
that lives inside a storage root because the database file would be archived
twice and potentially copied while live.

The repository root and Lore data root must be distinct, non-overlapping
directories. Overlapping roots would archive the same files twice and make
restore destinations ambiguous, so backup and restore reject that
configuration.

## Prerequisites per backend

| Backend | Backup tool | Restore tool |
| --- | --- | --- |
| SQLite | none (bundled driver) | none |
| PostgreSQL | `pg_dump` on `PATH` | `psql` on `PATH` |
| MySQL/MariaDB | `mysqldump` or `mariadb-dump` on `PATH` | `mysql` or `mariadb` on `PATH` |

PostgreSQL tools accept the configured URL directly. Set `PGPASSWORD` or use a
`.pgpass` file when the URL does not contain a password; the commands pass
`--no-password` so an interactive prompt can never hang an automation.
MySQL-family tools receive the host, port, user, and database parsed from
`SOURCELAB_DATABASE_URL`, with the password passed through `MYSQL_PWD` rather
than the process argument list.

If the required tool is missing, the command fails with an explicit error and
writes nothing.

## Inspecting an archive

`verify` is read-only and safe to run on any archive:

```sh
sourcelab verify /backups/sourcelab-2026-12-06.tar.gz
```

It prints the manifest summary and verifies:

- the manifest format version is supported;
- SourceLab and pinned Lore versions are present;
- every archive path is relative and cannot traverse outside the restore root;
- the database artifact is present;
- the stored entry set exactly matches the manifest;
- every size, mode, symlink target, and SHA-256 checksum matches.

`backup --dry-run` performs the same configuration and tool checks without
writing a file:

```sh
sourcelab backup /backups/plan.tar.gz --dry-run
```

## Restore

Restore is destructive and requires an explicit confirmation flag:

```sh
# 1. Stop the SourceLab service (systemd, container, or process supervisor).
# 2. Keep the current data directories and database as a rollback copy.
# 3. Verify before changing anything.
sourcelab verify /backups/sourcelab-2026-12-06.tar.gz

# 4. Restore.
sourcelab restore /backups/sourcelab-2026-12-06.tar.gz --confirm

# 5. Start SourceLab and confirm readiness.
curl -fsS http://127.0.0.1:8080/ready
```

`restore --dry-run` verifies and prints the plan without writing; it does not
require `--confirm`.

### Overwrite behaviour

Without `--overwrite`, restore refuses to replace an existing SQLite database
or to merge into a non-empty repository or Lore data directory. With
`--overwrite`:

- an existing SQLite database is renamed to
  `<database>.pre-restore-<UTC timestamp>`, together with its `-wal` and `-shm`
  sidecars, before the restored file is installed atomically;
- an existing PostgreSQL, MySQL, or MariaDB database may be restored into;
  PostgreSQL runs the dump in a single transaction with `ON_ERROR_STOP`, while
  MySQL/MariaDB DDL is not transactional, so a failed MySQL restore may need a
  fresh database;
- storage roots are merged file by file. Extra files already present are not
  deleted.

The database backend recorded in the archive must match the configured backend.
A SQLite archive cannot be restored into PostgreSQL, and vice versa. Backend
mismatches are rejected before anything is written.

After restoring across SourceLab versions, run `sourcelab migrate` (or start
`serve`, which migrates automatically) so the schema matches the running
release. The archived SourceLab and Lore versions are recorded for audit; they
are not used to downgrade binaries.

## Path safety

Restore treats archives as untrusted input:

- absolute paths, `..` traversal, backslashes, volume names, and non-canonical
  paths are rejected;
- extraction verifies every target stays below the staging root;
- a symlink entry is created only when its target is relative, stays inside the
  same top-level storage root, and cannot escape through later entries;
- restore refuses to write through an existing symlinked parent directory;
- the full archive is verified before the first file is written.

## Manual alternative

For SQLite, stopping SourceLab and copying the database file plus the
`-wal`/`-shm` sidecars and both storage roots is a valid manual backup. The CLI
is preferred because `VACUUM INTO` produces a single consistent file, the
manifest records versions and checksums, and restore applies the safety checks
above.

## Current limitations

- Archives are full snapshots; there is no incremental or differential mode.
- Archives are not encrypted; encrypt them with external tooling.
- PostgreSQL restores require an existing, empty database. SourceLab does not
  create databases or roles.
- MySQL/MariaDB restore is not atomic because their DDL statements are not
  transactional.
- Backup does not quiesce repository writes; stop SourceLab for a strict
  point-in-time repository snapshot.
- Restore preserves file modes and symlinks but not numeric ownership, ACLs, or
  extended attributes; run restore as the same service user that owns the
  configured roots.
- Database installation and storage-root installation are not one atomic
  transaction. Keep the pre-restore data directories as a rollback copy if a
  restore is interrupted.
