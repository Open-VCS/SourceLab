//! Issue comment service trait and implementation with permission checks.

use async_trait::async_trait;
use sourcelab_database::Database;
use sourcelab_organisations::{MembershipRepository, Permission};
use sourcelab_primitives::{DomainError, PaginatedResponse, PaginationParams};
use sourcelab_repositories::{ProjectRepository, RepositoryRepository};

use crate::repo::{IssueCommentRepository, IssueRepository};
use crate::types::IssueComment;
use sourcelab_primitives::{CommentId, IssueId, UserId};

// ---------------------------------------------------------------------------
// CommentService trait
// ---------------------------------------------------------------------------

/// Service for issue comment operations.
#[async_trait]
pub trait CommentService: Send + Sync {
    /// Create a new comment on an issue.
    async fn create_comment(
        &self,
        issue_id: IssueId,
        author_id: UserId,
        body: &str,
    ) -> Result<IssueComment, DomainError>;

    /// Get a comment by ID.
    async fn get_comment(&self, id: CommentId) -> Result<IssueComment, DomainError>;

    /// List comments for an issue with pagination.
    async fn list_comments(
        &self,
        issue_id: IssueId,
        params: PaginationParams,
    ) -> Result<PaginatedResponse<IssueComment>, DomainError>;

    /// Update a comment's body.
    async fn update_comment(
        &self,
        id: CommentId,
        body: &str,
    ) -> Result<IssueComment, DomainError>;

    /// Delete a comment.
    async fn delete_comment(&self, id: CommentId) -> Result<(), DomainError>;
}

// ---------------------------------------------------------------------------
// CommentService implementation
// ---------------------------------------------------------------------------

/// Service for issue comment operations with permission checks.
pub struct CommentServiceImpl<'a> {
    db: &'a Database,
}

impl<'a> CommentServiceImpl<'a> {
    /// Create a new CommentServiceImpl.
    pub fn new(db: &'a Database) -> Self {
        Self { db }
    }

    /// Create a new comment on an issue. Caller must have CommentOnIssue permission.
    pub async fn create(
        &self,
        issue_id: IssueId,
        author_id: UserId,
        body: &str,
    ) -> Result<IssueComment, DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        if body.is_empty() {
            return Err(DomainError::InvalidOperation(
                "comment body must not be empty".to_string(),
            ));
        }

        // Get the issue to find its repository
        let issue = issue_repo
            .find_by_id(issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {issue_id:?}")))?;

        // Walk up to check permissions
        let repo = repo_repo
            .find_by_id(issue.repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository {:?}", issue.repository_id))
            })?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, author_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::CommentOnIssue) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to comment on issues".to_string(),
            ));
        }

        comment_repo
            .create(issue_id, author_id, body)
            .await
            .map_err(DomainError::from)
    }

    /// Get a comment by ID. Caller must have ViewRepository permission.
    pub async fn get(
        &self,
        comment_id: CommentId,
        caller_id: UserId,
    ) -> Result<IssueComment, DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let comment = comment_repo
            .find_by_id(comment_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("comment {comment_id:?}")))?;

        let issue = issue_repo
            .find_by_id(comment.issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {:?}", comment.issue_id)))?;

        let repo = repo_repo
            .find_by_id(issue.repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository {:?}", issue.repository_id))
            })?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions".to_string(),
            ));
        }

        Ok(comment)
    }

    /// List comments for an issue. Caller must have ViewRepository permission.
    pub async fn list_by_issue(
        &self,
        issue_id: IssueId,
        caller_id: UserId,
    ) -> Result<Vec<IssueComment>, DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let issue = issue_repo
            .find_by_id(issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {issue_id:?}")))?;

        let repo = repo_repo
            .find_by_id(issue.repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository {:?}", issue.repository_id))
            })?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if !caller_membership.role.allows(Permission::ViewRepository) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions".to_string(),
            ));
        }

        comment_repo
            .list_by_issue(issue_id)
            .await
            .map_err(DomainError::from)
    }

    /// Update a comment's body. Caller must be the author or have AdministerRepository.
    pub async fn update(
        &self,
        comment_id: CommentId,
        body: &str,
        caller_id: UserId,
    ) -> Result<IssueComment, DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        if body.is_empty() {
            return Err(DomainError::InvalidOperation(
                "comment body must not be empty".to_string(),
            ));
        }

        let comment = comment_repo
            .find_by_id(comment_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("comment {comment_id:?}")))?;

        let issue = issue_repo
            .find_by_id(comment.issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {:?}", comment.issue_id)))?;

        let repo = repo_repo
            .find_by_id(issue.repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository {:?}", issue.repository_id))
            })?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        // Only the author or someone with AdministerRepository can update
        if comment.author_id != caller_id
            && !caller_membership
                .role
                .allows(Permission::AdministerRepository)
        {
            return Err(DomainError::PermissionDenied(
                "only the author or an admin can edit comments".to_string(),
            ));
        }

        comment_repo
            .update(comment_id, body)
            .await
            .map_err(DomainError::from)
    }

    /// Delete a comment. Caller must be the author or have AdministerRepository.
    pub async fn delete(
        &self,
        comment_id: CommentId,
        caller_id: UserId,
    ) -> Result<(), DomainError> {
        let conn = self.db.connection();
        let comment_repo = IssueCommentRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let comment = comment_repo
            .find_by_id(comment_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("comment {comment_id:?}")))?;

        let issue = issue_repo
            .find_by_id(comment.issue_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("issue {:?}", comment.issue_id)))?;

        let repo = repo_repo
            .find_by_id(issue.repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::NotFound(format!("repository {:?}", issue.repository_id))
            })?;

        let project = project_repo
            .find_by_id(repo.project_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("project {:?}", repo.project_id)))?;

        let caller_membership = membership_repo
            .find_by_org_and_user(project.organisation_id, caller_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| {
                DomainError::PermissionDenied("not a member of this organisation".to_string())
            })?;

        if comment.author_id != caller_id
            && !caller_membership
                .role
                .allows(Permission::AdministerRepository)
        {
            return Err(DomainError::PermissionDenied(
                "only the author or an admin can delete comments".to_string(),
            ));
        }

        comment_repo
            .delete(comment_id)
            .await
            .map_err(DomainError::from)
    }
}

// ---------------------------------------------------------------------------
// Trait implementation
// ---------------------------------------------------------------------------

#[async_trait]
impl<'a> CommentService for CommentServiceImpl<'a> {
    async fn create_comment(
        &self,
        issue_id: IssueId,
        author_id: UserId,
        body: &str,
    ) -> Result<IssueComment, DomainError> {
        // Delegate to the concrete method — author_id is the caller.
        self.create(issue_id, author_id, body).await
    }

    async fn get_comment(&self, _id: CommentId) -> Result<IssueComment, DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use get() instead".to_string(),
        ))
    }

    async fn list_comments(
        &self,
        _issue_id: IssueId,
        _params: PaginationParams,
    ) -> Result<PaginatedResponse<IssueComment>, DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use list_by_issue() instead"
                .to_string(),
        ))
    }

    async fn update_comment(
        &self,
        _id: CommentId,
        _body: &str,
    ) -> Result<IssueComment, DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use update() instead".to_string(),
        ))
    }

    async fn delete_comment(&self, _id: CommentId) -> Result<(), DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use delete() instead".to_string(),
        ))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use sourcelab_organisations::{MembershipRole, OrganisationRepository};
    use sourcelab_repositories::RepositoryVisibility;
    use sourcelab_users::UserRepository;

    async fn setup_db() -> (Database, UserId, IssueId) {
        let cfg = sourcelab_database::DatabaseConfig {
            url: "sqlite::memory:".to_string(),
            max_connections: 1,
            min_connections: 1,
            ..Default::default()
        };
        let database = Database::new(cfg).await.unwrap();
        database.apply_sqlite_pragmas().await.unwrap();
        sourcelab_migration::run_migrations(database.connection())
            .await
            .unwrap();
        let repo = UserRepository::new(database.connection());
        let user = repo
            .create("comuser", "com@test.com", "hash")
            .await
            .unwrap();
        let org_repo = OrganisationRepository::new(database.connection());
        let org = org_repo.create("com-org", "Comment Org").await.unwrap();
        let mship = MembershipRepository::new(database.connection());
        mship.create(org.id, user.id, MembershipRole::Owner)
            .await
            .unwrap();
        let proj = ProjectRepository::new(database.connection());
        let project = proj
            .create(org.id, "com-proj", "Com Project")
            .await
            .unwrap();
        let storage_id = sourcelab_primitives::RepositoryStorageId::new();
        let rrepo = RepositoryRepository::new(database.connection());
        let repo = rrepo
            .create(
                project.id,
                storage_id,
                user.id,
                "comuser",
                "com-repo",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();
        let irepo = IssueRepository::new(database.connection());
        let issue = irepo
            .create(repo.id, user.id, "Test Issue", "Body")
            .await
            .unwrap();
        (database, user.id, issue.id)
    }

    #[tokio::test]
    async fn test_create_comment() {
        let (db, uid, iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        let c = svc.create(iid, uid, "A comment").await.unwrap();
        assert_eq!(c.body, "A comment");
    }

    #[tokio::test]
    async fn test_get_comment() {
        let (db, uid, iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        let c = svc.create(iid, uid, "Get me").await.unwrap();
        let got = svc.get(c.id, uid).await.unwrap();
        assert_eq!(got.id, c.id);
    }

    #[tokio::test]
    async fn test_list_by_issue() {
        let (db, uid, iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        svc.create(iid, uid, "C1").await.unwrap();
        svc.create(iid, uid, "C2").await.unwrap();
        let comments = svc.list_by_issue(iid, uid).await.unwrap();
        assert_eq!(comments.len(), 2);
    }

    #[tokio::test]
    async fn test_update_comment() {
        let (db, uid, iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        let c = svc.create(iid, uid, "Original").await.unwrap();
        let upd = svc.update(c.id, "Updated", uid).await.unwrap();
        assert_eq!(upd.body, "Updated");
    }

    #[tokio::test]
    async fn test_delete_comment() {
        let (db, uid, iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        let c = svc.create(iid, uid, "Delete me").await.unwrap();
        svc.delete(c.id, uid).await.unwrap();
        assert!(svc.get(c.id, uid).await.is_err());
    }

    #[tokio::test]
    async fn test_empty_body_rejected() {
        let (db, uid, iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        assert!(svc.create(iid, uid, "").await.is_err());
    }

    #[tokio::test]
    async fn test_create_comment_non_existent_issue() {
        let (db, uid, _iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        let fake_id =
            IssueId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.create(fake_id, uid, "Body").await;
        assert!(result.is_err());
        assert!(matches!(result.unwrap_err(), DomainError::NotFound(_)));
    }

    #[tokio::test]
    async fn test_get_comment_non_existent() {
        let (db, uid, _iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        let fake_id =
            CommentId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.get(fake_id, uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_update_comment_empty_body() {
        let (db, uid, iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        let c = svc.create(iid, uid, "Original").await.unwrap();
        let result = svc.update(c.id, "", uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_update_comment_non_existent() {
        let (db, uid, _iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        let fake_id =
            CommentId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.update(fake_id, "Body", uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_delete_comment_non_existent() {
        let (db, uid, _iid) = setup_db().await;
        let svc = CommentServiceImpl::new(&db);
        let fake_id =
            CommentId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.delete(fake_id, uid).await;
        assert!(result.is_err());
    }
}
