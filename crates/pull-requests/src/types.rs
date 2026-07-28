//! Pull request domain types.

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};
use utoipa::ToSchema;

use sourcelab_primitives::{PullRequestId, RepositoryId, UserId};

/// State of a pull request.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum PullRequestState {
    Open,
    Merged,
    Closed,
}

/// A pull request.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct PullRequest {
    pub id: PullRequestId,
    pub repository_id: RepositoryId,
    pub title: String,
    pub description: String,
    pub state: PullRequestState,
    pub author_id: UserId,
    pub source_branch: String,
    pub target_branch: String,
    pub created_at: DateTime<Utc>,
    pub updated_at: DateTime<Utc>,
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_primitives::{PullRequestId, RepositoryId, UserId};

    #[test]
    fn pull_request_state_display() {
        assert_eq!(format!("{:?}", PullRequestState::Open), "Open");
        assert_eq!(format!("{:?}", PullRequestState::Merged), "Merged");
        assert_eq!(format!("{:?}", PullRequestState::Closed), "Closed");
    }

    #[test]
    fn pull_request_state_equality() {
        assert_ne!(PullRequestState::Open, PullRequestState::Closed);
        assert_ne!(PullRequestState::Open, PullRequestState::Merged);
        assert_ne!(PullRequestState::Merged, PullRequestState::Closed);
    }

    #[test]
    fn pull_request_construction() {
        let now = Utc::now();
        let pr = PullRequest {
            id: PullRequestId::new(),
            repository_id: RepositoryId::new(),
            title: "Fix bug".to_string(),
            description: "Fixes the thing".to_string(),
            state: PullRequestState::Open,
            author_id: UserId::new(),
            source_branch: "feature/fix".to_string(),
            target_branch: "main".to_string(),
            created_at: now,
            updated_at: now,
        };
        assert_eq!(pr.title, "Fix bug");
        assert_eq!(pr.state, PullRequestState::Open);
    }

    #[test]
    fn pull_request_merged_state() {
        let now = Utc::now();
        let pr = PullRequest {
            id: PullRequestId::new(),
            repository_id: RepositoryId::new(),
            title: "Merged PR".to_string(),
            description: "desc".to_string(),
            state: PullRequestState::Merged,
            author_id: UserId::new(),
            source_branch: "feature".to_string(),
            target_branch: "main".to_string(),
            created_at: now,
            updated_at: now,
        };
        assert_eq!(pr.state, PullRequestState::Merged);
    }
}
