# Container Registry upstream qualification

SourceLab does not yet expose an OCI registry. The test exercises SourceLab's
token exchange and live repository grant checks against an upstream
Distribution engine. No instance settings, public routes or UI are enabled.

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

The grant is evaluated at exchange. A released bearer is still valid for
up to two minutes, even if a user's role changes. If an operation needs
current governance or a tag rule, enforce it at ingress before handing it
to Distribution: a repository-wide push grant alone cannot enforce a live
policy. The exchange requires a dedicated signing certificate and a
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
storage. It exchanges test credentials against a migrated SQLite fixture,
checks the Bearer realm and public upload URL, and performs an authorised
upload and immutable manifest read by digest. It rejects absent or wrong-audience credentials,
cross-namespace blob or manifest reads, cross-namespace mounts without
source read permission, read-only writes and global catalog access.

This does not wire the exchange to a production credential store or test
a real reverse proxy/TLS, Docker or Podman, S3, OCI conformance, multi-arch
pushes or restart recovery. Those are separate checks before enabling a
user-facing registry.
