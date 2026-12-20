# SourceLab project guide

SourceLab ships as one deployable application: a Go backend (`cmd/sourcelab`), a static SvelteKit frontend (`apps/web`), and the official, unmodified `loreserver` supervised as a child process. Use official Lore gRPC APIs where available; use the official `lore` CLI, only through `internal/lore`, for operations with no suitable RPC.

`AGENT_PROMPT.md` is a superseded Rust/Actix/SeaORM prototype brief. The codebase is Go, GORM and SvelteKit; ignore its stack instructions.

## Layout

- `cmd/sourcelab` — process lifecycle and HTTP wiring; commands: `serve` (default), `migrate`, `healthcheck`, `backup`, `restore`, `verify`, `scheduled-backup`, `probe-package-s3`, `config-example`.
- `cmd/sourcelabctl` — interactive `passwd` reset and `metadata` fetch; `cmd/sourcelab-mcp` — local stdio metadata tool.
- `internal/` — application APIs, authentication, `instanceconfig`, `store` (persistence), `loreserver` (child supervisor), `lore` (CLI adapter), workers and previews. SourceLab owns accounts, repository access and collaboration; Lore owns repository content and native transport.
- `apps/web` — SvelteKit 3 with Svelte 5 runes, built as static assets and served by the Go backend from the same origin. Read `apps/web/AGENTS.md` and `apps/web/src/lib/api/AGENTS.md` before frontend/API changes.
- `tools/unreal-metadata` — optional Rust WASM parser (Rust 1.91.1); `tools/tear` — pinned Tear/Bun model tests (see its README).

## Commands

Prerequisites: Go 1.27.5, Node 24, `just`, and the official Lore `lore` and `loreserver` binaries pinned by `config/lore.version` (resolved from `SOURCELAB_LORE_BIN` / `SOURCELAB_LORE_SERVER_BINARY` or `PATH`). Run `npm --prefix apps/web ci` once.

- `just dev` — builds `.data/bin/sourcelab`, migrates, and starts the API (default `http://127.0.0.1:8080`) plus Vite (`http://127.0.0.1:5173`). Loads `.env`; uses `.data/sourcelab.toml` unless `SOURCELAB_CONFIG_FILE` (alias `SOURCELAB_CONFIG`) is set.
- `just build` — builds `apps/web/build` and `.data/bin/sourcelab` + `.data/bin/sourcelabctl`.
- `just check` — `go build ./...` plus `npm --prefix apps/web run check`.
- `just lint` — `go vet ./...` plus `npm --prefix apps/web run lint` (Biome). Its formatter is disabled in that script; CI separately enforces `just fmt-check` (`gofmt -l cmd config internal`).
- `just fmt` / `just fmt-check` — format/check Go files in `cmd`, `config`, `internal`.
- `just test` — Go tests, Tear model tests (100 runs, seed 31415), Vitest and Playwright preview smoke with a summary. Needs Playwright Chromium (`cd apps/web && npx playwright install chromium`), Rust 1.91.1 with `wasm32-unknown-unknown` to build `apps/web/static/unreal-metadata.wasm` (512 KiB cap), and pinned Unreal fixtures (cached under `${XDG_CACHE_HOME:-$HOME/.cache}/sourcelab/unreal-test-fixtures`; set absolute `SOURCELAB_TEST_UNREAL_FIXTURES` to reuse a prepared cache).
- `just smoke` — isolated end-to-end smoke test with temp SQLite and dynamic ports (`/health`, `/ready`, UI).
- Focused runs: `go test ./internal/<pkg> -run '^TestName$'`; `npm --prefix apps/web run test -- tests/<file>.test.ts`; from `apps/web`, `npx playwright test ... --project=preview|api`.
- API e2e: `just build` first, then `node apps/web/scripts/run-api-e2e.mjs` starts the built server on port 18080 and runs Vitest API contract plus Playwright `api` tests.

## Testing Lore and databases

- `just test-lore` runs `scripts/test-go-lore.sh` against the pinned official Lore CLI (`SOURCELAB_TEST_LORE` or optional path) and runs `./internal/lore` and `./cmd/sourcelab` CLI integration. CLI tests alone do not establish parity.
- Server/permission integration requires `SOURCELAB_TEST_LORE` and `SOURCELAB_TEST_LORESERVER`, e.g. `go test -count=1 ./cmd/sourcelab ./internal/loreserver ./internal/loreauth ./internal/repoapi`; `SOURCELAB_TEST_LORE_014` enables the Lore 0.14 client compatibility test. Mirror suites use the same env vars (`./internal/mirrorbridge`, `./internal/mirrorpolicy`, `./internal/mirrorjob`, `./internal/mirrorconfig`, plus `scripts/test-native-lore-snapshot-mirror.sh`). Mirror scripts and env setup are in `.github/workflows/ci.yml` `lore-integration`. Release parity requires real native-client authentication, clone, push and denied-access checks.
- Many Go browser tests skip unless matching `SOURCELAB_TEST_*_WEB` (build dir) and `SOURCELAB_TEST_*_BROWSER` (`apps/web/scripts/native-*-browser.mjs`) variables are set, as in CI. Lore integration tests skip without the binary env vars.
- Database matrix: `SOURCELAB_TEST_DATABASE_ENGINE=sqlite go test -count=1 -v -run '^TestDatabaseMatrix$' ./cmd/sourcelab`; for `postgres`, `mysql` or `mariadb`, also set `SOURCELAB_TEST_DATABASE_PORT` and `SOURCELAB_TEST_DATABASE_VERSION_PREFIX` against a fresh disposable service (CI uses PostgreSQL 18, MySQL 8.4, MariaDB 11.8). Schema upgrade test: `SOURCELAB_TEST_TEAM_SCHEMA_DATABASE_URLS` with `-run '^TestTeamSchemaMigration' ./internal/store`.
- Tear failures print a replay token; see `tools/tear/README.md`. Replay covers action rounds, not Go scheduler or SQLite interleavings.

## Persistence and instance configuration

- `internal/store` is the persistence boundary. GORM models and additive `AutoMigrate` build a fresh schema; there is no numbered migration chain (only a few explicit data fixups before/after `AutoMigrate`). New persistence code should use `store.OpenGORM`; `store.Open` and its `*sql.DB` are transitional, with `?` placeholders rebound for PostgreSQL. Keep API DTOs, domain policy and Lore interfaces independent of GORM models, `gorm.DB`, driver types and dialect-specific SQL; map explicitly.
- Schema changes must work on SQLite, PostgreSQL, MySQL and MariaDB: portable column types, UTC timestamps, application-generated IDs, explicit constraints/ordering, explicit transactions. Avoid backend-only types, arrays/enums, collation assumptions. Never derive physical repository paths from user-controlled names or expose internal paths.
- Every instance-wide setting lives in `internal/instanceconfig/schema.go` with its typed default, description, validation, editability/restart/reload behavior and optional environment aliases/container defaults. Consume settings through the configuration manager/typed projection, never a separate database preference or ad hoc `os.Getenv`. Precedence is environment > TOML > built-in defaults; environment values and mounted secrets are never copied into TOML.
- The schema drives fresh-start TOML generation, reconciliation into existing TOML and the admin API. Startup applies numbered `config_version` migrations and backs up before renames/removals. Live settings reload through the admin UI or `SIGHUP`; restart-required settings stay pending. After any schema change, regenerate both examples:
  `go run ./cmd/sourcelab config-example > config/sourcelab.example.toml`
  `go run ./cmd/sourcelab config-example --container > config/sourcelab.container.example.toml`
  (`TestCommittedConfigurationExamplesMatchSchema` enforces exact matches.) Add renames/removals to `schemaMigrations` with a preservation/backup test.

## Lore rules and known limits

- Never modify Lore or repository internals directly; all repository operations use official gRPC or CLI.
- SourceLab-issued native tokens must omit the `resources` claim: stock Lore v0.15.0 skips the permission callback when it is present. Lore calls SourceLab's `UrcAuthApi`/`RebacApi` services, and the SourceLab database is the grant authority.
- Insert repository rows only after native creation succeeds, and do not hold a database transaction across a Lore callback RPC. Deletion keeps a `deleting` row until cleanup succeeds; reconcile unreferenced native repositories by immutable Lore ID. SourceLab does not use native repository rename; display changes preserve native identity.
- Stock v0.15.0 revocation applies to new sessions and calls but cannot disconnect an already-open QUIC session; document this limit.

## Frontend and deployment conventions

- Validate every external payload with Zod 4 at the API boundary. Use `requestJson` in `apps/web/src/lib/api/request.ts` (same-origin credentials, CSRF for mutations, `204` handling); no ad hoc component `fetch`. Svelte 5 runes only, strict TypeScript, `type` imports. Keep `paths.relative: true` for Go serving.
- `just dev` supplies dev origin/auth endpoints and ignores `SOURCELAB_STATIC_ASSETS_PATH`/`SOURCELAB_WEB_DIR`. If starting Vite and Go separately, set `SOURCELAB_API_PORT` for Vite and `SOURCELAB_PUBLIC_URL=http://127.0.0.1:5173` for the backend; an explicit `SOURCELAB_ALLOWED_ORIGINS` replaces the public-URL fallback and must match the exact frontend origin (restart required).
- Keep `environment:` in `docker-compose.yml` limited to deployment-critical values such as public URLs; optional settings rely on schema defaults and overlays (`docker-compose.build.yml` holds source-build overrides). Do not commit deployment-specific hostnames; use reserved example domains in documentation.
- The container runs as non-root UID/GID 1000 and persists database, repositories, Lore data/TLS and generated TOML under `/data`; `SOURCELAB_CONTAINER_DEFAULTS=1` activates schema container defaults.

## References

`CONTRIBUTING.md`, `Docs/ARCHITECTURE.md`, `Docs/adr/0001-0004`, `Docs/INSTANCE_CONFIGURATION.md`, `Docs/LORE_INTEGRATION.md`, `Docs/DEPLOYMENT.md`, `tools/tear/README.md`, `.github/workflows/ci.yml`.
