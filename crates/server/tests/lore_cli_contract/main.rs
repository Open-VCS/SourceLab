//! Lore CLI JSON contract tests.
//!
//! These tests probe `ThirdParty/lore/lore` with `--json` and validate the
//! NDJSON event schema empirically. They create disposable repositories in
//! temp directories and exercise every command the adapter will need.
//!
//! No production adapter code is involved; this file is pure test support.
//!
//! # Contract summary (empirically derived from lore 0.8.5+312)
//!
//! - Every command emits NDJSON (one JSON object per line on stdout).
//! - Every completed command emits a terminal `complete` event with
//!   `status: i32` (0 = success) and an `error` object.
//! - `log` events with `level: "error"` precede non-zero `complete` events.
//! - Exit code matches `complete.status` for most cases; CLI-level argument
//!   errors use exit code 2 and do not emit a `complete` event.
//! - `--json` is a global flag; `--offline`, `--non-interactive`, `--no-pager`
//!   are global options.
//! - `--repository <path>` sets the local repository directory.
//! - Repository creation uses `lore://localhost/<name>` URL format.

mod baseline;
mod dump_verify;
mod failure;
mod history_file;
mod invariants;
mod runner;
mod types;
