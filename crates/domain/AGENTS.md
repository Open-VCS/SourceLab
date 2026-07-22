# Domain crate guide

## Boundary

`crates/domain` owns SourceLab's framework-neutral vocabulary and contracts.
Keep this crate usable without a database, HTTP server, or Lore runtime.
It may define data shapes, invariants, errors, and async service interfaces;
it must not implement infrastructure concerns.

The domain boundary explicitly has no dependencies on:

- SeaORM or any persistence implementation;
- Actix Web or HTTP transport types;
- database connections, repositories, migrations, or storage clients;
- Lore implementation crates or Lore transport/runtime code.

Adapters elsewhere may implement the contracts exported here. Do not pull
those implementations back into this crate or make the domain depend on an
adapter that is currently unavailable.

## Ownership

- `id.rs` owns the branded entity identifiers (`UserId`, `RepositoryId`,
  `RepositoryStorageId`, and the other domain IDs). Use the specific wrapper
  for each entity rather than passing interchangeable UUIDs or strings.
  IDs generate UUIDs, support parsing/display, and expose the UUID through
  their typed API.
- `error.rs` owns `DomainError` and the domain `Result<T>` alias. Preserve its
  eight variants (`NotFound`, `InvalidOperation`, `PermissionDenied`,
  `DependencyUnavailable`, `Internal`, `InvalidCredentials`,
  `UserAlreadyExists`, and `AuthenticationRequired`) when adding behavior.
  Keep domain failures typed; do not leak database, Actix, or adapter errors.
- `access.rs`, `identity.rs`, `issues.rs`, `health.rs`, and `pagination.rs`
  own the corresponding domain models and value-level behavior. These types
  are the contract consumed by services and adapters.
- `services.rs` owns the `RepositoryService`, `IssueService`, and
  `CommentService` traits. They describe operations and domain inputs/outputs;
  implementations belong outside the domain crate.

## Lore contract

`lore.rs` owns the typed, storage-opaque Lore boundary: Lore IDs, repository
locations/handles, revision selectors, tree/file/change DTOs,
`LoreIntegrationError`, `RepositoryPath`, and `LoreRepositoryService`.
`LoreRepositoryService` is an interface only; it does not make Lore available
and must not contain Lore engine calls or persistence logic.

`RepositoryPath::parse` is the verified path invariant: it rejects empty,
absolute, backslash-containing, empty-component, `.` and `..` paths, while
retaining valid relative paths unchanged. Use it before accepting a path at
the Lore boundary; do not derive physical filesystem paths from user input.

## Tests and changes

Keep domain tests pure and deterministic. `tests/domain_contracts.rs` covers
role/permission policy, visibility and issue state behavior, branded ID
typing, and `RepositoryPath` acceptance/rejection. Add contract tests there
when a public domain invariant changes; do not require a database, Actix
server, network, or Lore implementation to run them.

When changing a public type or trait, update its domain-level consumers and
tests, but preserve the boundary: integration code must adapt to these
contracts rather than importing infrastructure types into the domain.
