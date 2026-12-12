# Repository packages

The repository's **Packages** page stores versioned files, such as a script bundle, a build output, or another artifact. It is not an OCI container registry or an npm or other package-manager registry.

Repository administrators can publish one file per package version. Versions are immutable and case-insensitive within a name. VersionLab computes SHA-256 as it reads the uploaded bytes and verifies that digest before it sends a download or a byte range. The Packages page uses the browser's attachment download directly, not a JavaScript blob. Files download as attachments, never as inline pages. Public repositories allow anonymous downloads; private repositories retain their normal repository access rules. Archived repositories remain readable but cannot publish or remove files.

Each repository can have up to 256 downloadable versions and 4,096 published version records including removed versions. Administrators can remove a version to free quota; removal is permanent and the version cannot be reused.

## Default database storage

With packages.storage_root unset, VersionLab keeps both package metadata and bytes in the database. The default limit is 8 MiB per non-empty file and 128 MiB per repository. Existing database-only backups include these files. A stricter database packet, HTTP request, or reverse proxy limit can reduce the effective limit. On MySQL or MariaDB, allow at least 32 MiB for server-side max_allowed_packet before restoring a backup with maximum-size database packages; hexadecimal SQL dump literals are roughly twice the original size.

## Optional filesystem storage

Set the following in the instance TOML and restart. Where VersionLab runs in a container, mount a dedicated, persistent volume at the chosen path and give the VersionLab runtime user ownership and mode 0700. Use local Linux storage that supports hard links, file and directory fsync, and flock. This is one instance and its backup commands sharing the same database and filesystem. Multi-node or object-storage deployments are not supported by this backend.

```toml
[packages]
storage_root = "/data/packages"
max_file_bytes = 268435456
max_repository_bytes = 2147483648
transfer_timeout_seconds = 600
```

The default filesystem limits in this example are 256 MiB per non-empty upload, 2 GiB of active package bytes per repository (including legacy database packages), and 600 seconds. The filesystem max can be configured up to 1 GiB per file and 1 TiB per repository; choose a host volume quota, monitor free space, and configure the proxy to accept and stream the requested body size. Metadata fields, upload count, package versions, and SQL quota are still bounded. Pending uploads and recently removed or orphaned files can temporarily occupy disk outside the active-byte quota. The bounded reconciler revisits expired staging/objects after a grace period. Never edit the volume contents while VersionLab runs.

Only new uploads use the filesystem once enabled; already published SQL bytes stay readable without a conversion. VersionLab stages data privately, hashes it while streaming, and installs a durable object before publishing the version in the database. It rechecks authorization and quota when publication finishes. Downloads fail without sending the file if it is missing or its checksum is wrong. Use the same volume after restart, and do not unset the root, replace it with an empty directory, or downgrade to a release without filesystem storage while filesystem-backed rows remain.

## Optional S3-compatible storage

On Linux, set an existing private bucket and a dedicated, per-instance key
prefix. Keep the private local mount: VersionLab stages uploads there while
hashing, and verifies a complete download on private disk before serving any
of it, including byte ranges. Verified downloads use the existing VersionLab
URL and access checks. Neither an object URL nor the storage credentials are
sent to the browser. There is no public bucket, presigned download, or direct
browser-to-bucket upload. Do not grant anonymous access to the bucket.

```toml
[packages]
storage_root = "/data/packages"
s3_bucket = "private-versionlab-packages"
s3_prefix = "my-instance/packages"
s3_region = "us-east-1"
s3_endpoint = "https://objects.example.com"
s3_path_style = true
s3_access_key_file = "/run/secrets/package-s3-access"
s3_secret_key_file = "/run/secrets/package-s3-secret"
```

Leave the endpoint empty for AWS S3. For a compatible provider, configure the
exact HTTPS origin, signing region, and path-style flag it expects. VersionLab
uses the system trust store, rejects redirects, and does not use ambient AWS
profiles, default credentials, IMDS, or proxy environment variables. Use
prefix-scoped permissions for listing the configured prefix and for
`GetObject` (including HEAD), `PutObject` and `DeleteObject` on its keys.
The provider must support SigV4, create-only `If-None-Match: *` on PUT, and
explicit upload SHA-256 checksums. Enable bucket encryption/versioning and
set retention separately to match your recovery policy. A versioned bucket
may still retain deleted versions until its own lifecycle policy expires them.

You can also supply `VERSIONLAB_PACKAGE_S3_ACCESS_KEY`,
`VERSIONLAB_PACKAGE_S3_SECRET_KEY`, or their `_FILE` forms.
`VERSIONLAB_PACKAGE_S3_SESSION_TOKEN` (also `_FILE`) is optional for
temporary credentials; restart with fresh credentials before they expire.
Protect the config file and mounted secrets; don't store keys in source
control. Changes require a restart. VersionLab checks access to the configured
prefix and samples an existing object on startup. Missing configuration
with active S3-backed rows, an unreachable bucket, or a wrong prefix fails
startup rather than treating published packages as empty.

This changes **new uploads only**; database and filesystem versions remain
readable. The filesystem upload/quota ceilings also govern S3 uploads.
Budget local scratch for two uploads and four downloads per VersionLab
process, up to the configured file size each; backups use additional private
staging for one object at a time. No payload-sized heap buffer is needed.
A published S3 payload is assigned an immutable UUID key. For failed
publishes and explicit removals, a durable SQL receipt authorizes a bounded
cleanup attempt after one hour; cleanup will never delete an unknown key
merely because it is under the prefix. Use one instance and its backup
commands sharing the database and private lock volume. Do not reuse one
bucket prefix across live instances or point multiple independent databases
at the same prefix.

## Backup and restore

Use VersionLab's full archive backup or full-scope incremental Restic backup to protect the database and filesystem packages together. Save the instance configuration separately and set the restored instance's package storage root to its intended private volume. Database-only backups still contain legacy database bytes and package metadata, not external package bytes. VersionLab marks a database-only archive that references filesystem or S3 packages and refuses to restore it as though it contained the files. To recover external payloads use a full archive or paired incremental snapshot. A database-only tar can restore the database if the original or separately recovered package volume already contains every verified payload. For PostgreSQL/MySQL/MariaDB, restore into a dedicated empty database and only use it after VersionLab finishes verifying the imported package inventory.

Incremental backups are supported with full scope and include only committed package files, plus a verified database snapshot. Restore both from the same snapshot with the offline paired restore workflow in [Backup and restore](BACKUP_RESTORE.md#filesystem-package-storage). Database-only incremental mode does not include filesystem packages. Existing database-only deployments retain their original backup options.


With S3 enabled, use a **full tar archive** (`.tar.gz` or `.tar.xz`) to
include live package bytes from every backend. Full restore checks or
recreates the remote payloads in the destination bucket before installing
the database. It never overwrites a conflicting object; use a new empty
prefix if repair is needed. The independent database-only schedule still
runs and includes S3 object IDs, sizes, and checksums, not their bytes.
For a database-only recovery, recover the matching bucket/prefix independently
and verify it with VersionLab's restore command before the database is installed.
See [S3 package recovery](BACKUP_RESTORE.md#s3-package-storage).
Restic incremental backups of S3 packages are not supported; VersionLab
rejects this combination rather than claiming the objects were protected.
