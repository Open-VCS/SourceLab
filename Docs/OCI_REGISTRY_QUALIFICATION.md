# Container Registry upstream qualification

SourceLab can authorize a separately deployed OCI registry, as described in
[OCI registry configuration](OCI_REGISTRY.md). The test exercises SourceLab's
token exchange and live repository grant checks against an upstream
Distribution engine.

## Engine and boundary

[CNCF Distribution](https://github.com/distribution/distribution) already
implements the [OCI Distribution protocol](https://github.com/opencontainers/distribution-spec)
and supports filesystem and S3 backends. Its
[delegated Bearer authentication](https://distribution.github.io/distribution/spec/auth/token/)
allows SourceLab to own account, repository and job authorisation while
Distribution handles manifests, blobs and uploads. Keep the registry's
private listener off the public network. The configurable public registry
origin and SourceLab's credential issuer are independent; never derive
either from an untrusted forwarded header.

The token exchange accepts image names of the form
`r/<repository UUID>/<image path>`. The UUID is the immutable SourceLab
repository identity; it does not depend on the Team, owner or slug. A
replacement with the same slug has a different storage namespace. Requests
are limited to the intersection of the requested pull/push actions, a
verified credential's ceiling, and the repository's current grants.
Verified public repositories grant pull; archived repositories do not
grant push. Invalid authenticated requests do not fall back to anonymous
access. The issuer never grants catalog or delete access and never issues
refresh tokens.

Grants are evaluated at exchange. Expired or revoked persisted credentials
cannot obtain a new bearer. A bearer already issued has a two-minute expiry
claim; stock Distribution [allows clock skew](https://github.com/distribution/distribution/blob/v3.1.4/registry/auth/token/token.go)
when checking it. A role change or credential revocation does not immediately
invalidate it. If an operation needs current governance or a tag rule, enforce
it at ingress before handing it to Distribution: a repository-wide push grant
alone cannot enforce a live policy. The exchange requires a dedicated signing certificate and a
registry-only credential verifier. A Lore token or web session must not be
used as a registry credential. The existing package API and its recovery
procedures do not represent Registry storage or recovery.

## Reproduce

On Linux amd64 or arm64, with the Go version in go.mod:

```sh
bash scripts/test-oci-distribution.sh
```

The script verifies the pinned official Distribution archive and runs the
unmodified binary on a local loopback listener with disposable filesystem
storage. It exchanges persisted, appropriately scoped credentials over HTTPS
against a migrated SQLite fixture, connects to Distribution through an HTTPS
reverse proxy, checks the public upload URL, and performs an authorised upload
and immutable manifest read by digest, including an OCI index with amd64 and
arm64 manifests. It restarts Distribution on the same storage and verifies the
stored blob bytes and authorization again. It rejects absent or wrong-audience credentials,
cross-namespace blob or manifest reads, cross-namespace mounts without
source read permission, read-only writes and global catalog access.

For the TLS S3 and offline recovery version, run as a non-root user
with the checksum-verified official RustFS 1.0.7 binary:

```sh
SOURCELAB_TEST_RUSTFS=/absolute/path/to/rustfs bash scripts/test-oci-distribution-s3.sh
```

The drill creates a local bucket, tests the same upload and read paths over
TLS, stops the registry, copies the complete object prefix to a fresh prefix,
and verifies exact image bytes, index digest and tenant isolation after restore.
It does not contact an external object provider.

A separate hosted CI job checks Docker and rootless Podman on filesystem
storage. Neither fixture assesses your DNS or deployment TLS. Full upstream
conformance and online, cross-store backup consistency remain separate tests.
