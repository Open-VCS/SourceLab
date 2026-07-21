//! Event collection from Lore's callback system.
//!
//! Lore operations emit events through callbacks. This module provides
//! a collector that captures these events for SourceLab to process.

use lore_revision::interface::LoreEvent;
use std::sync::{Arc, Mutex};

/// A captured event from a Lore operation.
#[derive(Debug, Clone)]
pub struct CapturedEvent {
    /// The type name of the event.
    pub event_type: String,
    /// Optional message payload.
    pub message: Option<String>,
    /// Optional numeric status/code.
    pub status: Option<i32>,
}

/// Collects events emitted by Lore operations.
///
/// This is thread-safe and can be shared across async boundaries.
#[derive(Clone)]
pub struct EventCollector {
    events: Arc<Mutex<Vec<CapturedEvent>>>,
}

impl EventCollector {
    /// Creates a new empty event collector.
    #[must_use]
    pub fn new() -> Self {
        Self {
            events: Arc::new(Mutex::new(Vec::new())),
        }
    }

    /// Creates a callback function that can be passed to Lore operations.
    ///
    /// The returned callback captures events and stores them for later retrieval.
    pub fn callback(&self) -> Option<Box<dyn Fn(&LoreEvent) + Send + Sync>> {
        let collector = self.clone();
        Some(Box::new(move |event: &LoreEvent| {
            let captured = match event {
                LoreEvent::Log { message } => CapturedEvent {
                    event_type: "Log".to_string(),
                    message: Some(message.to_string()),
                    status: None,
                },
                LoreEvent::Error { message } => CapturedEvent {
                    event_type: "Error".to_string(),
                    message: Some(message.to_string()),
                    status: None,
                },
                LoreEvent::Complete { status } => CapturedEvent {
                    event_type: "Complete".to_string(),
                    message: None,
                    status: Some(*status),
                },
                LoreEvent::End => CapturedEvent {
                    event_type: "End".to_string(),
                    message: None,
                    status: None,
                },
                // Repository events
                LoreEvent::RepositoryCreate { .. } => CapturedEvent {
                    event_type: "RepositoryCreate".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryCloneBegin { .. } => CapturedEvent {
                    event_type: "RepositoryCloneBegin".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryCloneProgress { .. } => CapturedEvent {
                    event_type: "RepositoryCloneProgress".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryCloneEnd => CapturedEvent {
                    event_type: "RepositoryCloneEnd".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryStatusRevision { .. } => CapturedEvent {
                    event_type: "RepositoryStatusRevision".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryStatusFile { .. } => CapturedEvent {
                    event_type: "RepositoryStatusFile".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryVerifyStateBegin => CapturedEvent {
                    event_type: "RepositoryVerifyStateBegin".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryVerifyStateEnd { .. } => CapturedEvent {
                    event_type: "RepositoryVerifyStateEnd".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryVerifyFragment { .. } => CapturedEvent {
                    event_type: "RepositoryVerifyFragment".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryDumpBegin => CapturedEvent {
                    event_type: "RepositoryDumpBegin".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryDumpEnd => CapturedEvent {
                    event_type: "RepositoryDumpEnd".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryStateDump { .. } => CapturedEvent {
                    event_type: "RepositoryStateDump".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryStateDumpNode { .. } => CapturedEvent {
                    event_type: "RepositoryStateDumpNode".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryListEntry { .. } => CapturedEvent {
                    event_type: "RepositoryListEntry".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryData { .. } => CapturedEvent {
                    event_type: "RepositoryData".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RepositoryStoreImmutableQuery { .. } => CapturedEvent {
                    event_type: "RepositoryStoreImmutableQuery".to_string(),
                    message: None,
                    status: None,
                },
                // Revision events
                LoreEvent::RevisionHistoryEntry { .. } => CapturedEvent {
                    event_type: "RevisionHistoryEntry".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RevisionInfo { .. } => CapturedEvent {
                    event_type: "RevisionInfo".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RevisionSyncTarget { .. } => CapturedEvent {
                    event_type: "RevisionSyncTarget".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RevisionSyncRevision { .. } => CapturedEvent {
                    event_type: "RevisionSyncRevision".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RevisionSyncProgress { .. } => CapturedEvent {
                    event_type: "RevisionSyncProgress".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::RevisionSyncFile { .. } => CapturedEvent {
                    event_type: "RevisionSyncFile".to_string(),
                    message: None,
                    status: None,
                },
                // File events
                LoreEvent::FileInfo { .. } => CapturedEvent {
                    event_type: "FileInfo".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::FileContent { .. } => CapturedEvent {
                    event_type: "FileContent".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::FileDiff { .. } => CapturedEvent {
                    event_type: "FileDiff".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::FileHistoryEntry { .. } => CapturedEvent {
                    event_type: "FileHistoryEntry".to_string(),
                    message: None,
                    status: None,
                },
                // Tree events
                LoreEvent::TreeEntry { .. } => CapturedEvent {
                    event_type: "TreeEntry".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::TreeBegin { .. } => CapturedEvent {
                    event_type: "TreeBegin".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::TreeEnd { .. } => CapturedEvent {
                    event_type: "TreeEnd".to_string(),
                    message: None,
                    status: None,
                },
                // Branch events
                LoreEvent::BranchCreate { .. } => CapturedEvent {
                    event_type: "BranchCreate".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::BranchListEntry { .. } => CapturedEvent {
                    event_type: "BranchListEntry".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::BranchInfo { .. } => CapturedEvent {
                    event_type: "BranchInfo".to_string(),
                    message: None,
                    status: None,
                },
                // Diff events
                LoreEvent::DiffEntry { .. } => CapturedEvent {
                    event_type: "DiffEntry".to_string(),
                    message: None,
                    status: None,
                },
                // Commit events
                LoreEvent::CommitBegin { .. } => CapturedEvent {
                    event_type: "CommitBegin".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::CommitProgress { .. } => CapturedEvent {
                    event_type: "CommitProgress".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::CommitEnd { .. } => CapturedEvent {
                    event_type: "CommitEnd".to_string(),
                    message: None,
                    status: None,
                },
                // Metadata events
                LoreEvent::MetadataEntry { .. } => CapturedEvent {
                    event_type: "MetadataEntry".to_string(),
                    message: None,
                    status: None,
                },
                // Lock events
                LoreEvent::LockAcquired { .. } => CapturedEvent {
                    event_type: "LockAcquired".to_string(),
                    message: None,
                    status: None,
                },
                LoreEvent::LockReleased { .. } => CapturedEvent {
                    event_type: "LockReleased".to_string(),
                    message: None,
                    status: None,
                },
                // Notification events
                LoreEvent::Notification { .. } => CapturedEvent {
                    event_type: "Notification".to_string(),
                    message: None,
                    status: None,
                },
                // Fragment events
                LoreEvent::FragmentWrite { .. } => CapturedEvent {
                    event_type: "FragmentWrite".to_string(),
                    message: None,
                    status: None,
                },
                // Filter events
                LoreEvent::FilterExclude { .. } => CapturedEvent {
                    event_type: "FilterExclude".to_string(),
                    message: None,
                    status: None,
                },
                // Path events
                LoreEvent::PathIgnore { .. } => CapturedEvent {
                    event_type: "PathIgnore".to_string(),
                    message: None,
                    status: None,
                },
                // Count events
                LoreEvent::RepositoryStatusCount { .. } => CapturedEvent {
                    event_type: "RepositoryStatusCount".to_string(),
                    message: None,
                    status: None,
                },
                // Verify fragment remote
                LoreEvent::RepositoryVerifyFragmentRemote { .. } => CapturedEvent {
                    event_type: "RepositoryVerifyFragmentRemote".to_string(),
                    message: None,
                    status: None,
                },
            };

            if let Ok(mut events) = collector.events.lock() {
                events.push(captured);
            }
        }))
    }

    /// Returns all captured events.
    #[must_use]
    pub fn events(&self) -> Vec<CapturedEvent> {
        self.events
            .lock()
            .map(|events| events.clone())
            .unwrap_or_default()
    }

    /// Returns the completion status from the events, if available.
    #[must_use]
    pub fn completion_status(&self) -> Option<i32> {
        self.events()
            .iter()
            .rev()
            .find_map(|e| {
                if e.event_type == "Complete" {
                    e.status
                } else {
                    None
                }
            })
    }

    /// Clears all captured events.
    pub fn clear(&self) {
        if let Ok(mut events) = self.events.lock() {
            events.clear();
        }
    }

    /// Returns true if any error events were captured.
    #[must_use]
    pub fn has_errors(&self) -> bool {
        self.events()
            .iter()
            .any(|e| e.event_type == "Error")
    }

    /// Returns all error messages from captured events.
    #[must_use]
    pub fn error_messages(&self) -> Vec<String> {
        self.events()
            .iter()
            .filter_map(|e| {
                if e.event_type == "Error" {
                    e.message.clone()
                } else {
                    None
                }
            })
            .collect()
    }
}

impl Default for EventCollector {
    fn default() -> Self {
        Self::new()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn test_event_collector_creation() {
        let collector = EventCollector::new();
        assert!(collector.events().is_empty());
        assert!(collector.completion_status().is_none());
        assert!(!collector.has_errors());
        assert!(collector.error_messages().is_empty());
    }

    #[test]
    fn test_event_collector_default() {
        let collector = EventCollector::default();
        assert!(collector.events().is_empty());
    }

    #[test]
    fn test_event_collector_clear() {
        let collector = EventCollector::new();
        collector.clear();
        assert!(collector.events().is_empty());
    }
}
