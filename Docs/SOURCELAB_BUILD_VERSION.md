# SourceLab build identity

The server reports its build version and full source revision in
`/health` and `/ready`. The instance statistics and diagnostics report the
same build version. The container labels `org.opencontainers.image.version`
and `org.opencontainers.image.revision` match the running server.

## Published image channels

- `:latest` moves only when a final `vMAJOR.MINOR.PATCH` tag publishes
  successfully. Between adopting this policy and publishing the first
  stable version, it stays on the existing image; that image may still
  be a development build.
- `:dev` follows the `Dev` branch. Other branches do not update either
  channel, and new builds do not update the former capitalised `:Dev` alias.
- Prereleases, such as `v0.1.0-alpha.1` or `v0.1.0-rc.1`, publish
  exact version tags, with and without the leading `v`, but no rolling alias. Final
  releases also publish both spellings. All published builds receive
  a `sha-<short revision>` tag; use the registry digest for an immutable pin.

The tagged build reports its exact version without the leading `v`.
Dev builds report `0.1.0-dev`; use their source revision to tell them
apart. The published image index supports Linux AMD64 and ARM64.

Local container builds can pass `SOURCELAB_BUILD_VERSION` and
`SOURCELAB_BUILD_REVISION` as Docker build arguments. Without build metadata,
the default version is `0.1.0-dev` and the revision is `unknown`. Neither
value can be changed with a runtime configuration override.
