//! Mock Lore binary for deterministic adapter testing.
//!
//! Behavior is selected through the `MOCK_LORE_MODE` environment variable.
//! For operation modes, the mock inspects positional args to emit appropriate
//! event types (repositoryCreate, repositoryDump, etc.).

use std::env;
use std::io::{self, Write};
use std::thread;
use std::time::Duration;

fn main() {
    // Check for --version flag first
    let args: Vec<String> = env::args().collect();
    if args.iter().any(|a| a == "--version") {
        let version = env::var("MOCK_LORE_VERSION")
            .unwrap_or_else(|_| "lore 0.8.5+312".to_string());
        print!("{version}");
        io::stdout().flush().ok();
        return;
    }

    let mode = env::var("MOCK_LORE_MODE").unwrap_or_else(|_| "success".to_string());

    match mode.as_str() {
        "version" => {
            let version = env::var("MOCK_LORE_VERSION")
                .unwrap_or_else(|_| "lore 0.8.5+312".to_string());
            print!("{version}");
            io::stdout().flush().ok();
        }
        "incompatible-version" => {
            let version = env::var("MOCK_LORE_VERSION")
                .unwrap_or_else(|_| "lore 0.7.0".to_string());
            print!("{version}");
            io::stdout().flush().ok();
        }
        "sleep" => {
            let secs: u64 = env::var("MOCK_LORE_SLEEP_SECS")
                .ok()
                .and_then(|v| v.parse().ok())
                .unwrap_or(60);
            emit_log("info", "sleeping");
            thread::sleep(Duration::from_secs(secs));
            emit_complete(0);
        }
        "large-stdout" => {
            let size: usize = env::var("MOCK_LORE_SIZE")
                .ok()
                .and_then(|v| v.parse().ok())
                .unwrap_or(1024 * 1024);
            let chunk = "x".repeat(8192);
            let mut written = 0;
            while written < size {
                let to_write = (size - written).min(chunk.len());
                io::stdout().write_all(&chunk.as_bytes()[..to_write]).ok();
                written += to_write;
            }
            io::stdout().flush().ok();
            emit_complete(0);
        }
        "large-stderr" => {
            let size: usize = env::var("MOCK_LORE_SIZE")
                .ok()
                .and_then(|v| v.parse().ok())
                .unwrap_or(1024 * 1024);
            let chunk = "e".repeat(8192);
            let mut written = 0;
            while written < size {
                let to_write = (size - written).min(chunk.len());
                io::stderr().write_all(&chunk.as_bytes()[..to_write]).ok();
                written += to_write;
            }
            io::stderr().flush().ok();
            emit_complete(0);
        }
        "malformed-ndjson" => {
            // Emit malformed lines mixed with valid operation events
            writeln!(io::stdout(), "this is not json").ok();
            writeln!(io::stdout(), "also not json {{{{").ok();
            // Emit a valid repositoryCreate event so the adapter succeeds
            emit_log("info", "creating repository (with malformed lines)");
            let data = "{\"tagName\":\"repositoryCreate\",\"data\":{\"id\":\"00000000000000000000000000000001\",\"name\":\"repo\",\"path\":\"/mock\"}}";
            writeln!(io::stdout(), "{data}").ok();
            writeln!(io::stdout(), "more garbage {{{{}}}}").ok();
            io::stdout().flush().ok();
            emit_complete(0);
        }
        "no-complete" => {
            emit_log("info", "operating without completion");
            emit_log("info", "still no complete event");
        }
        "fail-complete" => {
            emit_log("error", "something went wrong");
            emit_complete(1);
        }
        _ => {
            // Success mode: inspect positional args to emit correct events
            emit_operation_events(&args);
        }
    }
}

/// Emit events matching the command the adapter expects.
fn emit_operation_events(args: &[String]) {
    // Parse positional args, skipping flags and their values.
    let positionals = parse_positionals(args);

    match positionals.as_slice() {
        ["repository", "create", url] => {
            emit_log("info", &format!("creating repository {url}"));
            let id = "00000000000000000000000000000001";
            let name = url.rsplit('/').next().unwrap_or("repo");
            let data = format!(
                "{{\"tagName\":\"repositoryCreate\",\"data\":{{\"id\":\"{id}\",\"name\":\"{name}\",\"path\":\"/mock\"}}}}"
            );
            writeln!(io::stdout(), "{data}").ok();
            io::stdout().flush().ok();
            emit_complete(0);
        }
        ["repository", "dump", ..] => {
            emit_log("info", "dumping repository");
            let data = "{\"tagName\":\"repositoryStateDump\",\"data\":{\"revisionNumber\":0,\"revision\":\"0000000000000000000000000000000000000000000000000000000000000000\",\"treeHash\":\"empty\",\"treeSize\":0}}";
            writeln!(io::stdout(), "{data}").ok();
            io::stdout().flush().ok();
            emit_complete(0);
        }
        ["repository", "verify", ..] => {
            emit_log("info", "verifying repository");
            let data = "{\"tagName\":\"repositoryVerifyStateEnd\",\"data\":{\"healedStagedState\":\"clean\"}}";
            writeln!(io::stdout(), "{data}").ok();
            io::stdout().flush().ok();
            emit_complete(0);
        }
        ["history", ..] => {
            emit_log("info", "listing history");
            let data = "{\"tagName\":\"revisionHistory\",\"data\":{\"repository\":\"mock\",\"branch\":\"main\"}}";
            writeln!(io::stdout(), "{data}").ok();
            io::stdout().flush().ok();
            emit_complete(0);
        }
        ["file", "write", ..] => {
            emit_log("info", "writing file");
            let data = "{\"tagName\":\"fileWrite\",\"data\":{\"path\":\"/mock/output\"}}";
            writeln!(io::stdout(), "{data}").ok();
            io::stdout().flush().ok();
            emit_complete(0);
        }
        _ => {
            // Generic success
            emit_log("info", "mock operation completed");
            emit_complete(0);
        }
    }
}

/// Parse positional arguments, skipping known flags and their values.
///
/// Known global flags: --json, --offline, --non-interactive, --no-pager
/// (no values). --repository <path> takes one value.
fn parse_positionals(args: &[String]) -> Vec<&str> {
    let mut positionals = Vec::new();
    let mut i = 1; // skip binary name
    while i < args.len() {
        let arg = &args[i];
        match arg.as_str() {
            "--json" | "--offline" | "--non-interactive" | "--no-pager" => {
                i += 1;
            }
            "--repository" => {
                // Skip the flag and its value
                i += 2;
            }
            s if s.starts_with('-') => {
                // Unknown flag — skip
                i += 1;
            }
            _ => {
                positionals.push(arg.as_str());
                i += 1;
            }
        }
    }
    positionals
}

fn emit_log(level: &str, message: &str) {
    let json = format!(
        "{{\"tagName\":\"log\",\"data\":{{\"level\":\"{}\",\"category\":0,\"timestamp\":0,\"location\":\"mock\",\"message\":\"{}\"}}}}",
        level, message
    );
    writeln!(io::stdout(), "{json}").ok();
    io::stdout().flush().ok();
}

fn emit_complete(status: i32) {
    let json = format!(
        "{{\"tagName\":\"complete\",\"data\":{{\"status\":{},\"error\":{{\"errorCode\":{},\"message\":\"\",\"traceLocations\":[]}}}}}}",
        status, status
    );
    writeln!(io::stdout(), "{json}").ok();
    io::stdout().flush().ok();
}
