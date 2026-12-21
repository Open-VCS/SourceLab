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

For an XZ archive, use a `.tar.xz` filename; `.tar.gz` remains the default.
For example: `sourcelab backup /backups/sourcelab.tar.xz --compression-level maximum`.
Choose `fast`, `balanced` (default), or `maximum`. Verification and restore
recognize gzip and XZ from the file contents.

## What the archive contains

| Path | Contents |
| --- | --- |
| `manifest.json` | Format version, creation time, SourceLab and pinned Lore versions, database backend, archive layout, entry counts, and SHA-256 checksums |
| `database/sourcelab.db` | SQLite snapshot made with `VACUUM INTO` |
| `database/postgres.sql` | PostgreSQL logical dump made with `pg_dump` |
| `database/mysql.sql` | MySQL/MariaDB logical dump made with `mysqldump` or `mariadb-dump` |
| `repositories/...` | The configured repository root (`SOURCELAB_REPOSITORY_ROOT`, default `.data/go-lore/repos`) |
| `lore-data/...` | The configured Lore data root (`SOURCELAB_LORE_DATA_ROOT`, default `.data/lore`) |

The archive is a gzip- or XZ-compressed tar stream. Every file carries a SHA-256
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

PostgreSQL tools receive the configured URL with any database password moved
into `PGPASSWORD`. Set `PGPASSWORD` or use a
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

# 5. Start SourceLab with external access blocked and confirm readiness.
curl -fsS http://127.0.0.1:8080/ready
```

`restore --dry-run` verifies and prints the plan without writing; it does not
require `--confirm`.

### Review restored access before reopening

Keep the restored instance away from public web and native Lore traffic while
you verify it. A restore brings back the database state at the archive's
timestamp, including sessions, active credentials and access rules. It does not
carry forward account suspensions, password changes, token revocations,
membership removals or branch policy changes made after that point.

1. Compare the archive timestamp with your administrative audit records and
   incident notes. Reapply security changes made after the archive before
   reopening. Use the surviving logs or records from outside the restored
   database if the local history ended at the same timestamp.
2. Check privileged memberships, private repository access and protected
   branches. Use Administration → Users to reapply account restrictions.
   Account owners can revoke their own obsolete managed credentials in
   Preferences → Lore tokens. Review integration credentials separately; a
   database rollback does not change secrets already held by external systems.
3. Test from a separate authorized account and from an account that should
   not have access, using a fresh official Lore connection as well as the web
   interface. A green `/ready` is a startup check, not an access check.
   Keep external access blocked if you cannot establish the correct state.

Read-only mode alone is not an isolation boundary: authorized sign-in, reads
and clones can still work in that mode. Use the deployment's network controls
to keep both listeners private until these checks are complete. See the
[offline restore drill](PRODUCTION_DRILLS.md) for a disposable rehearsal.

### Overwrite behaviour

Without `--overwrite`, restore refuses to replace an existing SQLite database
or to merge into a non-empty repository or Lore data directory. With
`--overwrite`:

- the restored SQLite file is staged and flushed before the existing database
  is moved. Each restore keeps the previous database and its `-wal` and `-shm`
  sidecars in a unique directory named
  `<database>.pre-restore-<UTC timestamp>-<suffix>/`. The successful restore
  reports the path to the previous database within that directory. If the new
  file cannot be installed, SourceLab attempts to put the original files back.
  A database path with orphaned sidecars is not a safe destination; preserve
  the files and use a clean path;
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

- Manual CLI archives are full snapshots. For incremental backups, use scheduled restic mode below.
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

## Scheduled backups

The additional scheduled backup is disabled by default. Choose the data, storage mode,
frequency, UTC time, and existing destination inside the backup mount in server
configuration. The equivalent TOML is:

```toml
[backups]
enabled = true
scope = "database"   # database or full
mode = "full"       # full or incremental
full_compression = "gzip"            # gzip (.tar.gz) or xz (.tar.xz)
full_compression_level = "balanced" # fast, balanced or maximum
full_keep = 0       # 0 keeps all; set a positive number for full archive retention
frequency = "daily"  # daily, weekly or monthly
weekday = "sunday"   # weekly only
month_day = 1       # monthly only; clamped to the last day in shorter months
daily_utc = "02:00"  # UTC time for all frequencies (existing key)
storage_root = "/backups"
destination = "."
restic_password_file = "" # operator-only; required for incremental mode
```

- **Database scope** takes a live, consistent SQL snapshot. It does not
  include repositories, the Lore store, or generated transport certificates.
  SourceLab checks once per minute after readiness.
- **Full scope** adds both repository workspaces and all on-disk Lore data.
  The server never copies a running Lore store or stops itself. An external,
  offline runner is required. Both configured storage roots must exist,
  be distinct and be on local storage managed by this instance.
- **Full mode** writes a standalone, unencrypted, permission-restricted
  compressed tar archive, then runs the archive verifier. Gzip (`.tar.gz`)
  and the Balanced preset are the defaults. XZ (`.tar.xz`) can reduce
  archive size but typically takes longer and needs more memory. The Fast,
  Balanced and Maximum presets apply to the selected format. Verify and
  restore automatically detect both formats, so older gzip archives still
  work after switching. Encrypt full archives off-host or use incremental
  mode when at-rest encryption is required.
- **Incremental mode** writes a new independently restorable encrypted restic
  snapshot. Unchanged content is reused from previous snapshots; these are
  not delta tarballs. SourceLab verifies the new snapshot by fully reading it
  back through restic. Verification still reads the entire snapshot, so plan
  for the I/O. SourceLab never prunes incremental snapshots.
- **Full archive retention** is optional. Set `full_keep` (or
  `SOURCELAB_BACKUPS_FULL_KEEP`) to keep the newest N verified scheduled
  archives per destination and scope. Rotation runs only after the next full
  archive is verified and safely published, never when saving settings or
  after a failed backup. It only manages archives recorded by this instance
  since it began tracking full archives; earlier archives, manual archives,
  and restic snapshots are left alone. Preserve the backup status file so
  the instance retains its inventory across restarts.
- **Destination** is a mounted local directory or a filesystem mounted by the
  operator, not a URI/ad hoc network credential. `storage_root` is configured
  at deployment, and administrators select an existing relative directory
  beneath it. Symlinks and storage overlap are rejected. Use a dedicated
  directory owned by the SourceLab service user with mode `0700`. Keeping it
  on a separate storage system helps against losing the SourceLab disk.
- **Schedule** is UTC. Choose daily, weekly on a selected weekday, or monthly
  on a selected day (shorter months use the last day). SourceLab makes at most
  one attempt per scheduled date after the configured time.
  An instance starting later on the same UTC day can catch up. It does not
  queue every missed day or retry indefinitely. Status shows the most recent
  attempt and last verified success; a failed run does not erase a previous
  verified recovery point. For full archives, the status page also checks
  whether the last verified copy is still at the configured destination and
  matches its recorded size and modification time. This does not re-read the
  archive, run a restore, or inspect restic snapshots. Run `sourcelab verify`
  before relying on a moved or changed archive. The panel also reports
  whether a runner holds the scheduling lock for an unfinished attempt. An attempt without a runner or a recorded outcome is
  not a verified backup. A held lock does not prove progress, and an unknown
  lock state is not treated as a failure. Check the runner logs before
  relying on an unfinished attempt. If a status check times out, use **Refresh status**
  to read it again. This does not start a backup or mean that a backup failed.

The configuration file, its state/lock siblings, and the mounted destination
must persist across container runs. Ensure the same service and one-off
containers use the same image, mounts and environment. An example Compose
overlay for a host backup mount:

```yaml
services:
  sourcelab:
    volumes:
      - /Services/sourcelab-backups:/backups
```

Create the host directory with the correct owner and access mode before
mounting it. Verify disk space and keep a separately protected copy of
`/data/sourcelab.toml`, the signing key, operator-managed secrets and
deployment files. Backup archives and restored database dumps are sensitive.

### Independent database backups

SourceLab also takes an online, database-only backup independently of the
additional schedule above. It is enabled by default and runs at **02:00 UTC
every day**, or when SourceLab next starts on that UTC date. Repository and
Lore storage are not included, and this schedule never stops SourceLab.

Use **Server settings → Database backups** to change its frequency, time,
archive format, compression preset, destination or retention. This schedule
keeps seven tracked verified archives by default, separately from the other
schedule. By default the files go in a private `database-backups` directory
next to the TOML file; for the standard container that is
`/data/database-backups`. Use separately mounted storage for off-host
recovery. The database backup has a separate status and a distinct archive
name prefix. An existing additional database-only schedule is not disabled
or changed on upgrade; disable it yourself if it is no longer needed.

SQLite backups work without additional executables. For PostgreSQL and
MySQL/MariaDB, install the matching dump client in the **serving runtime**,
including derived container images, so SourceLab can find it on `PATH`.
The stock container does not include those tools. SourceLab reports missing
tools as backup failures, without blocking the running instance.

### Host runner for full data scope

Copy `scripts/scheduled-backup-compose.sh` to the deployment’s administrator
directory. Run it on the Docker host **from the Compose project directory**,
not inside the container. It checks whether a configured full-scope backup
is due; only then does it gracefully stop the app, check the stopped state,
run the backup, and restart an initially running service even on failure or
a normal interrupt. Do not give the app the Docker socket. A single instance
must own the stores; do not use this runner with multiple applications or
independently running Lore daemons sharing them.

For example, use a host timer or a cron entry every five minutes (adjust the
paths, and ensure the host service account can run Compose):

```cron
*/5 * * * * cd /Services/sourcelab && ./admin/scheduled-backup-compose.sh >>./admin/scheduled-backup.log 2>&1
```

You can also run the following with the same configuration and volumes when
the SourceLab and Lore processes have been stopped cleanly:

```sh
sourcelab scheduled-backup due
sourcelab scheduled-backup run --offline
```

The CLI's advisory service lock refuses a concurrent SourceLab process
using the same configuration path. A hardware outage, host crash or
`SIGKILL` can interrupt any shell trap; use normal service monitoring and
restart the service manually if that happens during its maintenance window.

### Incremental mode prerequisites and restoration

Install restic on `PATH` (tested with stock restic 0.20.0) in the environment
running the backup command. The stock SourceLab image does not install
restic; use a derived image or a compatible native installation. For
non-SQLite databases the usual dump tools are still required. Provision a
strong password as a file readable only by the operator/service user and
mount it read-only outside archived storage roots. Do not enter its value
in a browser or pass it in shell arguments. Keep a separate protected copy;
without the file’s password the encrypted backup cannot be recovered.

Initialize the selected directory **once** using the mounted password file:

```sh
export RESTIC_PASSWORD_FILE=/run/secrets/sourcelab-backup-password
restic --repo /backups init
```

For either incremental scope, use `restic snapshots` and restore a specific
ID into a separate private scratch directory. The snapshot is complete
even though data at rest is deduplicated:

```sh
restic --repo /backups snapshots --tag sourcelab
restic --repo /backups restore <snapshot-id> --target /safe/restore-scratch --verify
```

The restored tree contains paths from the source instance. Look for
`*.backup-status.json.restic-stage/manifest.json` and the database artifact in
that directory. The manifest lists the database backend and the source
repository/Lore directory locations when included. Use the restored database
snapshot (SQLite) or import the SQL dump with the matching native database
tool into clean destinations. For full data scope, also restore both trees to
the configured paths while SourceLab is offline. Restore configuration and
operator secrets separately and confirm startup and representative repos.
Do not point restic straight at live stores using its restore target.

#### Optional Backblaze B2 destination

To store these encrypted incremental snapshots off-site, create a **private** B2
bucket and an application key restricted to that bucket and, if used, its
repository prefix. Allow listing and reading objects, creating objects and
removing restic lock objects. Use the exact S3 endpoint shown for your bucket.
See the [Backblaze restic guide](https://help.backblaze.com/hc/en-us/articles/4403944998811-Quickstart-Guide-for-Restic-and-Backblaze-B2-Cloud-Storage).
Create a protected JSON file with the keys `key_id` and `application_key`.
Mount it read-only, mode `0400` or `0600`, readable by the SourceLab service
identity. Keep both this file and the restic password outside archived directories.

```toml
[backups]
enabled = true
scope = "database" # or "full", which still requires the offline runner
mode = "incremental"
restic_password_file = "/run/secrets/sourcelab-backup-password"
restic_b2_repository = "s3:https://s3.us-west-002.backblazeb2.com/my-private-bucket/sourcelab"
restic_b2_key_file = "/run/secrets/sourcelab-b2-key.json"
```

Initialize the exact repository **once** on an administrative machine using
restic and the same password. Supply the bucket credentials to that restic
process as `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` using your secret
manager. For example, after injecting those environment variables:

```sh
export RESTIC_PASSWORD_FILE=/run/secrets/sourcelab-backup-password
export RESTIC_REPOSITORY=s3:https://s3.us-west-002.backblazeb2.com/my-private-bucket/sourcelab
restic -o s3.region=us-west-002 -o s3.bucket-lookup=path init
```

Run the `snapshots` and `restore` commands above with the same endpoint,
credentials, password and `-o` options instead of `--repo /backups`. The backup
schedule needs no local backup mount in B2 mode, but still uses private local
database staging and its regular status file. The independent automatic
database backup remains local and unchanged. Setting this destination does not
copy or remove previous local archives. Full-archive retention does not apply
to B2 snapshots; schedule retention separately using restic and never configure
bucket rules to delete current objects belonging to the live repository. B2
version history can continue consuming storage after restic deletes an object;
review lifecycle rules for non-current object versions. Uploads and verification
downloads can incur charges. This configures a backup destination, not a live
Lore storage backend, and retains the existing incremental scope limitations.

For a database-only tar archive, use
`sourcelab restore <archive> --confirm --database-only` after stopping the
service. This explicit flag acknowledges that the archive cannot recover
repositories or reconstruct a complete instance; full archives omit the flag.


## Filesystem package storage

When the optional package store is enabled, full gzip and xz archives include
every live filesystem-backed package alongside the database, repository
workspace and Lore data. Package bytes and their SHA-256 values must match the
database snapshot or the backup fails. Unpublished uploads and orphaned objects
are not included. Package publication and cleanup may pause during the database
snapshot and package copy. Stop the service for a quiescent full host snapshot.

Full-scope incremental backups include the same live filesystem package
objects and paired database snapshot. Restic captures only those verified
objects, not staging, orphans, or upload leases. SourceLab checks the database
and every package digest again from the Restic snapshot before recording
success. A database-only incremental snapshot cannot be used for deployments
with filesystem package storage. The separate daily, database-only tar schedule
still runs and clearly marks external package references.

Recover a package-aware incremental snapshot into clean destinations with the
service stopped. First create a private extraction directory (mode 0700), restore
the exact snapshot ID with Restic's verification, then pass the **relative** path
to the v2 SourceLab manifest from that extraction to SourceLab:

```sh
mkdir -m 700 /safe/restore-scratch
restic --repo /backups restore <snapshot-id> --target /safe/restore-scratch --verify
sourcelab restore --restic-extracted --dry-run /safe/restore-scratch data/source.backup-status.json.restic-stage/manifest.json
sourcelab restore --restic-extracted --confirm /safe/restore-scratch data/source.backup-status.json.restic-stage/manifest.json
```

The manifest's location depends on your original instance path. Supply the
path shown inside the extracted tree, without a leading slash. Use your
restored instance configuration to identify the intended package, repository,
Lore and database destinations; those must be outside the extraction directory.
SourceLab verifies the paired database and package files again before copying
anything, then installs the package objects before making the referencing
database visible. It refuses missing/corrupt objects, differing database
backends, overwrite, or unpaired database-only restore. Keep the extracted
snapshot until the restored instance has been checked. Dry run does not write,
test destination capacity or prove that an external SQL server will accept a
dump. After a confirmed import starts, disk or filesystem errors can leave
published package objects and partially copied repository/Lore trees without
a new database. Retry with clean targets. PostgreSQL applies its dump in a
transaction; MySQL/MariaDB may leave partially imported SQL state, in which
case use a newly emptied destination as well.

SQLite snapshots are opened read-only to check that the captured references
exactly match the package manifest. For PostgreSQL/MySQL/MariaDB, SourceLab
captures live reference metadata under the same package write fence and checks
the exact dump byte count and digest, but does not parse the dump or compare
its embedded rows independently. Paired full/Restic and fresh standalone restore were also exercised on
PostgreSQL 17.12, Oracle MySQL Community 8.4.13, and MariaDB 11.8.9 with their own stock clients.
The procedure for previous v1 incremental backups is unchanged.

An independent database-only tar can be used after separately recovering the
original initialized private package volume. With SourceLab stopped, point
`packages.storage_root` at that volume and run
`sourcelab restore <archive> --confirm --database-only`. SourceLab verifies the
archive and takes the package operation lock. It checks every referenced
object for exact size and SHA-256 before running SQL or installing a database,
and holds the lock through the import and verification. It does not reconstruct
absent payloads. Missing or damaged files refuse the restore without changing
the destination database. `--dry-run` verifies the archive and existing volume
without initializing storage or writing to the target database; it does not
test the dump on an external engine.

For PostgreSQL/MySQL/MariaDB, create a dedicated empty database with matching
engine and tools. Use an account that owns or can fully inspect this database
and cannot change other databases or server-wide settings. SourceLab
disables Oracle MySQL GTID export for every new single-database backup, with or
without external package references, so importing it does not replay other databases’
replication history. Existing archives are unchanged. These backups are not full-server
replication backups. Do not connect any SourceLab service or other writers to it
until restore reports success. SourceLab refuses `--overwrite` for database-only
archives that contain external objects, checks that the destination has no
existing user tables/objects before importing, and compares the restored
database’s package inventory to the verified manifest before declaring success.
It does not parse or authenticate SQL dump contents: use only trusted SourceLab
backups. SHA-256 detects corruption and binds bytes to the supplied manifest; it
is not a signature for unsigned tar archives. An import failure or inventory
mismatch can leave state in the newly created dedicated database. Do not use it;
discard or recreate it before retrying. SourceLab does not replace, promote, or
change any existing database automatically.

Before restoring a filesystem package archive, stop SourceLab and configure a
dedicated private package store via `packages.storage_root` (or
`SOURCELAB_PACKAGE_STORAGE_ROOT`) on the destination. Restore installs verified,
immutable package objects before installing the referencing database. An
already present object with the correct digest is reused. If an object at the
destination is damaged, restore into an empty package store; restore never
overwrites an existing package object, even with `--overwrite`.


### S3 package storage

A full tar archive includes each live S3-backed package and its verified
database reference, mixed with any existing database and filesystem
packages. A version-4 package inventory identifies which immutable object
goes to S3; older SourceLab versions cannot read that archive format. The
manifest does not include endpoint URLs, bucket names, prefixes, or
credentials. Save your deployment settings and secrets separately. Resetting
or restoring a package archive never changes credentials or migrates
packages from one backend to another.

For a full recovery, stop the instance, configure the dedicated local
package staging volume and a private destination bucket/prefix, then use
the usual confirmed restore command. Existing byte-identical objects may
be reused; a conflict or unreadable object stops restore. Use a dedicated,
empty PostgreSQL/MySQL/MariaDB database when the archive contains S3
references, and don't use it if import or inventory validation fails.
If a full restore is interrupted, objects made durable before the database
install are reusable by a retry. If you abandon an interrupted restore to
a newly dedicated prefix, clean that abandoned prefix separately; SourceLab
cannot prove it owns restore remnants from another target database.

For an independent database-only archive, the payloads must already exist
in the separately recovered S3 destination (and filesystem package volume,
if applicable). `restore <archive> --database-only --confirm` verifies
every external object's exact bytes before publishing the SQL database.
The ordinary archive verification command checks the archive itself; it
does not contact the bucket. Retain bucket versions or retain self-contained
full archives for recovery past the package deletion grace period.
S3 packages are not part of the local Restic incremental workflow; configure
full tar backups instead. Existing database and filesystem-only incremental
arrangements still work without S3.

### Disposable MySQL and MariaDB recovery verification

On a Linux host with a local Docker Engine, the Go version in `go.mod`, and the
checksum-verified `lore` and `loreserver` executables for `config/lore.version`:

```sh
export SOURCELAB_TEST_LORE=/absolute/path/to/lore
export SOURCELAB_TEST_LORESERVER=/absolute/path/to/loreserver
scripts/test-source-mysql-recovery.sh mysql
scripts/test-source-mysql-recovery.sh mariadb
```

The launcher pulls the official database image, records its immutable image ID
and uses it for both servers and dump/restore client binaries. It creates
two fresh databases on separate loopback ports and removes only its own
containers and volumes on exit. It does not accept an existing deployment,
archive, database, data directory, or remote Docker context.

A passing engine run means the restored server accepted the original native
credential, returned the expected historical and latest file bytes, accepted a
new native push, and still denied the unrelated user. The elapsed interval is
for this local fixture, not a production recovery-time objective. The test does
not qualify cross-engine migration, a previous software release or remote
object storage.

Add `--with-packages` to either command to also qualify filesystem-backed
packages for that database. Install `restic` on `PATH`. The same two disposable
servers host four additional empty, randomly named schemas. The test recovers
a 12 MiB package and a legacy inline SQL BLOB via a full archive, a paired
local restic snapshot, and a database-only restore paired with the original
package volume. Checks include refusing a missing package and preserving an
unrelated table on a nonempty target. An unreferenced object must not appear
in a recovered full snapshot. The standalone restore does not delete objects
from the existing volume.

This package drill uses a seeded same-schema dataset, not a booted historical
SourceLab release or a remote object store. It complements, rather than
replaces, the fresh application and native Lore restart above.

The separate `--historical` mode starts SourceLab
`b38ebd532b9ed9b51061656c4fa67f5f7bc4805a` with its official Lore 0.15
pair, then verifies the unchanged offline backup on a new current SourceLab
and Lore site. It stays inside the baseline’s documented MySQL 8.4 or MariaDB
11.8 series, **not** a database-major upgrade. Set
`SOURCELAB_DRILL_BASELINE_LORE` and `SOURCELAB_DRILL_BASELINE_LORESERVER` in
addition to the current binaries above; see `scripts/test-source-restore-drill.sh
--stage-lore` for the checksum-verified pairs. The historical MySQL fixture
uses GTIDs OFF on its source, ON on its independent destination. It does not
qualify recovering a baseline GTID-enabled installation that could not create
a schema-scoped dump. The current-version GTID-ON → ON regression remains
mandatory, with no global privilege grants. Neither run touches production.
