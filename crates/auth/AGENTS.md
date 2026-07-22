# Auth crate security guide

## Ownership and boundaries

- `password.rs` owns password hashing and verification. Keep password material
  out of sessions, cookies, logs, and error messages.
- `session.rs` owns session identifiers, expiry, rotation, and per-session CSRF
  token generation. A rotated session must replace both token values.
- `csrf.rs` owns synchronizer-token validation, safe-method classification, and
  request-origin validation. Callers must not weaken these checks for a route.
- `cookie.rs` owns the wire representation of session and CSRF tokens,
  including names, path/domain, expiry, `HttpOnly`, `Secure`, and `SameSite`.
- `identity.rs` owns identity/session orchestration and the repository traits;
  it is the boundary between authentication decisions and persistence.
- `error.rs` owns auth-facing error categories and their domain mapping; avoid
  turning credential, session, CSRF, or origin failures into distinguishable
  externally visible details.
- `lib.rs` is the crate export surface. Keep the auth crate independent of
  storage implementation details and do not transfer ownership to handlers.

## Required invariants

- Passwords are hashed with Argon2id and stored only as PHC-encoded hashes.
  Use the existing `hash_password`/`verify_password` functions rather than
  introducing another format or comparison path.
- Session and CSRF tokens are generated from cryptographic randomness and
  encoded as URL-safe, no-padding base64. Do not derive them from user data,
  timestamps, UUID text, or predictable application state.
- Session expiry and rotation are enforced by the session model and repository
  operations. Treat expired sessions as unusable and invalidate old token
  values after rotation or logout.
- State-changing requests require the synchronizer CSRF token matched against
  the session value. Validate the request token through the crate boundary;
  never accept a missing or mismatched token as a fallback.
- Validate `Origin` against the configured allow-list for protected requests.
  Loopback aliases are limited to the explicit development behavior in
  `csrf.rs`; do not broaden matching or accept arbitrary host suffixes.
- Session cookies remain `HttpOnly`; CSRF cookies are intentionally readable
  by browser JavaScript. Preserve `Secure`, `SameSite`, path, domain, and
  expiry settings when changing cookie construction.

## Persistence boundary

- Implement `SessionRepository` (and identity repository traits) in an
  adapter, using narrow typed methods such as lookup, create, rotate, delete,
  and delete-all-for-user.
- The auth crate has no SeaORM ownership. Do not import SeaORM entities,
  models, active models, or database connections here, and do not expose them
  through the traits or returned identity/session types.
- Repository implementations must preserve token rotation atomically from the
  caller's perspective and must not log raw tokens or password hashes.

## Tests and changes

- The crate has focused unit tests in each security module: password tests
  cover Argon2id format, verification, salts, and invalid hashes; session tests
  cover expiry, uniqueness, and rotation; cookie tests inspect security flags;
  CSRF tests cover missing/mismatched tokens, methods, allow-listed origins,
  and loopback behavior.
- Extend these tests with `#[test]` for pure policy/format behavior and
  `#[tokio::test]` for async repository behavior, using the existing mock
  repository pattern. Add rejection cases before changing acceptance logic.
