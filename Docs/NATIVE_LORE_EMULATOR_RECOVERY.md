# Native Lore cold recovery rehearsal (emulators only)

Run **Offline restore drill** in GitHub Actions to exercise a new dedicated
four-table AWS-plugin deployment with the pinned, unmodified Lore CLI and server,
a temporary SourceLab/SQLite installation, RustFS and Amazon DynamoDB Local.
The test does not accept a bucket, cloud account, deployment path or database URL.

The test writes two distinct private revisions and acquires a native lock. With
SourceLab, Lore and both storage services stopped, it archives the emulator
volumes and copies the fixture forge state and separately provisioned credentials
into a new instance root. Only the newly extracted volumes are mounted at
restart. The logical endpoints, bucket name, four table names and original
target marker stay unchanged. S3 object metadata, DynamoDB records, lock
indexes, historical and current bytes, authorization and a subsequent push
are checked; the sealed source volumes and archive must stay unchanged.

This is not managed AWS backup/PITR, a production restore utility, destructive
recovery, an RTO/RPO measurement or a local-to-AWS migration. Legacy metadata
and optional causal-lock tables, real cloud credentials, provider policy,
versioned object/PITR ordering and recovery from an active incident are outside
this fixture. It does not change which backups the server allows. Never remove
the native target marker or point a running deployment at an empty store.
