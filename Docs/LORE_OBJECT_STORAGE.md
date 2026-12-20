# Lore repository storage on S3 and DynamoDB

SourceLab defaults to local filesystem storage. For a **new deployment**,
`[lore_storage]` can instead select the AWS storage plugin in the official
Lore 0.15.0 release binary. Lore writes immutable repository data to S3;
DynamoDB stores fragment state and associations, branch and repository
metadata, and native file locks. This is not the S3 configuration for the
container registry, package storage, or CI artifacts.
Review the active storage settings under **Administration → Storage backends →
Lore repository storage**. Edit provisioning settings in TOML or their
deployment overrides, not by changing the browser display.

## Provision durable storage first

1. Provision a private, dedicated bucket and four dedicated DynamoDB tables.
   Follow Epic's [release-pinned table schemas and indexes][tables] and review
   its [IAM example][iam] to grant the Lore process access only to those
   resources. SourceLab does not create cloud resources. Do not share the
   backing bucket or tables with another instance.
2. Provide credentials via Lore's AWS credential chain. Use a deployment role
   where possible; a mounted, restricted AWS credentials file is also
   supported by the pinned binary. Never add credentials to
   `sourcelab.toml`, endpoint URLs, or a repository.
3. Configure the backend before creating any repositories, then start or
   restart SourceLab with the same persistent mount you intend to retain:

   ```toml
   [lore_storage]
   backend = "aws"
   s3_bucket = "example-lore-fragments"
   s3_region = "eu-west-2"
   dynamodb_region = "eu-west-2"
   fragments_table = "example-lore-fragments"
   fragment_state_table = "example-lore-fragment-state"
   mutable_table = "example-lore-mutable"
   locks_table = "example-lore-locks"
   ```

   For a compatible S3 service on a custom HTTPS origin, also set
   `s3_endpoint` and, if required, `s3_force_path_style = true`. The endpoint
   must speak S3; it is not the SourceLab web or container registry URL.
   `dynamodb_endpoint` optionally selects a different DynamoDB-compatible
   origin. Its table API, transactions and secondary indexes must behave
   like DynamoDB. The pinned Lore binary uses a single AWS credential chain
   for both services. A standalone S3 provider and AWS DynamoDB with different
   access keys cannot be combined by this configuration. Use trusted HTTPS
   for both endpoints in production.
   Loopback HTTP is accepted for local tests only. Settings can also come
   from their `SOURCELAB_LORE_STORAGE_*` environment overrides.

4. Verify an authorized native push, a new clone after service restart, and
   file locking before handing the instance to users. A healthy web page alone
   is not a test of object storage or native repository permissions.

## Upgrades and recovery

Do not enable this on an existing local repository store. Changing storage
configuration is **not a migration**. SourceLab refuses AWS startup when the
configured local store contains data, and remembers the selected bucket,
regions, endpoints and tables under the persistent Lore data root. It also
refuses to start that directory in local mode. Do not bypass these checks
with a different empty data directory, substitute another AWS account, or
remove the target record. A supported history-preserving migration is not
provided.

Full SourceLab archives and the offline full schedule do not snapshot the
cloud resources and are blocked for this backend. Database-only schedules
and database-only restores are still available; they are not full recovery.
Plan and rehearse a coordinated restore of the SourceLab database, bucket,
all four tables, deployment configuration and authentication keys. Enable
bucket versioning and table point-in-time recovery, and take recoverable
copies before upgrades. Local disk usage does not measure the bucket or tables.

## Verification

`TestOfficialLoreAWSStoreRestart` runs the managed, unmodified Lore binary
against pre-provisioned loopback fixtures (never production), pushes a binary,
restarts the supervisor, and compares an independent clone byte-for-byte.
To run it, create the four tables from Epic's schema with the names in its
[example][example] and an empty `lore-fragments` bucket. Set
`SOURCELAB_TEST_LORE_AWS_S3` and `SOURCELAB_TEST_LORE_AWS_DYNAMODB` to the local
HTTP endpoints plus `SOURCELAB_TEST_LORE` and `SOURCELAB_TEST_LORESERVER` to the
release binaries. Configure fixture-only AWS credentials and run:

```sh
go test ./internal/loreserver -run '^TestOfficialLoreAWSStoreRestart$' -count=1 -v
```

[tables]: https://github.com/EpicGames/lore/blob/v0.15.0/contrib/aws/storage.tf
[iam]: https://github.com/EpicGames/lore/blob/v0.15.0/contrib/aws/iam.tf
[example]: https://github.com/EpicGames/lore/blob/v0.15.0/lore-server/examples/config-aws.toml
