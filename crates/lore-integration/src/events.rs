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

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_complete_event() -> &'static str {
        r#"{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}"#
    }

    fn sample_failed_event() -> &'static str {
        r#"{"tagName":"complete","data":{"status":1,"error":{"errorCode":1,"message":"repository not found"}}}"#
    }

    fn sample_repository_create_event() -> &'static str {
        r#"{"tagName":"repositoryCreate","data":{"id":"repo-123","name":"test-repo","path":"/workspace/test-repo"}}"#
    }

    fn sample_state_dump_event() -> &'static str {
        r#"{"tagName":"repositoryStateDump","data":{"revisionNumber":42,"revision":"abc123","treeHash":"def456","treeSize":100}}"#
    }

    fn sample_history_entry() -> &'static str {
        r#"{"tagName":"revisionHistoryEntry","data":{"revision":"rev1","revisionNumber":1,"parent":[]}}"#
    }

    fn sample_commit_revision_event() -> &'static str {
        r#"{"tagName":"revisionCommitRevision","data":{"repository":"repo","branch":"main","revision":"abc123","revisionNumber":42,"parent":"parent123"}}"#
    }

    fn sample_log_error() -> &'static str {
        r#"{"tagName":"log","data":{"level":"error","message":"something went wrong"}}"#
    }

    fn sample_verify_end_event() -> &'static str {
        r#"{"tagName":"repositoryVerifyStateEnd","data":{"healedStagedState":"repaired"}}"#
    }

    fn sample_history_event() -> &'static str {
        r#"{"tagName":"revisionHistory","data":{"repository":"repo","branch":"main"}}"#
    }

    #[test]
    fn parse_empty_stdout() {
        let parsed = ParsedEvents::from_stdout("");
        assert!(parsed.events.is_empty());
        assert!(parsed.command_complete().is_none());
    }

    #[test]
    fn parse_whitespace_only() {
        let parsed = ParsedEvents::from_stdout("  \n  \n  ");
        assert!(parsed.events.is_empty());
    }

    #[test]
    fn parse_single_complete_event() {
        let input = sample_complete_event();
        let parsed = ParsedEvents::from_stdout(input);
        assert_eq!(parsed.events.len(), 1);
        let complete = parsed.command_complete().unwrap();
        assert_eq!(complete.status, 0);
    }

    #[test]
    fn command_complete_not_found() {
        let input = sample_repository_create_event();
        let parsed = ParsedEvents::from_stdout(input);
        assert!(parsed.command_complete().is_none());
    }

    #[test]
    fn last_complete_with_multiple_events() {
        let input = format!(
            "{}\n{}\n{}",
            sample_repository_create_event(),
            sample_state_dump_event(),
            sample_complete_event()
        );
        let parsed = ParsedEvents::from_stdout(&input);
        let first = parsed.command_complete().unwrap();
        let last = parsed.last_complete().unwrap();
        assert_eq!(first.status, last.status);
    }

    #[test]
    fn is_success_true() {
        let parsed = ParsedEvents::from_stdout(sample_complete_event());
        assert!(parsed.is_success(0));
    }

    #[test]
    fn is_success_false_bad_exit_code() {
        let parsed = ParsedEvents::from_stdout(sample_complete_event());
        assert!(!parsed.is_success(1));
    }

    #[test]
    fn is_success_false_no_complete() {
        let parsed = ParsedEvents::from_stdout(sample_repository_create_event());
        assert!(!parsed.is_success(0));
    }

    #[test]
    fn is_success_false_bad_status() {
        let parsed = ParsedEvents::from_stdout(sample_failed_event());
        assert!(!parsed.is_success(1));
    }

    #[test]
    fn event_as_found() {
        let parsed = ParsedEvents::from_stdout(sample_repository_create_event());
        let data: RepositoryCreateData = parsed.event_as("repositoryCreate").unwrap();
        assert_eq!(data.id, "repo-123");
    }

    #[test]
    fn event_as_not_found() {
        let parsed = ParsedEvents::from_stdout(sample_complete_event());
        let data: Option<RepositoryCreateData> = parsed.event_as("repositoryCreate");
        assert!(data.is_none());
    }

    #[test]
    fn events_with_tag() {
        let input = format!("{}\n{}", sample_log_error(), sample_log_error());
        let parsed = ParsedEvents::from_stdout(&input);
        let logs = parsed.events_with_tag("log");
        assert_eq!(logs.len(), 2);
    }

    #[test]
    fn error_logs_filters_correctly() {
        let input = format!("{}\n{}", sample_log_error(), sample_complete_event());
        let parsed = ParsedEvents::from_stdout(&input);
        let errors = parsed.error_logs();
        assert_eq!(errors.len(), 1);
        assert_eq!(errors[0], "something went wrong");
    }

    #[test]
    fn error_logs_no_errors() {
        let parsed = ParsedEvents::from_stdout(sample_complete_event());
        assert!(parsed.error_logs().is_empty());
    }

    #[test]
    fn error_logs_non_error_level_ignored() {
        let input = r#"{"tagName":"log","data":{"level":"info","message":"info message"}}"#;
        let parsed = ParsedEvents::from_stdout(input);
        assert!(parsed.error_logs().is_empty());
    }

    #[test]
    fn error_logs_missing_level_ignored() {
        let input = r#"{"tagName":"log","data":{"message":"no level"}}"#;
        let parsed = ParsedEvents::from_stdout(input);
        assert!(parsed.error_logs().is_empty());
    }

    #[test]
    fn invalid_ndjson_lines_are_skipped() {
        let input = format!("{}\nnot valid json\n{}", sample_complete_event(), sample_complete_event());
        let parsed = ParsedEvents::from_stdout(&input);
        assert_eq!(parsed.events.len(), 2);
    }

    #[test]
    fn deserialize_complete_error() {
        let input = r#"{"tagName":"complete","data":{"status":1,"error":{"errorCode":404,"message":"Not Found"}}}"#;
        let parsed = ParsedEvents::from_stdout(input);
        let complete = parsed.command_complete().unwrap();
        assert_eq!(complete.status, 1);
        assert_eq!(complete.error.error_code, 404);
        assert_eq!(complete.error.message, "Not Found");
    }

    #[test]
    fn deserialize_repository_create() {
        let parsed = ParsedEvents::from_stdout(sample_repository_create_event());
        let data: RepositoryCreateData = parsed.event_as("repositoryCreate").unwrap();
        assert_eq!(data.id, "repo-123");
        assert_eq!(data.name, "test-repo");
    }

    #[test]
    fn deserialize_state_dump() {
        let parsed = ParsedEvents::from_stdout(sample_state_dump_event());
        let data: RepositoryStateDumpData = parsed.event_as("repositoryStateDump").unwrap();
        assert_eq!(data.revision_number, 42);
        assert_eq!(data.revision, "abc123");
    }

    #[test]
    fn deserialize_state_dump_node() {
        let input = r#"{"tagName":"repositoryStateDumpNode","data":{"name":"file.txt","id":1,"parent":0,"sibling":0,"mode":33188,"size":1024,"flags":0,"typeData":"file"}}"#;
        let parsed = ParsedEvents::from_stdout(input);
        let data: RepositoryStateDumpNodeData = parsed.event_as("repositoryStateDumpNode").unwrap();
        assert_eq!(data.name, "file.txt");
        assert_eq!(data.mode, 33188);
    }

    #[test]
    fn deserialize_history_entry() {
        let parsed = ParsedEvents::from_stdout(sample_history_entry());
        let data: RevisionHistoryEntryData = parsed.event_as("revisionHistoryEntry").unwrap();
        assert_eq!(data.revision, "rev1");
        assert!(data.parent.is_empty());
    }

    #[test]
    fn deserialize_commit_revision() {
        let parsed = ParsedEvents::from_stdout(sample_commit_revision_event());
        let data: RevisionCommitRevisionData = parsed.event_as("revisionCommitRevision").unwrap();
        assert_eq!(data.revision, "abc123");
        assert_eq!(data.revision_number, 42);
    }

    #[test]
    fn deserialize_verify_end() {
        let parsed = ParsedEvents::from_stdout(sample_verify_end_event());
        let data: RepositoryVerifyStateEndData = parsed.event_as("repositoryVerifyStateEnd").unwrap();
        assert_eq!(data.healed_staged_state, "repaired");
    }

    #[test]
    fn deserialize_revision_history() {
        let parsed = ParsedEvents::from_stdout(sample_history_event());
        let data: RevisionHistoryData = parsed.event_as("revisionHistory").unwrap();
        assert_eq!(data.repository, "repo");
        assert_eq!(data.branch, "main");
    }

    #[test]
    fn parse_multiple_events() {
        let input = format!("{}\n{}\n{}", sample_complete_event(), sample_repository_create_event(), sample_state_dump_event());
        let parsed = ParsedEvents::from_stdout(&input);
        assert_eq!(parsed.events.len(), 3);
    }

    #[test]
    fn multiple_complete_events() {
        let input = format!("{}\n{}", sample_complete_event(), sample_failed_event());
        let parsed = ParsedEvents::from_stdout(&input);
        let first = parsed.command_complete().unwrap();
        assert_eq!(first.status, 0);
        let last = parsed.last_complete().unwrap();
        assert_eq!(last.status, 1);
    }

    #[test]
    fn events_with_tag_no_match() {
        let parsed = ParsedEvents::from_stdout(sample_complete_event());
        let logs = parsed.events_with_tag("nonexistent");
        assert!(logs.is_empty());
    }

    #[test]
    fn empty_events_has_no_error_logs() {
        let parsed = ParsedEvents::from_stdout("");
        assert!(parsed.error_logs().is_empty());
    }
}
