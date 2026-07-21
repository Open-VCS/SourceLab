# ADR-0003: Lore Integration Gate

## Status

Accepted

## Context

SourceLab needs Lore as its repository engine. The `ThirdParty/lore/loreserver` is a stripped binary without reusable crates. Direct integration is blocked.

## Decision

Lore integration follows a gated progression:

1. **Stage 0 (current)**: Lore integration is blocked. The `LoreRepositoryService` trait is defined but not implemented. Diagnostics report `LoreStatus::Blocked` with a clear message.

2. **Stage 1**: Extract reusable Lore Rust crates from `loreserver` into shared library crates.

3. **Stage 2**: Link reusable Lore crates directly into SourceLab.

4. **Stage 3**: Add typed adapter over stable Lore library API.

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
- Typed API ensures safe integration
- Blocked status is explicit, not mocked

### Negative
- Cannot create or access real repositories until integration is complete
- Readiness checks show Lore as not ready

### Mitigations
- All non-Lore functionality works independently
- Frontend development can proceed with mock data

## References

- `Docs/LORE_INTEGRATION.md`
- `Docs/ARCHITECTURE.md` - "Lore integration"
