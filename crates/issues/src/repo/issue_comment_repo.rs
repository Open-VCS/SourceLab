//! Repository adapter for IssueComment entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_database::entities::issue_comment;
use sourcelab_database::error::{DbError, Result};
use sourcelab_primitives::{CommentId, IssueId, UserId};

use crate::mapping::issue_comment as comment_map;
use crate::types::IssueComment;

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

#[cfg(test)]
mod tests {
    use super::*;
    use sea_orm::Set;
    use sourcelab_database::{Database, DatabaseConfig};
    use sourcelab_organisations::OrganisationRepository;
    use sourcelab_primitives::RepositoryStorageId;
    use sourcelab_repositories::{ProjectRepository, RepositoryRepository, RepositoryVisibility};

    use crate::repo::IssueRepository;

    async fn create_test_db() -> Database {
        let config = DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let db = Database::new(config).await.unwrap();
        db.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(db.connection()).await.unwrap();
        db
    }

    async fn seed_issue(db: &Database) -> (IssueId, UserId) {
        let user_id = UserId::new();
        let now = chrono::Utc::now();
        sourcelab_database::entities::user::ActiveModel {
            id: Set(user_id.as_uuid().to_string()),
            username: Set("comment_user".to_string()),
            email: Set("comment@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }
        .insert(db.connection())
        .await
        .unwrap();
        let org_repo = OrganisationRepository::new(db.connection());
        let org = org_repo.create("comment-org", "Comment Org").await.unwrap();
        let proj_repo = ProjectRepository::new(db.connection());
        let proj = proj_repo.create(org.id, "comment-proj", "Comment Proj").await.unwrap();
        let repo_repo = RepositoryRepository::new(db.connection());
        let storage_id = RepositoryStorageId::new();
        let r = repo_repo
            .create(proj.id, storage_id, user_id, "owner", "comment-repo", RepositoryVisibility::Private)
            .await
            .unwrap();
        let issue_repo = IssueRepository::new(db.connection());
        let issue = issue_repo.create(r.id, user_id, "Parent Issue", "Body").await.unwrap();
        (issue.id, user_id)
    }

    #[tokio::test]
    async fn test_create_comment() {
        let db = create_test_db().await;
        let (issue_id, user_id) = seed_issue(&db).await;
        let repo = IssueCommentRepository::new(db.connection());
        let comment = repo.create(issue_id, user_id, "A comment").await.unwrap();
        assert_eq!(comment.body, "A comment");
        assert_eq!(comment.author_id, user_id);
    }

    #[tokio::test]
    async fn test_find_by_id() {
        let db = create_test_db().await;
        let (issue_id, user_id) = seed_issue(&db).await;
        let repo = IssueCommentRepository::new(db.connection());
        let comment = repo.create(issue_id, user_id, "Find me").await.unwrap();
        let found = repo.find_by_id(comment.id).await.unwrap().unwrap();
        assert_eq!(found.body, "Find me");
    }

    #[tokio::test]
    async fn test_find_by_id_not_found() {
        let db = create_test_db().await;
        let repo = IssueCommentRepository::new(db.connection());
        let result = repo.find_by_id(CommentId::new()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_list_by_issue() {
        let db = create_test_db().await;
        let (issue_id, user_id) = seed_issue(&db).await;
        let repo = IssueCommentRepository::new(db.connection());
        repo.create(issue_id, user_id, "C1").await.unwrap();
        repo.create(issue_id, user_id, "C2").await.unwrap();
        let list = repo.list_by_issue(issue_id).await.unwrap();
        assert_eq!(list.len(), 2);
    }

    #[tokio::test]
    async fn test_update_comment() {
        let db = create_test_db().await;
        let (issue_id, user_id) = seed_issue(&db).await;
        let repo = IssueCommentRepository::new(db.connection());
        let comment = repo.create(issue_id, user_id, "Old").await.unwrap();
        let updated = repo.update(comment.id, "New").await.unwrap();
        assert_eq!(updated.body, "New");
    }

    #[tokio::test]
    async fn test_update_comment_not_found() {
        let db = create_test_db().await;
        let repo = IssueCommentRepository::new(db.connection());
        let result = repo.update(CommentId::new(), "Body").await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_delete_comment() {
        let db = create_test_db().await;
        let (issue_id, user_id) = seed_issue(&db).await;
        let repo = IssueCommentRepository::new(db.connection());
        let comment = repo.create(issue_id, user_id, "Del").await.unwrap();
        repo.delete(comment.id).await.unwrap();
        let found = repo.find_by_id(comment.id).await.unwrap();
        assert!(found.is_none());
    }

    #[tokio::test]
    async fn test_delete_comment_not_found() {
        let db = create_test_db().await;
        let repo = IssueCommentRepository::new(db.connection());
        let result = repo.delete(CommentId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_count_by_issue() {
        let db = create_test_db().await;
        let (issue_id, user_id) = seed_issue(&db).await;
        let repo = IssueCommentRepository::new(db.connection());
        assert_eq!(repo.count_by_issue(issue_id).await.unwrap(), 0);
        repo.create(issue_id, user_id, "C").await.unwrap();
        assert_eq!(repo.count_by_issue(issue_id).await.unwrap(), 1);
    }
}
