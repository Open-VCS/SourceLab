# VersionLab project guide

VersionLab ships as one deployable application: a Go backend, a static SvelteKit frontend, and the official `loreserver` executable supervised as a child process. Lore must remain unmodified. Use official gRPC APIs where available; use the official CLI for operations lacking a suitable RPC.

- `cmd/versionlab`: process lifecycle, operator commands, HTTP wiring.
- `internal/`: application APIs, authentication, persistence, and Lore integration. VersionLab owns users, repository access and collaboration; Lore owns repository content and native transport.
- `apps/web`: SvelteKit 2 and Svelte 5. Read its nearest `AGENTS.md` before changing the frontend or API schemas.

Use GORM for persistence. Keep API DTOs independent of persistence models. Schema setup is additive for fresh installs and must work on SQLite, PostgreSQL, MySQL, and MariaDB. Never derive physical repository paths from user-controlled names.

Keep the `environment` section in `docker-compose.yml` limited to settings operators must change for their deployment, such as public URLs. Leave optional settings to application defaults and document opt-ins in Compose overrides instead. Do not commit deployment-specific hostnames; use reserved example domains in documentation.

Run `go test ./...`, `go vet ./...`, and the frontend checks. Release parity also requires integration tests using the latest official `loreserver` and a native Lore client for authentication, clone, push, and denied operations. Local CLI tests alone do not establish parity. Record any stock Lore limits on revocation for already-open QUIC sessions. To see the frontend UI, start the dev server in `apps/web` (`npm run dev`) and open it in Playwright at `http://127.0.0.1:4173`.

Instance-wide application settings belong in `internal/instanceconfig/schema.go`.
New settings must define their typed default, description, validation and reload
behavior there and be consumed through the configuration manager, never a
separate database preference or ad hoc environment read. The schema must drive
both first startup and insertion into existing TOML. Regenerate both TOML
examples and test any numbered rename or removal before submitting changes.
