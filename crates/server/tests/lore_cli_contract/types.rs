#![allow(dead_code)] // Types are for deserialization, not construction
//! Typed NDJSON event structures for the Lore CLI contract.
//!
//! Field names match the Lore binary's JSON output exactly. The `camelCase`
//! naming is enforced by `#[serde(rename_all = "camelCase")]` on each struct
//! rather than by suppressing the Rust naming lint.

use serde::{Deserialize, Serialize};

// ---------------------------------------------------------------------------
// Core envelope types
// ---------------------------------------------------------------------------

/// A single NDJSON event line.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct LoreEvent {
    pub tag_name: String,
    pub data: serde_json::Value,
}

/// The terminal `complete` event present at the end of every successful
/// or failed command invocation.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct CompleteData {
    pub status: i32,
    pub error: CompleteError,
}

/// Error details inside a `complete` event.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct CompleteError {
    pub error_code: i32,
    pub message: String,
    pub trace_locations: Vec<TraceLocation>,
}

/// A source location in a Lore error trace.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct TraceLocation {
    pub file: String,
    pub line: u32,
    pub column: u32,
    pub context: String,
}

// ---------------------------------------------------------------------------
// Repository events
// ---------------------------------------------------------------------------

/// `repositoryCreate` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryCreateData {
    pub id: String,
    pub name: String,
    pub path: String,
}

/// `repositoryDumpBegin` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryDumpBeginData {
    pub repository: String,
    pub revision: String,
}

/// `repositoryStateDump` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RepositoryStateDumpData {
    pub revision_number: u64,
    pub revision: String,
    pub tree_hash: String,
    pub tree_size: u64,
}

/// `repositoryStateDumpNode` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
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

/// `repositoryDumpEnd` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryDumpEndData {
    pub unused: u32,
}

/// `repositoryVerifyStateBegin` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RepositoryVerifyStateBeginData {
    pub unused: u32,
}

/// `repositoryVerifyStateEnd` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RepositoryVerifyStateEndData {
    pub healed_staged_state: String,
}

// ---------------------------------------------------------------------------
// Log events
// ---------------------------------------------------------------------------

/// `log` event data (informational or error).
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct LogEventData {
    pub level: String,
    pub category: u32,
    pub timestamp: u64,
    pub location: String,
    pub message: String,
}

// ---------------------------------------------------------------------------
// File stage events
// ---------------------------------------------------------------------------

/// `fileStageBegin` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct FileStageBeginData {
    pub path_count: u32,
}

/// `fileStageFile` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct FileStageFileData {
    pub from_path: String,
    pub path: String,
    pub action: String,
}

/// Count fields for `fileStageEnd`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct StageCountData {
    pub directory_modify_count: u32,
    pub directory_add_count: u32,
    pub directory_delete_count: u32,
    pub directory_move_count: u32,
    pub file_modify_count: u32,
    pub file_add_count: u32,
    pub file_delete_count: u32,
    pub file_move_count: u32,
    pub total_count: u32,
}

/// `fileStageEnd` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct FileStageEndData {
    pub count: StageCountData,
}

/// `fileStageRevision` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct FileStageRevisionData {
    pub repository: String,
    pub revision: String,
}

// ---------------------------------------------------------------------------
// Commit events
// ---------------------------------------------------------------------------

/// `revisionCommitBegin` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionCommitBeginData {
    pub unused: u32,
}

/// Progress count inside `revisionCommitProgress` / `revisionCommitEnd`.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct CommitCountData {
    pub directory_count: u32,
    pub directory_total: u32,
    pub file_count: u32,
    pub file_total: u32,
    pub directory_delete_count: u32,
    pub file_modify_count: u32,
    pub file_delete_count: u32,
    pub bytes_transferred: u64,
    pub bytes_total: u64,
    pub discovery_complete: bool,
}

/// `revisionCommitProgress` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionCommitProgressData {
    pub count: CommitCountData,
}

/// `revisionCommitEnd` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionCommitEndData {
    pub count: CommitCountData,
}

/// `revisionCommitRevision` event data — the final commit summary.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RevisionCommitRevisionData {
    pub repository: String,
    pub branch: String,
    pub revision: String,
    pub revision_number: u64,
    pub parent: String,
    #[serde(rename = "parentOther")]
    pub parent_other: String,
}

// ---------------------------------------------------------------------------
// Metadata events
// ---------------------------------------------------------------------------

/// `metadata` event data — key-value pair.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct MetadataData {
    pub key: String,
    pub value: MetadataValue,
}

/// Polymorphic value inside a `metadata` event.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct MetadataValue {
    pub tag_name: String,
    pub data: serde_json::Value,
}

// ---------------------------------------------------------------------------
// History events
// ---------------------------------------------------------------------------

/// `revisionHistory` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct RevisionHistoryData {
    pub repository: String,
    pub branch: String,
}

/// `revisionHistoryEntry` event data.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct RevisionHistoryEntryData {
    pub revision: String,
    pub revision_number: u64,
    pub parent: Vec<String>,
}
