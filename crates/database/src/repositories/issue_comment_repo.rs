//! Repository adapter for IssueComment entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_domain::{CommentId, IssueComment, IssueId, UserId};

use crate::entities::issue_comment;
use crate::error::{DbError, Result};
use crate::mapping::issue_comment as comment_map;

/// Repository for IssueComment CRUD operations.
pub struct IssueCommentRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> IssueCommentRepository<'a> {
    /// Create a new IssueCommentRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new comment. Returns the created comment.
    pub async fn create(
        &self,
        issue_id: IssueId,
        author_id: UserId,
        body: &str,
    ) -> Result<IssueComment> {
        let id = CommentId::new();
        let active = comment_map::new_active_model(id, issue_id, author_id, body);
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        comment_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find a comment by ID.
    pub async fn find_by_id(&self, id: CommentId) -> Result<Option<IssueComment>> {
        let model = issue_comment::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                comment_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// List all comments for an issue, ordered by creation date (oldest first).
    pub async fn list_by_issue(&self, issue_id: IssueId) -> Result<Vec<IssueComment>> {
        let models = issue_comment::Entity::find()
            .filter(issue_comment::Column::IssueId.eq(issue_id.as_uuid().to_string()))
            .order_by_asc(issue_comment::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| comment_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// Update a comment's body.
    pub async fn update(&self, id: CommentId, body: &str) -> Result<IssueComment> {
        let model = issue_comment::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("comment {id:?}")))?;

        let mut active: issue_comment::ActiveModel = model.into();
        active.body = Set(body.to_string());
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        comment_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Delete a comment by ID.
    pub async fn delete(&self, id: CommentId) -> Result<()> {
        let result = issue_comment::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("comment {id:?}")));
        }
        Ok(())
    }

    /// Count comments for an issue.
    pub async fn count_by_issue(&self, issue_id: IssueId) -> Result<u64> {
        let count = issue_comment::Entity::find()
            .filter(issue_comment::Column::IssueId.eq(issue_id.as_uuid().to_string()))
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
    }
}
