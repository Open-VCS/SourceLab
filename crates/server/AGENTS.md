## OVERVIEW
Actix Web HTTP layer and `sourcelab` binary entrypoint; owns CLI dispatch, request/response shaping, and API wiring.

## STRUCTURE
- `src/main.rs` — binary entrypoint; CLI dispatch for `serve`, `migrate`, `healthcheck`
- `src/config.rs` — server config from env
- `src/routes.rs` — app/router assembly
- `src/handlers.rs` — HTTP handlers, DTO mapping, OpenAPI wiring
- `src/error.rs` — HTTP error translation
- `tests/integration.rs` — actix_web test coverage

## WHERE TO LOOK
- Add/alter CLI command: `src/main.rs`
- Add route: `src/routes.rs` + `src/handlers.rs`
- Add endpoint logic: `src/handlers.rs`
- Add request/response schema: `src/handlers.rs` and `src/openapi.rs` if present
- Change app state: `src/state.rs` / `src/app_state.rs` if present
- Change config env: `src/config.rs`
- Change HTTP error mapping: `src/error.rs`
- Fix integration coverage: `tests/integration.rs`

## CONVENTIONS
- `AppState` holds `Arc<Database>` + `ServerConfig`; pass by clone, not global state
- Keep handlers thin; push domain work downward, keep HTTP glue here
- `AppError` is the HTTP boundary; map `DomainError` to status + body here only
- OpenAPI via `utoipa`; keep docs aligned with handler signatures and responses
- Swagger UI must stay reachable through the server wiring
- Config keys from env only: `SOURCELAB_API_BIND`, `PUBLIC_URL`, `STATIC_ASSETS_PATH`
- Tests use `actix_web::test`; prefer end-to-end handler assertions over mocks

## ANTI-PATTERNS
- Do not expose SeaORM types in handlers or responses
- Do not embed persistence logic in route registration or handlers
- Do not bypass `AppError` with ad hoc HTTP status handling
- Do not hardcode bind URLs, public URLs, or static asset paths
- Do not let OpenAPI drift from actual handler output
- Do not add business rules in integration tests; test HTTP contract only
