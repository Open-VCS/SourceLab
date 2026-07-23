# Lore Integration Guide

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

## Online mode

The adapter operates online against the managed loreserver. The `runner`
module provides `run_online` (no `--offline` flag) for commands that must
reach the server, and `run_offline` (with `--offline`) for local-only
operations like dump, verify, stage, commit, and file write.

Repository URLs follow the format `lore://127.0.0.1:<port>/sl-<storage-id>`
and workspace caches are generated under the trusted workspace root.

## Provisioning service

The `LoreProvisioningService` coordinates database state with remote Lore
operations. It implements idempotent provisioning: insert provisioning record,
remote create, parse real Lore ID from NDJSON, atomic conditional set Lore ID
+ Active state. On interruption/failure marks Failed truthfully; retry
reconciles by remote name and never duplicates.

## Timeouts and cancellation

Every asynchronous Lore operation must run through the adapter's timeout
wrapper, using the operation-specific duration. A timeout is an adapter error,
not a successful partial result. Do not add blocking waits to request paths or
make shutdown implicit in `Drop`; shutdown is explicit because other threads
may still use Lore.

## Vendor rule

**Do not edit vendor Lore internals.** Do not patch `Lore_repo`, vendor source,
generated Lore bindings, or third-party callbacks to make this adapter work.
Changes belong in this boundary, the SourceLab domain contract, or an explicit
dependency/workspace integration change. If a vendor behavior is insufficient,
record the limitation and map it safely; never bypass the adapter boundary.

## Verification

Run `cargo clippy -p sourcelab-lore-integration --all-targets --all-features -- -D warnings`
and `cargo test -p sourcelab-lore-integration --all-features` to validate
adapter and provisioning changes. Real-binary tests require the supplied
`lore` binary at `ThirdParty/lore/lore`.
