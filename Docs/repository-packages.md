# Repository packages

The repository's **Packages** page stores versioned files, such as a script bundle, a build output, or another artifact. It is not an OCI container registry or an npm or other package-manager registry.

Repository administrators can publish one file per package version. Versions are immutable and case-insensitive within a name. SourceLab computes SHA-256 as it reads the uploaded bytes and verifies that digest before it sends a download or a byte range. The Packages page uses the browser's attachment download directly, not a JavaScript blob. Files download as attachments, never as inline pages. Public repositories allow anonymous downloads; private repositories retain their normal repository access rules. Archived repositories remain readable but cannot publish or remove files.

Each repository can have up to 256 downloadable versions and 4,096 published version records including removed versions. Administrators can remove a version to free quota; removal is permanent and the version cannot be reused.

## Default database storage

With packages.storage_root unset, SourceLab keeps both package metadata and bytes in the database. The default limit is 8 MiB per non-empty file and 128 MiB per repository. Existing database-only backups include these files. A stricter database packet, HTTP request, or reverse proxy limit can reduce the effective limit. On MySQL or MariaDB, allow at least 32 MiB for server-side max_allowed_packet before restoring a backup with maximum-size database packages; hexadecimal SQL dump literals are roughly twice the original size.

## Optional filesystem storage

Set the following in the instance TOML and restart. Where SourceLab runs in a container, mount a dedicated, persistent volume at the chosen path and give the SourceLab runtime user ownership and mode 0700. Use local Linux storage that supports hard links, file and directory fsync, and flock. This is one instance and its backup commands sharing the same database and filesystem. Multi-node or object-storage deployments are not supported by this backend.

```toml
[packages]
storage_root = "/data/packages"
max_file_bytes = 268435456
max_repository_bytes = 2147483648
transfer_timeout_seconds = 600
```

The default filesystem limits in this example are 256 MiB per non-empty upload, 2 GiB of active package bytes per repository (including legacy database packages), and 600 seconds. The filesystem max can be configured up to 1 GiB per file and 1 TiB per repository; choose a host volume quota, monitor free space, and configure the proxy to accept and stream the requested body size. Metadata fields, upload count, package versions, and SQL quota are still bounded. Pending uploads and recently removed or orphaned files can temporarily occupy disk outside the active-byte quota. The bounded reconciler revisits expired staging/objects after a grace period. Never edit the volume contents while SourceLab runs.

Only new uploads use the filesystem once enabled; already published SQL bytes stay readable without a conversion. SourceLab stages data privately, hashes it while streaming, and installs a durable object before publishing the version in the database. It rechecks authorization and quota when publication finishes. Downloads fail without sending the file if it is missing or its checksum is wrong. Use the same volume after restart, and do not unset the root, replace it with an empty directory, or downgrade to a release without filesystem storage while filesystem-backed rows remain.

## Backup and restore

Use SourceLab's full archive backup or full-scope incremental Restic backup to protect the database and filesystem packages together. Save the instance configuration separately and set the restored instance's package storage root to its intended private volume. Database-only backups still contain legacy database bytes and package metadata, not external package bytes. SourceLab marks a database-only archive that references filesystem packages and refuses to restore it as though it contained the files. To recover external payloads use a full archive or paired incremental snapshot. A database-only tar can restore the database if the original or separately recovered package volume already contains every verified payload. For PostgreSQL/MySQL/MariaDB, restore into a dedicated empty database and only use it after SourceLab finishes verifying the imported package inventory.

Incremental backups are supported with full scope and include only committed package files, plus a verified database snapshot. Restore both from the same snapshot with the offline paired restore workflow in [Backup and restore](BACKUP_RESTORE.md#filesystem-package-storage). Database-only incremental mode does not include filesystem packages. Existing database-only deployments retain their original backup options.
