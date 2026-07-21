# ADR-0003: Lore Integration Gate

## Status

Accepted (updated 2026-07-21)

## Context

SourceLab needs Lore as its repository engine. The full Lore source repository is available at `Lore_repo/` with 18 workspace crates including `lore-revision`, `lore-base`, `lore-storage`, and `lore-transport`. The `lore` crate builds as `staticlib`/`rlib`/`cdylib`. The `ThirdParty/lore/` binaries are pre-built convenience copies, not the only integration path. Verified: `cargo check -p lore --lib` succeeds (2026-07-21).

## Decision

Lore integration follows a gated progression:

1. **Stage 0 (complete)**: Source Lore repository available. `lore-revision` and dependency crates identified. `lore` crate builds. API surface mapped (316-line capability matrix at `.omo/evidence/task-5-sourcelab-initial-prototype.txt`).

2. **Stage 1 (next)**: Add `lore` and `lore-revision` crates as path dependencies in the SourceLab workspace. Verify the combined build.

3. **Stage 2**: Implement typed `LoreRepositoryService` adapter over the `lore` async Rust API, matching the trait defined in `Docs/LORE_INTEGRATION.md`.

4. **Stage 3**: Wire adapter into SourceLab HTTP handlers and readiness checks. Add integration tests with real Lore repositories.

A managed `loreserver` child process is permitted only as a temporary migration step. It is not the target architecture and must not require a separate `lore-server` container.

## Rules

- SourceLab must never edit Lore repository internals directly
- All repository operations pass through the typed Lore integration boundary
- Lore identifiers remain opaque to SourceLab unless Lore explicitly defines their structure
- SourceLab does not parse repository files or duplicate Lore algorithms
- The integration must expose typed operations for: create, open, validate, delete, history, revision, tree, file, compare, integrity checks, and remote operations

## Consequences

### Positive
- Clear boundary prevents tight coupling
- Typed async Rust API ensures safe integration
- Source crates available means no extraction step needed
- All 18 Lore workspace crates build independently

### Negative
- Path dependency on Lore_repo adds build coupling
- Lore is pre-1.0; APIs may change between releases
- Integration tests require real Lore repositories

### Mitigations
- Lore version pinned in workspace Cargo.toml
- All non-Lore functionality works independently
- Frontend development can proceed with mock data
- Child process approach retained only as fallback for non-Rust integration paths

## References

- `Docs/LORE_INTEGRATION.md`
- `Docs/ARCHITECTURE.md` - "Lore integration"
