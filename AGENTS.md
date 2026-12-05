# SourceLab project guide

SourceLab ships as one deployable application: a Go backend, a static SvelteKit frontend, and the official `loreserver` executable supervised as a child process. Lore must remain unmodified. Use official gRPC APIs where available; use the official CLI for operations lacking a suitable RPC.

- `cmd/sourcelab`: process lifecycle, operator commands, HTTP wiring.
- `internal/`: application APIs, authentication, persistence, and Lore integration. SourceLab owns users, repository access and collaboration; Lore owns repository content and native transport.
- `apps/web`: SvelteKit 2 and Svelte 5. Read its nearest `AGENTS.md` before changing the frontend or API schemas.

Use GORM for persistence. Keep API DTOs independent of persistence models. Preserve the legacy migration ledger and verify upgrades on SQLite, PostgreSQL, MySQL, and MariaDB. Never derive physical repository paths from user-controlled names or overwrite original repository data during migration.

Run `go test ./...`, `go vet ./...`, and the frontend checks. Release parity also requires integration tests using the latest official `loreserver` and a native Lore client for authentication, clone, push, and denied operations. Local CLI tests alone do not establish parity. Record any stock Lore limits on revocation for already-open QUIC sessions.
