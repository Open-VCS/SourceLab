## OVERVIEW

The server crate owns the Actix Web HTTP boundary, shared application state,
authentication seam, filesystem storage boundary, and the `sourcelab` binary's
CLI dispatch. Keep transport concerns here; business and persistence details
belong in the service, domain, and database layers.

## STRUCTURE

- `src/main.rs` — binary entrypoint; dispatches `serve`, `migrate`, and
  `healthcheck`, builds `AppState`, serves OpenAPI/Swagger UI, and registers
  `routes::configure`.
- `src/routes.rs` — the single route registry; wires health, auth,
  organisation, membership, project, repository, issue, and comment endpoints.
- `src/handlers/` — eight handler modules: `auth`, `comment`, `health`, `issue`,
  `membership`, `organisation`, `project`, and `repository`.
- `src/services/` — six application-service modules: `comment`, `issue`,
  `membership`, `organisation`, `project`, and `repository`.
- `src/state.rs` — cloneable `AppState` containing `Arc<Database>` and
  `ServerConfig`, plus the request-authentication seam.
- `src/authentication.rs` — session-cookie, CSRF, and origin checks; adapts
  database repositories to `sourcelab_auth`'s `AuthService` traits.
- `src/storage.rs` — configured repository/attachment roots and the
  `StorageRoot` containment, allocation, and cleanup boundary.
- `src/error.rs` — `AppError`, the HTTP translation boundary for domain errors.
- `src/config.rs` — `ServerConfig` and its environment-backed defaults.
- `src/openapi.rs` — OpenAPI module support; the `utoipa` document declaration
  and endpoint/schema registration currently live in `main.rs`.
- `tests/integration.rs` — end-to-end Actix contract tests, including
  session-cookie auth, CSRF/origin enforcement, and permission checks.

## REQUEST FLOW

1. `main.rs` constructs shared state and calls `routes::configure`.
2. A handler parses the request, performs authorization through `AppState`,
   calls the relevant service, and maps the service result to a DTO/response.
3. A service owns application rules and calls database repositories; handlers
   must not contain persistence queries or business workflows.
4. Repository/database models are converted at the boundary. Never expose
   SeaORM `Model`, `ActiveModel`, or `Entity` types in handlers, DTOs, or HTTP
   responses.

## WHERE TO LOOK

- Add or change an endpoint: its module in `src/handlers/`, the matching
  `src/services/` module, and `src/routes.rs` when registration changes.
- Add or change request/response schemas: the handler DTO and the `utoipa`
  registrations in `main.rs`; keep paths, schemas, and responses aligned.
- Change protected-request behavior: `src/authentication.rs` and
  `src/state.rs`; do not introduce spoofable user headers.
- Change filesystem roots or path safety: `src/storage.rs`. Its ownership is
  containment: roots are configured here, paths are UUID-based, and traversal,
  absolute paths, and symlink escapes are rejected before allocation/use.
- Change server environment configuration: `src/config.rs` (`SOURCELAB_API_BIND`,
  `SOURCELAB_PUBLIC_URL`, `SOURCELAB_STATIC_ASSETS_PATH`). Storage uses
  `SOURCELAB_REPOSITORY_ROOT` and `SOURCELAB_ATTACHMENT_ROOT` in `storage.rs`.
- Change HTTP error mapping: `src/error.rs`; use `AppError` rather than local
  status construction.
- Extend coverage: `tests/integration.rs`; assert the HTTP contract through
  `actix_web::test` and real in-memory database state.

## CONVENTIONS

- Keep handlers thin: HTTP extraction, authorization, service invocation, and
  response shaping only.
- Pass cloned `AppState`/`Arc<Database>` through Actix application data; do not
  add global mutable state.
- `AppError` is the only HTTP error boundary; map `DomainError` to status and
  JSON body there.
- Keep Swagger UI and `/api-docs/openapi.json` reachable through `main.rs`.
- Do not let OpenAPI drift from actual handler signatures, schemas, or output.

## ANTI-PATTERNS

- Do not put persistence or business rules in route registration or handlers.
- Do not bypass `AppError` with ad hoc HTTP status handling.
- Do not weaken cookie, CSRF, origin, or storage-containment validation.
- Do not claim storage paths are safe merely because they are under a joined
  root; use `StorageRoot` validation and allocation APIs.
