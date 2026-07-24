# Lore supervision guide

## SCOPE

`src/lore/` is the server-side typed boundary for supervising a Lore child
process. It is part of the single `sourcelab` process; do not describe or build
it as a separately deployed `lore-server` service. `Lore_repo` is vendored
source and must not be edited.

## CONFIGURATION

- `LoreConfig` owns binary paths, the managed TOML/data root, bind and health
  ports, startup/shutdown timeouts, bounded log retention, and the enable flag.
- Construct environment-backed configuration through the injected `EnvLookup`
  seam (`from_lookup`); keep `from_env` as the process adapter so tests do not
  depend on global environment mutation.
- The data root is persistent and owned by this boundary. Generated TOML and
  immutable, mutable, and lock store paths remain under that configured root.

## SUPERVISED LIFECYCLE

- The manager validates configuration, starts the child, writes the managed TOML
  configuration, captures stdout/stderr with a bounded line buffer, and polls
  readiness before reporting the process usable.
- Shutdown is supervised: request graceful termination, wait only up to the
  configured bound, then use the existing forced-termination path if needed.
  Preserve cleanup and observable status/error reporting.
- Supervision is enabled by default and mandatory for `sourcelab serve`. If
  `SOURCELAB_LORE_ENABLED` is not set or is `true`, the server must start
  the loreserver and CLI adapter or exit with an error. Set
  `SOURCELAB_LORE_ENABLED=false` to disable for tests or maintenance.

## SAFETY

- No-auth development mode is safe only on loopback binds by default.
  Non-loopback binds require explicit
  `SOURCELAB_LORE_INSECURE_DEVELOPMENT=true`; never weaken this safeguard or
  imply it is suitable for production.
- Keep readiness, log, timeout, and shutdown behavior bounded; do not add
  unbounded buffers, blocking waits, or detached child processes.
