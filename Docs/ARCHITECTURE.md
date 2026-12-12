# Architecture

VersionLab ships as one deployment containing the Go backend, the static SvelteKit frontend, and the official, unmodified `loreserver`. The Go backend supervises the daemon. Native clients connect to Lore's gRPC and QUIC endpoints; VersionLab administers repositories through official gRPC APIs and uses the official CLI only when no suitable RPC exists.

## Ownership and startup

VersionLab owns accounts, sessions, tokens, repository identities, collaboration and permission decisions. Lore owns revisions, content storage, and the native transport. Browser and native operations must share the same Lore repository, not independent writable copies.

`serve` starts VersionLab's authentication and key endpoints before launching Lore. Readiness requires the database and daemon to be ready. Unexpected daemon termination makes the deployment unavailable rather than allowing an unauthenticated fallback. Shutdown stops the child while the auth endpoints are still available, with a bounded grace period. `migrate` and `healthcheck` do not start Lore.

## Persistence

GORM manages application persistence on SQLite, PostgreSQL, MySQL and MariaDB. A fresh installation builds its schema from the current GORM models; `migrate` is additive and safe to repeat. There is no historical migration chain to maintain.

## Native access and revocation

Stock Lore verifies the issuer's asymmetric signing keys and calls VersionLab for repository grants. QUIC sessions can retain grants established when they connected. A revoked grant is denied on the next authorization, but stock v0.15.0 has no supported way to selectively disconnect an already-open session.

Use VersionLab's database as the authority for grants. Upstream v0.15.0 skips the permission callback when the token carries a `resources` claim, so VersionLab-issued native tokens must omit that claim. Lore asks VersionLab for permission through the official `UrcAuthApi`/`RebacApi` gRPC services; there is no separate private HTTP permission endpoint.

Repository creation is recorded only after native provisioning succeeds, so a failed create leaves no VersionLab repository row or browsable page. Stock Lore calls back into VersionLab synchronously during repository creation, so a database transaction must not be held across that RPC. A crash between the native create and the database insert can leave an unreferenced native repository; reconcile it by immutable Lore ID. Deletion retains a `deleting` row until cleanup completes so it can be retried. Upstream v0.15.0 returns `UNIMPLEMENTED` for repository rename; changing VersionLab display metadata must not silently change the native repository identity.

## Release gate

Establish parity with real native-client authentication, clone, push, denied access, child lifecycle tests, fresh schema creation on all four database engines, and frontend and operator contract checks. Run native tests against the official release; offline CLI tests are not a substitute.

Exercise gRPC and QUIC separately against the packaged daemon. Verify that private repositories reject unrelated users, read-only clients cannot advance the remote head, and a revoked but unexpired token is denied on reconnect. A native push must be visible in the web UI, and a web commit must be visible in a fresh native clone. Test an already-open QUIC session separately so its retained grants are not mistaken for a failure to apply revocation on reconnect.
