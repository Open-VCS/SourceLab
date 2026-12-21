# SourceLab production-readiness drills

Use disposable instances to validate recovery and upgrades before trusting a
backup policy. Archive verification proves that the archive matches its
manifest. It does not prove that the recovered server can serve a repository
or that the archive was taken at a consistent point across stores.

## Repeatable SQLite upgrade and restore drill

Open **Actions → Offline restore drill → Run workflow** and select a SourceLab ref.
Changes to the drill, its workflow and its Lore pins also trigger it. Routine
pushes and unrelated pull requests do not. The job checks that the drill
actually passed (not skipped) and records the commits, native versions, file
digests and the fixture's shutdown-to-verified-reopening interval.

Install Git (including `git-http-backend`) and use a full Git checkout and the Go version in `go.mod`. On Linux AMD64:

```sh
stage="$(mktemp -d)/official-lore"
bash scripts/test-source-restore-drill.sh --stage-lore amd64 "$stage"
SOURCELAB_TEST_LORE="$stage/current/bin/lore" \
SOURCELAB_TEST_LORESERVER="$stage/current/bin/loreserver" \
SOURCELAB_DRILL_BASELINE_LORE="$stage/baseline/bin/lore" \
SOURCELAB_DRILL_BASELINE_LORESERVER="$stage/baseline/bin/loreserver" \
bash scripts/test-source-restore-drill.sh
```

Use `arm64` for Linux ARM64. The staging command checks both official binary
pairs against the archive digests for their respective SourceLab commits.
The default [historical commit b38ebd5](https://github.com/Open-VCS/SourceLab/commit/b38ebd532b9ed9b51061656c4fa67f5f7bc4805a)
uses Lore 0.15.0; the current checkout pins its own version (0.16.0 at this
writing). An alternate ancestor must support these fixture APIs and the
pre-digest browser session schema.

The test itself uses only loopback listeners, generated accounts, a private
fixture repository, and temporary SQLite files, native stores and credentials.
It accepts no live database URL, instance URL, backup path or credential.
Go may need to download build dependencies on the first run. In order it:

1. Starts the old binary and creates a user, Team, project and private
   repository through SourceLab. Records two real native Lore revisions,
   legacy web session credentials and a native credential. Creates an issue,
   a pull request pinned to two real branches, reciprocal Markdown references,
   an issue comment, and an immutable binary package using the historical APIs.
2. Gracefully stops SourceLab and its supervised native server, then backs up
   the SQLite database and both storage roots using the old binary.
3. Uses the current binary to verify and dry-run the archive without writing
   recovery data, then restores to a fresh directory. Preserves the signing
   key separately; full archives do not carry it.
4. Migrates and starts the recovered instance. Checks that the earlier browser
   cookie still identifies the same account with hashed credentials at rest,
   that a fresh password sign-in succeeds, and that the restored Team,
   project and private repository metadata and web access checks work. Reads
   the original issue/comment/PR IDs, branch names and exact PR revision pair;
   downloads package bytes, and checks each private read as a nonmember.
5. Uses the existing native credential and stock Lore against the recovered
   server. Checks actual bytes and the immutable revision of a historical
   clone, separately verifies the newer restored branch tip, and checks that a
   nonmember cannot read the private repository over native Lore. Pushes again
   and reclones all three revisions to verify bytes after the first write.
6. The historical release had no hosted CI attachments. On the upgraded
   installation the fixture queues a revision-pinned job, claims its lease and
   publishes a binary CI artifact through the worker protocol. It backs up
   again, restores to a third empty installation, and verifies the exact bytes
   and that anonymous download is denied. This tests artifact recovery, not
   execution of a workload by a real Runner. A Git push mirror is also created
   against a disposable loopback HTTPS `git-http-backend` with a small fixture
   implementing the LFS Batch endpoint. After recovery, the original mapping
   publishes a new Lore change to the same bare Git repo; the drill verifies
   the exact pointer, object digest, and received binary data. The target and
   its scratch workspace are never selected from a real deployment.
7. Stops the recovered instance and reopens the original untouched archive
   on the historical binaries in a fourth empty installation. Rechecks the
   original private application records and original native head and bytes.
   It does not attempt in-place downgrade of any migrated stores.

The number of acknowledged canaries recovered and the duration between
shutdown and verified reopening are measurements of this tiny, isolated
fixture. They are not production RPO/RTO guarantees.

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

## PostgreSQL and TLS S3 package-recovery drill

Run the following as a regular Linux user from a SourceLab checkout. Use the Go
version in `go.mod`, `python3`, `curl` with SigV4 support, OpenSSL, matching
PostgreSQL server and client tools (`initdb`, `postgres`, `pg_dump`, `psql` on
`PATH`), and the [RustFS 1.0.7 release](https://github.com/rustfs/rustfs/releases/tag/1.0.7).

```sh
SOURCELAB_TEST_RUSTFS=/absolute/path/to/rustfs \
bash scripts/test-source-s3-recovery.sh
```

The script starts a fresh PostgreSQL cluster and a RustFS server bound to
random loopback ports, creates three empty databases and two private test
buckets, and uses a generated TLS certificate trusted only by the drill. It
starts no SourceLab or Lore service, accepts no production credentials or
destinations, and removes the local services and their scratch volumes when
it exits. The Go tests exercise the actual backup/restore commands underneath
the SourceLab CLI and test the equivalent SQLite and PostgreSQL paths.

On each SQL backend the fixture:

1. Archives mixed SQL BLOBs, local filesystem packages and confirmed TLS S3
   objects; verifies the archive, backend and exact package inventory.
2. Rejects a full restore without S3 configuration, checks that dry run
   creates neither restored storage roots nor the remote object (nor a
   PostgreSQL schema), then restores and verifies the package bytes into a
   different dedicated store and bucket.
3. Tries a database-only restore with a missing remote object and confirms
   SQL remains uninstalled. It retries with the verified object store and
   checks the imported database references.

To rehearse the combined forge topology rather than just the package
backend, use the same command with the current checksum-verified official
Lore CLI and server binaries:

```sh
export SOURCELAB_TEST_LORE=/absolute/path/to/lore
export SOURCELAB_TEST_LORESERVER=/absolute/path/to/loreserver
SOURCELAB_TEST_RUSTFS=/absolute/path/to/rustfs bash scripts/test-source-s3-recovery.sh --with-lore
```

This also creates two fresh, isolated PostgreSQL databases, a new prefix in
each bucket, and distinct local Lore stores. SourceLab creates two revisions
in a private repository and accepts a package through its authenticated
upload API. After clean shutdown, its CLI backs up the source, verifies and
dry-runs the archive, and restores into the empty target. The signing key
is preserved separately. A fresh owner sign-in must retrieve the identical
package bytes, while a signed-out visitor cannot read the repository or the
package. A stock Lore client with the pre-backup token must recover the
exact historical and head revisions, push a new revision, and reclone it.
The original archive digest must remain unchanged. The script also runs the
package-only missing-object refusal above before starting the forge drill.

The combined drill is a **same-version** restore with PostgreSQL and TLS S3
**package storage only**; the native Lore store is local. It does not qualify
a PostgreSQL major-version migration, a public S3 provider, Lore on
S3/DynamoDB, independent point-in-time snapshots or production RPO/RTO. The
elapsed time and digests in the test log describe only this disposable data.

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

### Encrypted incremental backups over the B2 S3-compatible API

Run the isolated HTTPS drill with stock restic 0.20.0 and RustFS 1.0.7:

```sh
SOURCELAB_TEST_RESTIC=/absolute/path/to/restic \
SOURCELAB_TEST_RUSTFS=/absolute/path/to/rustfs \
  bash scripts/test-restic-b2.sh
```

It checks the exact configured B2 URI and SigV4 region before substituting a
disposable loopback endpoint for the restic process. It verifies creation,
read-back and restoration of a scheduled snapshot, compares SQLite and file
contents, and rejects a wrong signing key. No live B2 account is used.
