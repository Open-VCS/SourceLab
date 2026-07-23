//! NDJSON event types for Lore CLI output parsing.
//!
//! Field names match the Lore binary's JSON output exactly. The `camelCase`
//! naming is enforced by `#[serde(rename_all = "camelCase")]` on each struct.

use serde::Deserialize;

/// A single NDJSON event line from the Lore CLI.
#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct LoreEvent {
    pub tag_name: String,
    pub data: serde_json::Value,
}

/// The terminal `complete` event present at the end of every command.
#[derive(Debug, Clone, Deserialize, PartialEq)]
pub struct CompleteData {
    pub status: i32,
    pub error: CompleteError,
}

/// Error details inside a `complete` event.
#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct CompleteError {
    pub error_code: i32,
    pub message: String,
}

/// `repositoryCreate` event data.
#[derive(Debug, Clone, Deserialize, PartialEq)]
pub struct RepositoryCreateData {
    pub id: String,
    pub name: String,
    pub path: String,
}

/// `repositoryStateDump` event data.
#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RepositoryStateDumpData {
    pub revision_number: u64,
    pub revision: String,
    pub tree_hash: String,
    pub tree_size: u64,
}

/// `repositoryStateDumpNode` event data.
#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RepositoryStateDumpNodeData {
    pub name: String,
    pub id: u64,
    pub parent: u64,
    pub sibling: u64,
    pub mode: u32,
    pub size: u64,
    pub flags: u32,
    #[serde(rename = "typeData")]
    pub type_data: String,
}

/// `repositoryVerifyStateEnd` event data.
#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RepositoryVerifyStateEndData {
    pub healed_staged_state: String,
}

/// `revisionHistory` event data.
#[derive(Debug, Clone, Deserialize, PartialEq)]
pub struct RevisionHistoryData {
    pub repository: String,
    pub branch: String,
}

/// `revisionHistoryEntry` event data.
#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RevisionHistoryEntryData {
    pub revision: String,
    pub revision_number: u64,
    pub parent: Vec<String>,
}

/// `revisionCommitRevision` event data.
#[derive(Debug, Clone, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RevisionCommitRevisionData {
    pub repository: String,
    pub branch: String,
    pub revision: String,
    pub revision_number: u64,
    pub parent: String,
}

/// Parsed events from a single CLI invocation.
pub struct ParsedEvents {
    /// All parsed events.
    pub events: Vec<LoreEvent>,
}

impl ParsedEvents {
    /// Parses NDJSON lines from stdout, skipping empty and invalid lines.
    #[must_use]
    pub fn from_stdout(stdout: &str) -> Self {
        let events = stdout
            .lines()
            .filter(|l| !l.trim().is_empty())
            .filter_map(|line| serde_json::from_str(line).ok())
            .collect();
        Self { events }
    }

    /// The first `complete` event — the command's own result.
    #[must_use]
    pub fn command_complete(&self) -> Option<CompleteData> {
        self.events
            .iter()
            .find(|e| e.tag_name == "complete")
            .and_then(|e| serde_json::from_value(e.data.clone()).ok())
    }

    /// The last `complete` event — includes post-command relay results.
    #[must_use]
    pub fn last_complete(&self) -> Option<CompleteData> {
        self.events
            .iter()
            .rev()
            .find(|e| e.tag_name == "complete")
            .and_then(|e| serde_json::from_value(e.data.clone()).ok())
    }

    /// Whether the command succeeded (exit 0 + first complete with status 0).
    #[must_use]
    pub fn is_success(&self, exit_code: i32) -> bool {
        exit_code == 0 && self.command_complete().is_some_and(|c| c.status == 0)
    }

    /// First event with the given tag name, deserialized.
    #[must_use]
    pub fn event_as<T: serde::de::DeserializeOwned>(&self, tag: &str) -> Option<T> {
        self.events
            .iter()
            .find(|e| e.tag_name == tag)
            .and_then(|e| serde_json::from_value(e.data.clone()).ok())
    }

    /// All events with the given tag name.
    #[must_use]
    pub fn events_with_tag(&self, tag: &str) -> Vec<&LoreEvent> {
        self.events.iter().filter(|e| e.tag_name == tag).collect()
    }

    /// Error-level log messages.
    #[must_use]
    pub fn error_logs(&self) -> Vec<String> {
        self.events
            .iter()
            .filter(|e| e.tag_name == "log")
            .filter_map(|e| {
                let level = e.data.get("level")?;
                if level == "error" {
                    e.data
                        .get("message")
                        .and_then(|m| m.as_str())
                        .map(String::from)
                } else {
                    None
                }
            })
            .collect()
    }
}
