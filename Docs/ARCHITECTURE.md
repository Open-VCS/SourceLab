# Architecture

SourceLab ships as one deployment containing the Go backend, the static SvelteKit frontend, and the official, unmodified `loreserver`. The Go backend supervises the daemon. Native clients connect to Lore's gRPC and QUIC endpoints; SourceLab administers repositories through official gRPC APIs and uses the official CLI only when no suitable RPC exists.

## Ownership and startup

SourceLab owns accounts, sessions, tokens, repository identities, collaboration and permission decisions. Lore owns revisions, content storage, and the native transport. Browser and native operations must share the same Lore repository, not independent writable copies.

`serve` starts SourceLab's authentication and key endpoints before launching Lore. Readiness requires the database and daemon to be ready. Unexpected daemon termination makes the deployment unavailable rather than allowing an unauthenticated fallback. Shutdown stops the child while the auth endpoints are still available, with a bounded grace period. `migrate` and `healthcheck` do not start Lore.

## Persistence and upgrade

GORM manages application persistence on SQLite, PostgreSQL, MySQL and MariaDB. The upgrade preserves the Rust migration ledger and repository IDs; it must not assume DDL is transactional on every engine. Back up the application database and Lore stores, and test migration on copies before switching traffic. Never point a migration test at the only copy of a repository.

Treat Rust-era repositories and Go preview repositories as distinct migration sources. The Rust deployment wrote authoritative revisions to shared mutable and immutable stores; its per-repository workspaces are not a substitute for those stores. The Go preview used independent local repositories. A supported upgrade must prove that each source retains its repository IDs, branch heads, revision histories and file contents under stock Lore before switching traffic. Do not create empty replacements for repositories that cannot be opened.

## Native access and revocation

Stock Lore verifies the issuer's asymmetric signing keys and calls SourceLab for repository grants. Existing symmetric signing secrets must never be published as verification keys. QUIC sessions can retain grants established when they connected. A revoked grant must be denied on the next authorization, but stock v0.15.0 has no supported way to selectively disconnect an already-open session.

Use SourceLab's database as the authority for grants. Upstream v0.15.0 skips the permission callback when the token carries a `resources` claim, so SourceLab-issued native tokens must omit that claim. Native repository discovery can present the login token directly to Lore before any exchange; document and test legacy-token exchange or reissue rather than assuming an existing HS256 token will work against the asymmetric verifier.

Repository creation and deletion must be recoverable across a process crash. Commit the pending operation before calling Lore: stock Lore calls back into SourceLab synchronously during repository creation, so a database transaction held across that RPC can block the callback. Reconcile interrupted operations by immutable repository ID before retrying. Upstream v0.15.0 returns `UNIMPLEMENTED` for repository rename; changing SourceLab display metadata must not silently change the native repository identity.

## Release gate

This document describes the target architecture, not a claim of completed parity. Establish parity with real native-client authentication, clone, push, denied access, child lifecycle tests, Rust-era data upgrades on all four database engines, and frontend and operator contract checks. Run native tests against the latest official release; offline CLI tests are not a substitute.

Exercise gRPC and QUIC separately against the packaged daemon. Verify that private repositories reject unrelated users, read-only clients cannot advance the remote head, and a revoked but unexpired token is denied on reconnect. A native push must be visible in the web UI, and a web commit must be visible in a fresh native clone. Test an already-open QUIC session separately so its retained grants are not mistaken for a failure to apply revocation on reconnect.
