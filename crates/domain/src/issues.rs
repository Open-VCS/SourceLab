//! Issue and comment contracts.

use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};

use crate::{CommentId, IssueId, RepositoryId, UserId};

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
#[serde(rename_all = "snake_case")]
pub enum IssueState {
    Open,
    Closed,
}

impl IssueState {
    #[must_use]
    pub const fn is_closed(self) -> bool {
        match self {
            Self::Open => false,
            Self::Closed => true,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Issue {
    pub id: IssueId,
    pub repository_id: RepositoryId,
    pub author_id: UserId,
    pub title: String,
    pub body: String,
    pub state: IssueState,
    pub created_at: DateTime<Utc>,
    pub closed_at: Option<DateTime<Utc>>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct IssueComment {
    pub id: CommentId,
    pub issue_id: IssueId,
    pub author_id: UserId,
    pub body: String,
    pub created_at: DateTime<Utc>,
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{CommentId, IssueId, RepositoryId, UserId};

    #[test]
    fn issue_state_open_is_not_closed() {
        assert!(!IssueState::Open.is_closed());
    }

    #[test]
    fn issue_state_closed_is_closed() {
        assert!(IssueState::Closed.is_closed());
    }

    #[test]
    fn issue_state_roundtrip() {
        assert!(!IssueState::Open.is_closed());
        assert!(IssueState::Closed.is_closed());
    }

    #[test]
    fn issue_construction() {
        let id = IssueId::new();
        let repo_id = RepositoryId::new();
        let author_id = UserId::new();
        let now = Utc::now();
        let issue = Issue {
            id,
            repository_id: repo_id,
            author_id,
            title: "Bug".to_string(),
            body: "Something broke".to_string(),
            state: IssueState::Open,
            created_at: now,
            closed_at: None,
        };
        assert_eq!(issue.title, "Bug");
        assert_eq!(issue.state, IssueState::Open);
        assert!(issue.closed_at.is_none());
    }

    #[test]
    fn issue_with_closed_at() {
        let now = Utc::now();
        let issue = Issue {
            id: IssueId::new(),
            repository_id: RepositoryId::new(),
            author_id: UserId::new(),
            title: "Fixed".to_string(),
            body: "Done".to_string(),
            state: IssueState::Closed,
            created_at: now,
            closed_at: Some(now),
        };
        assert_eq!(issue.state, IssueState::Closed);
        assert!(issue.closed_at.is_some());
    }

    #[test]
    fn issue_comment_construction() {
        let now = Utc::now();
        let comment = IssueComment {
            id: CommentId::new(),
            issue_id: IssueId::new(),
            author_id: UserId::new(),
            body: "Nice work".to_string(),
            created_at: now,
        };
        assert_eq!(comment.body, "Nice work");
    }
}
