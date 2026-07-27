//! Tree, file, history, and revision browsing operations.

use sourcelab_domain::lore::{
    FileContent, HistoryPage, HistoryQuery, LoreIntegrationError, LoreRevisionId, RepositoryHandle,
    RepositoryPath, Revision, RevisionSelector, TreeEntry, TreeEntryKind, TreeListing,
};
use tracing::warn;

use super::{LoreCliAdapter, MAX_FILE_CONTENT_BYTES};
use crate::events::ParsedEvents;

/// Builds the dump CLI args for a given revision selector.
fn dump_args(selector: &RevisionSelector) -> Vec<&str> {
    match selector {
        RevisionSelector::Branch(_) => vec!["repository", "dump"],
        RevisionSelector::Revision(id) => vec!["repository", "dump", "--revision", id.as_str()],
    }
}

impl LoreCliAdapter {
    pub(crate) async fn tree_impl(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<TreeListing, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_path = self.registry.resolve(&repository).await?;
        let storage_key = repository.repository_id.as_str();
        self.ensure_fresh(&repo_path, storage_key).await?;
        let mut args = dump_args(&selector);

        // For non-root paths, pass --path to filter the dump
        if !path.is_root() {
            args.push("--path");
            args.push(path.as_str());
        }

        let output = self
            .runner
            .run_offline(&repo_path, &args, self.runner.config().operation_timeout)
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        let nodes: Vec<crate::events::RepositoryStateDumpNodeData> = parsed
            .events_with_tag("repositoryStateDumpNode")
            .iter()
            .filter_map(|e| serde_json::from_value(e.data.clone()).ok())
            .collect();

        let entries: Vec<TreeEntry> = nodes
            .iter()
            .filter_map(|node| {
                let kind = if node.mode & 0o040000 != 0 {
                    TreeEntryKind::Directory
                } else {
                    TreeEntryKind::File
                };
                let p = RepositoryPath::parse(&node.name).ok()?;
                Some(TreeEntry { path: p, kind })
            })
            .collect();

        Ok(TreeListing { entries })
    }

    pub(crate) async fn file_impl(
        &self,
        repository: RepositoryHandle,
        _selector: RevisionSelector,
        file_path: RepositoryPath,
    ) -> Result<FileContent, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_path = self.registry.resolve(&repository).await?;
        let tmp_name = format!(".sourcelab-tmp-{}.txt", uuid::Uuid::new_v4());
        let output_abs = repo_path.join(&tmp_name);

        let result = async {
            let output = self
                .runner
                .run_online(
                    &repo_path,
                    &[
                        "file",
                        "write",
                        "--path",
                        file_path.as_str(),
                        "--output",
                        &tmp_name,
                    ],
                    self.runner.config().operation_timeout,
                )
                .await
                .map_err(Self::map_cli_error)?;

            let parsed = ParsedEvents::from_stdout(&output.stdout);
            Self::require_success(output.exit_code, &parsed)?;

            let bytes = tokio::fs::read(&output_abs).await.map_err(|e| {
                warn!("Failed to read output file: {e}");
                LoreIntegrationError::StorageFailure
            })?;
            Ok::<_, LoreIntegrationError>(bytes)
        }
        .await;

        let _ = tokio::fs::remove_file(&output_abs).await;
        let bytes = result?;

        if bytes.len() > MAX_FILE_CONTENT_BYTES {
            return Err(LoreIntegrationError::ResourceLimitExceeded);
        }
        let is_binary = bytes.contains(&0);
        Ok(FileContent { bytes, is_binary })
    }

    pub(crate) async fn history_impl(
        &self,
        repository: RepositoryHandle,
        query: HistoryQuery,
    ) -> Result<HistoryPage, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_path = self.registry.resolve(&repository).await?;
        let storage_key = repository.repository_id.as_str();
        self.ensure_fresh(&repo_path, storage_key).await?;

        // Cursor-based pagination is not empirically supported by lore CLI;
        // if a cursor is provided, we reject rather than silently ignore it.
        if query.cursor.is_some() {
            return Err(LoreIntegrationError::UnsupportedOperation);
        }

        let limit_str = query.limit.to_string();
        let mut args = vec!["history"];
        if query.limit > 0 {
            args.push(&limit_str);
        }

        let output = self
            .runner
            .run_offline(&repo_path, &args, self.runner.config().operation_timeout)
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        let entries: Vec<crate::events::RevisionHistoryEntryData> = parsed
            .events_with_tag("revisionHistoryEntry")
            .iter()
            .filter_map(|e| serde_json::from_value(e.data.clone()).ok())
            .collect();

        let revisions: Vec<Revision> = entries
            .iter()
            .map(|e| Revision {
                id: LoreRevisionId::new(e.revision.clone()),
                summary: String::new(),
            })
            .collect();

        let next_cursor = if revisions.len() == query.limit as usize {
            revisions.last().map(|r| r.id.clone())
        } else {
            None
        };

        Ok(HistoryPage {
            revisions,
            next_cursor,
        })
    }

    pub(crate) async fn revision_impl(
        &self,
        repository: RepositoryHandle,
        selector: RevisionSelector,
    ) -> Result<Revision, LoreIntegrationError> {
        let _permit = self
            .semaphore
            .acquire()
            .await
            .map_err(|_| LoreIntegrationError::RepositoryBusy)?;

        let repo_path = self.registry.resolve(&repository).await?;
        let storage_key = repository.repository_id.as_str();
        self.ensure_fresh(&repo_path, storage_key).await?;
        let args = dump_args(&selector);

        let output = self
            .runner
            .run_offline(&repo_path, &args, self.runner.config().operation_timeout)
            .await
            .map_err(Self::map_cli_error)?;

        let parsed = ParsedEvents::from_stdout(&output.stdout);
        Self::require_success(output.exit_code, &parsed)?;

        let dump_data: crate::events::RepositoryStateDumpData =
            parsed.event_as("repositoryStateDump").ok_or_else(|| {
                warn!("Missing repositoryStateDump event");
                LoreIntegrationError::Internal
            })?;

        Ok(Revision {
            id: LoreRevisionId::new(dump_data.revision),
            summary: String::new(),
        })
    }
}

#[cfg(test)]
mod tests {
    use super::dump_args;
    use sourcelab_domain::lore::{LoreRevisionId, RevisionSelector};

    #[test]
    fn dump_args_for_branch() {
        let selector = RevisionSelector::Branch("main".to_string());
        let args = dump_args(&selector);
        assert_eq!(args, vec!["repository", "dump"]);
    }

    #[test]
    fn dump_args_for_revision() {
        let selector = RevisionSelector::Revision(LoreRevisionId::new("abc123".to_string()));
        let args = dump_args(&selector);
        assert_eq!(args, vec!["repository", "dump", "--revision", "abc123"]);
    }
}
