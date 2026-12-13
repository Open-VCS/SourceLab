# Probe an S3-compatible backend for packages

A working S3 login does not guarantee the write and integrity semantics
SourceLab packages require. Before enabling a new provider for package
data, use a private test bucket or a dedicated test prefix. Configure the
package backend with an explicit HTTPS endpoint and scoped credentials.
Backblaze B2 uses a [regional S3-compatible endpoint and a B2 application
key](https://www.backblaze.com/docs/cloud-storage-s3-compatible-app-keys),
not an AWS account.

Run the command in a disposable copy of the deployment configuration so the
existing SourceLab service can keep using its current storage:

```sh
sourcelab probe-package-s3 --confirm-write
```

The command does not connect to the application database or migrate any
package data. It checks scoped listing, uploads known test bytes with
the same create-only and SHA-256 headers as a normal package upload,
reads back the bytes and metadata, checks a second write cannot replace
them, and verifies a wrong SHA-256 is explicitly rejected.

The confirmation flag is mandatory: the probe creates at most two
temporary object keys under the configured prefix's `_probe/<uuid>/`
namespace and attempts to clean up only those keys. Use a key that can
list the configured prefix and read, write, and delete its objects. The
probe deletes exact object versions when the provider returns a version
ID. A lost write response or provider versioning may still leave small
historical versions or delete markers. If cleanup cannot be verified,
the command reports the isolated probe ID; check only that probe prefix.
A lifecycle rule for the probe namespace can expire historical leftovers.
Do not apply unconditional expiry to the live package prefix.

On failure, do not bypass the required write checks. Continue using the
current storage until the provider has passed the probe and you have a
verified migration and recovery plan. This capability check neither
moves existing files nor validates repository, release, CI or backup
storage. The test suite exercises disposable S3 wire fixtures, not an
authenticated B2 bucket.
