# Lore integration guide

## SCOPE

`src/lore/` provides environment lookup utilities and configuration helpers
for the in-process Lore runtime. It is part of the single `sourcelab`
process. `Lore_repo` is vendored source and must not be edited.

## CONFIGURATION

- Lore protocol server settings (`lore_port`, `lore_data_root`) are configured
  through `ServerConfig` in `src/config.rs`.
- Environment variable lookup helpers (`EnvLookup`, `MapEnvLookup`) live in
  `src/lore/env.rs` for test-safe configuration injection.
- The data root is persistent and stores Lore immutable/mutable data under
  configured paths.

## IN-PROCESS LIFECYCLE

- `LoreLibAdapter` (from `crates/lore-lib`) runs in-process using compiled
  Lore Rust runtime libraries — no external binary required.
- Construction creates local immutable and mutable stores, creates repositories
  through `lore_revision`, and serves content through the in-process protocol
  host.
- Shutdown is explicit through `LoreProtocolHost::shutdown()`.

## SAFETY

- The Lore protocol server binds to loopback by default.
- No child process supervision, no binary path validation, no log capture.
