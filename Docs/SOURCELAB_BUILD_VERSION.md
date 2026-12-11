# SourceLab build identity

The server reports its build version and full source revision in
`/health` and `/ready`. The instance statistics and diagnostics report the
same build version. The container labels `org.opencontainers.image.version`
and `org.opencontainers.image.revision` match the running server.

For a tagged build, CI takes the version from the `v<version>` Git tag without
the leading `v` (for example, `0.1.0-alpha.1`). Dev builds report
`0.1.0-dev` plus their exact source revision and continue to publish
`latest`. Versioned tags do not move `latest`. The source revision identifies
a build even when multiple Dev images share the same version.

Local container builds can pass `SOURCELAB_BUILD_VERSION` and
`SOURCELAB_BUILD_REVISION` as Docker build arguments. Without build metadata,
the default version is `0.1.0-dev` and the revision is `unknown`. Neither
value can be changed with a runtime configuration override.
