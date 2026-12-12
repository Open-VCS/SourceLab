# ADR-0003: Official Lore Integration Boundary

## Status

Accepted (updated 2026-12-05)

## Context

VersionLab needs Lore as its repository engine. Lore must remain unmodified. VersionLab must not link Lore libraries, extract Lore source, or maintain a fork. The official release provides a `loreserver` executable, a `lore` CLI, gRPC APIs, and native QUIC transport.

## Decision

VersionLab integrates with the official Lore release in this order:

1. **Supervise the official `loreserver`** as a child process owned by `internal/loreserver`. Render its server configuration, including `[server.auth]`, and start it after VersionLab's auth and key endpoints are available.
2. **Use official gRPC APIs** for repository and collaboration operations that they expose.
3. **Use the official `lore` CLI** through `internal/lore` only for operations without a suitable RPC.
4. **Pin an expected Lore version** and reject an incompatible version at startup.

A separately deployed Lore service and a separate `lore-server` container are not part of the architecture.

## Rules

- VersionLab must never edit Lore repository internals directly.
- All repository operations pass through official gRPC or CLI surfaces.
- Lore identifiers remain opaque to VersionLab unless Lore explicitly defines their structure.
- VersionLab does not parse repository files or duplicate Lore algorithms.
- VersionLab issues Lore tokens and publishes the signing keys Lore verifies; its database is the authority for grants.
- VersionLab-issued native tokens must omit the `resources` claim, because upstream v0.15.0 skips the permission callback when that claim is present.
- Repository rows are inserted only after native creation succeeds; a failed create leaves no VersionLab repository. A crash between the native create and the insert can leave an unreferenced native repository, reconciled by immutable ID. Deletion records a `deleting` state before calling Lore so it can be retried.

## Consequences

### Positive

- No fork, linked library, or extracted Lore source to maintain.
- VersionLab tracks the official release and its supported APIs.
- Clear ownership: Lore owns repository behaviour; VersionLab owns hosting and collaboration.
- Native clients use the official transport.

### Negative

- Native transport availability depends on the supervised child.
- The CLI fallback can be slower than a suitable RPC.
- Lore is pre-1.0; APIs may change between releases.
- Stock v0.15.0 cannot selectively disconnect an already-open QUIC session.

### Mitigations

- Pin `VERSIONLAB_LORE_EXPECTED_VERSION` and verify it at startup.
- Report the active Lore version in readiness and backups.
- Document the revocation limit for open QUIC sessions.
- Keep non-Lore functionality working independently of the child.

## References

- `Docs/LORE_INTEGRATION.md`.
- `Docs/ARCHITECTURE.md` — "Native access and revocation".
