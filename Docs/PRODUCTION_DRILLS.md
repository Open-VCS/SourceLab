# SourceLab production-readiness drills

Use disposable instances to validate recovery and upgrades before trusting a
backup policy. Archive verification proves that the archive matches its
manifest. It does not prove that the recovered server can serve a repository
or that the archive was taken at a consistent point across stores.

## Repeatable SQLite upgrade and restore drill

From a full SourceLab Git checkout with both commits present and the Go version
listed in `go.mod`, run:

```sh
SOURCELAB_TEST_LORE=/absolute/path/to/lore \
SOURCELAB_TEST_LORESERVER=/absolute/path/to/loreserver \
bash scripts/test-source-restore-drill.sh
```

Use the official, unmodified binaries at the version pinned by
`config/lore.version`. This drill builds the earlier SourceLab from
[commit 1d01915](https://github.com/Open-VCS/SourceLab/commit/1d01915e8c9bbb2ca0025ff68d59cffc0dabf615)
(the database CI matrix, before browser credentials were hashed at rest) and
builds the new binary from the current checkout. Use a clean checkout for a
reproducible comparison. An alternate `SOURCELAB_DRILL_BASELINE` must be an
older commit in that checkout's history using the same Lore version and the
pre-digest browser session schema. This is not an upgrade test across Lore
binary releases.

The test itself uses only loopback listeners, generated accounts, a private
fixture repository, and temporary SQLite files, native stores and credentials.
It accepts no live database URL, instance URL, backup path or credential.
Go may need to download build dependencies on the first run. In order it:

1. Starts the old binary and creates a user, organisation, project and private
   repository through SourceLab. Records two real native Lore revisions,
   legacy web session credentials and a native credential.
2. Gracefully stops SourceLab and its supervised native server, then backs up
   the SQLite database and both storage roots using the old binary.
3. Uses the current binary to verify and dry-run the archive without writing
   recovery data, then restores to a fresh directory. Preserves the signing
   key separately; full archives do not carry it.
4. Migrates and starts the recovered instance. Checks that the earlier browser
   cookie still identifies the same account with hashed credentials at rest,
   that a fresh password sign-in succeeds, and that the restored organisation,
   project and private repository metadata and web access checks work.
5. Uses the existing native credential and stock Lore against the recovered
   server. Checks actual bytes and the immutable revision of a historical
   clone, separately verifies the newer restored branch tip, and checks that a
   nonmember cannot read the private repository over native Lore.

The test fails on an unexpected result; the final line includes the verified
pin, head, and SHA-256 of the recovered file. These are disposable fixture
values, not production data. This drill does not test PostgreSQL, MySQL,
MariaDB, Restic, external package stores, multi-node recovery, or in-place
binary rollback. Rehearse those paths separately using the same data and
configuration shape as the intended deployment.

For a deployment rehearsal, use a clean target and keep your original
database and volume copies untouched. Preserve the deployment's TOML,
certificate trust and mounted secrets independently of its application data
backup. Verify a recent protected repository, user sign-in and private-access
denial, and a previously issued native credential if you are preserving
signing keys and the same service identity. Record the source and recovery
versions, test results, elapsed downtime and any manual steps. See
[Backup and restore](BACKUP_RESTORE.md) for supported commands and the data
included for each backup mode.

## Why this drill takes an offline archive

[Stock Lore v0.15.0 server configuration](https://github.com/EpicGames/lore/blob/v0.15.0/docs/reference/lore-server-config.md#store-settings)
documents separate mutable and immutable local stores with background disk
flushes. We found no documented, supported `loreserver` or stock CLI
checkpoint that atomically fences both stores and the independent SourceLab
SQL database. Reading an immutable revision through the Lore CLI is useful
for verifying a recovered individual pin, but is not an instance backup.

A live SQLite database backup is supported, but it does not make a concurrent
copy of repository files a consistent full-instance backup. Do not claim a
point-in-time full backup by pausing a process, sleeping for a flush
interval, or combining independent volume snapshots. For this managed local
deployment, gracefully stop SourceLab and its supervised Lore server before
taking the backup, then test recovery with the stock client.
