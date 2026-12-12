# Container Registry upstream qualification

SourceLab does not yet serve an OCI registry. This test qualifies the operation
boundary in an existing distribution engine before SourceLab makes it
available to users. No settings, routes or UI are enabled by this test.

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

SourceLab must grant access to an exact current repository identity, not
a guessed path or a wildcard. A name freed by a rename, transfer, or
deletion must not expose an older owner's stored blobs or grant old tokens
access to a new owner. Model that lifecycle and test it before making pushes
available. Bearer tokens must have a dedicated signing identity and short
expiry; do not reuse a Lore credential. If an operation needs current
governance or a tag rule, enforce it at ingress before handing it to
Distribution: a repository-wide push grant alone cannot enforce tag policy.
Do not expose an unfiltered catalog. The existing package API and its
recovery procedures do not represent Registry storage or recovery.

## Reproduce

On Linux amd64 or arm64, with the Go version in go.mod:

```sh
bash scripts/test-oci-distribution.sh
```

The script verifies the pinned official Distribution archive and runs the
unmodified binary on a local loopback listener with disposable filesystem
storage. The test signs short-lived fixture tokens, checks the Bearer realm
and public upload URL, and performs an authorised upload and immutable
manifest read by digest. It rejects absent or wrong-audience credentials,
cross-namespace blob or manifest reads, cross-namespace mounts without
source read permission, read-only writes and global catalog access.

This does not test a SourceLab-issued token, a real reverse proxy/TLS,
Docker or Podman, S3, OCI conformance, multi-arch pushes or restart recovery.
Those checks gate the corresponding user-visible implementation slices;
see the [roadmap](ROADMAP.md).
