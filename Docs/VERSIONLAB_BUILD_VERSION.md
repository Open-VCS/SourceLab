# VersionLab build identity

The server reports its build version and full source revision in
`/health` and `/ready`. The instance statistics and diagnostics report the
same build version. The container labels `org.opencontainers.image.version`
and `org.opencontainers.image.revision` match the running server.

## Published image channels

- `:latest` follows successful builds from the `stable` branch. Promote tested
  changes into `stable` when they are ready for that channel.
- `:dev` follows successful builds from the `main` branch. Other branches do
  not update either channel.
- Final and prerelease Git tags publish their exact version with and without
  the leading `v`. They do not move either branch alias. All published
  builds also get a `sha-<short revision>` tag; use the registry digest for an
  immutable pin.

A tagged build reports its exact version without the leading `v`. Untagged
branch builds report `0.1.0-dev` or `0.1.0-stable` plus their exact source
revision. The published image index supports Linux AMD64 and ARM64.

Local container builds can pass `VERSIONLAB_BUILD_VERSION` and
`VERSIONLAB_BUILD_REVISION` as Docker build arguments. Without build metadata,
the default version is `0.1.0-dev` and the revision is `unknown`. Neither
value can be changed with a runtime configuration override.
