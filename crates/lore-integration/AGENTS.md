# Lore Integration Guide

## Status

This crate is a **disabled, first-party integration adapter**. It is currently
commented out of the Cargo workspace because its Lore dependencies are blocked.
Do not describe or wire it as production-enabled until those dependencies are
available and the workspace configuration is intentionally restored.

The adapter is substantial (about 670 lines) and has unit/integration tests,
but the existence of tests does not make this crate an active runtime path.
Keep changes here isolated from the active server and database crates.

## Boundary

`LoreAdapter` implements the domain-layer `LoreRepositoryService` trait. The
public boundary accepts and returns SourceLab domain types such as repository
handles, revisions, tree listings, file content, and change sets. Lore types
must remain inside this crate; do not expose Lore models, callbacks, status
codes, or handles through domain traits, HTTP handlers, or DTOs.

Repository paths and identifiers must be validated at this boundary. Never
derive physical paths from user-controlled names; preserve the domain's
generated-identifier and storage-location rules.

## Adapter responsibilities

- Keep Lore calls behind `LoreAdapter` and its domain trait implementation.
- Use `LoreAdapterConfig` for operation, creation, and integrity-verification
  timeouts rather than adding unbounded calls.
- Apply the version readiness gate during construction and retain the linked
  version information for diagnostics and compatibility checks.
- Collect callback output through `EventCollector`; translate events into
  domain results rather than returning vendor event objects.
- Map Lore status/error codes through `LoreAdapterError`, then into
  `LoreIntegrationError` at the domain boundary. Preserve meaningful variant
  semantics instead of leaking raw integer codes.

## Timeouts and cancellation

Every asynchronous Lore operation must run through the adapter's timeout
wrapper, using the operation-specific duration. A timeout is an adapter error,
not a successful partial result. Today, timeout relies on `tokio::time::timeout`
dropping the operation future; explicit cancellation-token wiring and cleanup
guarantees are not implemented. Do not claim them until executable tests cover
them. Do not add blocking waits to request paths or make shutdown implicit in
`Drop`; shutdown is explicit because other threads may still use Lore.

## Vendor rule

**Do not edit vendor Lore internals.** Do not patch `Lore_repo`, vendor source,
generated Lore bindings, or third-party callbacks to make this adapter work.
Changes belong in this boundary, the SourceLab domain contract, or an explicit
dependency/workspace integration change. If a vendor behavior is insufficient,
record the limitation and map it safely; never bypass the adapter boundary.

## Verification

When the dependency block is lifted, run the crate's tests plus workspace
format, clippy, and test checks. Until then, validate documentation and
boundary changes without claiming that the adapter builds or runs in the
active product.
