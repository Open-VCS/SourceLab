# Repository packages

The repository's **Packages** page stores versioned files, such as a script bundle, a small build output or another artifact. It is not an OCI container registry or an npm or other package-manager registry.

Repository administrators can publish one file per package version. Versions are immutable and case-insensitive within a name. SourceLab computes SHA-256 from the uploaded bytes and verifies the digest on download. List entries only contain metadata. Files download as attachments, never as inline pages. Public repositories allow anonymous downloads; private repositories retain their normal repository access rules.

Each upload must be non-empty and no larger than 8 MiB. Each repository can keep up to 128 MiB and 256 downloadable versions, with a lifetime maximum of 4,096 version records. Administrators can remove a version to free space for a new one. Removal is permanent and the version cannot be reused. Archived repositories remain readable but cannot publish or remove files.

Package metadata and payloads are stored transactionally in the application's database, not in the repository working tree or native Lore store. Existing SourceLab database backups include the files; repository deletion removes both metadata and payloads. A stricter database packet limit, HTTP request limit or reverse-proxy upload limit can reduce the effective 8 MiB maximum. On MySQL or MariaDB, allow at least 32 MiB for server-side `max_allowed_packet` before restoring a backup containing maximum-size artifacts, because hexadecimal SQL dump literals are roughly twice the original size.
