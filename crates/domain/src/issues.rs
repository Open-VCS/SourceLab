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

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
pub struct Issue {
    #[schema(value_type = String)]
    pub id: IssueId,
    #[schema(value_type = String)]
    pub repository_id: RepositoryId,
    #[schema(value_type = String)]
    pub author_id: UserId,
    pub title: String,
    pub body: String,
    pub state: IssueState,
    #[schema(value_type = String)]
    pub created_at: DateTime<Utc>,
    #[schema(value_type = Option<String>)]
    pub closed_at: Option<DateTime<Utc>>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, utoipa::ToSchema)]
pub struct IssueComment {
    #[schema(value_type = String)]
    pub id: CommentId,
    #[schema(value_type = String)]
    pub issue_id: IssueId,
    #[schema(value_type = String)]
    pub author_id: UserId,
    pub body: String,
    #[schema(value_type = String)]
    pub created_at: DateTime<Utc>,
}
