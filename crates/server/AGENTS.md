## OVERVIEW

The server crate owns the Actix Web HTTP boundary, shared application state,
authentication seam, filesystem storage boundary, and the `sourcelab` binary's
CLI dispatch. Keep transport concerns here; business and persistence details
belong in the service, domain, and database layers. Read `src/lore/AGENTS.md`
before changing Lore supervision, and `../migration/AGENTS.md` before changing
migrations.

## STRUCTURE

- `src/main.rs` — binary entrypoint; dispatches `serve`, `migrate`, and
  `healthcheck`, builds `AppState`, serves OpenAPI/Swagger UI, and registers
  `routes::configure`.
- `src/routes.rs` — the single route registry for HTTP endpoints.
- `src/handlers/` — thin HTTP translation modules.
- `src/services/` — application rules and repository orchestration.
- `src/state.rs` — cloneable `AppState` and request-authentication seam.
- `src/authentication.rs` — session-cookie, CSRF, and origin checks.
- `src/storage.rs` — configured roots and `StorageRoot` containment boundary.
- `src/error.rs` — `AppError`, the HTTP translation boundary for domain errors.
- `src/config.rs` — `ServerConfig` and environment-backed defaults.
- `src/lore/` — typed configuration and supervised Lore child-process boundary;
  its local guide contains lifecycle and safety rules.
- `tests/integration.rs` — end-to-end Actix contract tests.

## REQUEST FLOW

1. `main.rs` constructs shared state and calls `routes::configure`.
2. A handler parses the request, authorizes through `AppState`, calls a service,
   and maps its result to a DTO/response.
3. A service owns application rules and calls database repositories; handlers
   must not contain persistence queries or business workflows.
4. Convert repository/database models at the boundary. Never expose SeaORM
   `Model`, `ActiveModel`, or `Entity` types in handlers or HTTP responses.

## WHERE TO LOOK

- Endpoint: its handler, matching service, and `src/routes.rs` if registration
  changes.
- Request/response schemas: handler DTOs and `utoipa` registrations in
  `main.rs`; keep paths, schemas, and responses aligned.
- Protected requests: `src/authentication.rs` and `src/state.rs`; never add
  spoofable user headers.
- Filesystem roots/path safety: `src/storage.rs`; paths are UUID-based and
  traversal, absolute paths, and symlink escapes are rejected before use.
- Configuration: `src/config.rs`; HTTP errors: `src/error.rs` and `AppError`.
- Coverage: `tests/integration.rs` with `actix_web::test` and real in-memory
  database state.

## LAYER BOUNDARIES

- `crates/lore-integration` is the current typed Lore boundary and a workspace
  dependency. Do not reach into `Lore_repo`; vendor source is read-only.
- `crates/migration` owns ordered schema changes and migration helpers; keep
  migration-specific rules in its nearest guide.

## CONVENTIONS

- Keep handlers thin: extraction, authorization, service invocation, and
  response shaping only.
- Pass cloned `AppState`/`Arc<Database>` through Actix application data; do not
  add global mutable state.
- `AppError` is the only HTTP error boundary. Keep Swagger UI and
  `/api-docs/openapi.json` reachable through `main.rs`.
- Do not weaken cookie, CSRF, origin, OpenAPI, or storage-containment
  validation.
