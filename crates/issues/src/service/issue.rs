//! Issue service trait and implementation with permission checks.

use async_trait::async_trait;
use sourcelab_database::Database;
use sourcelab_organisations::{MembershipRepository, Permission};
use sourcelab_primitives::{
    DomainError, IssueFilterParams, PaginatedResponse,
};
use sourcelab_repositories::{ProjectRepository, RepositoryRepository};

use crate::repo::IssueRepository;
use crate::types::{Issue, IssueState};
use sourcelab_primitives::{IssueId, RepositoryId, UserId};

// ---------------------------------------------------------------------------
// IssueService trait
// ---------------------------------------------------------------------------

/// Service for issue operations.
#[async_trait]
pub trait IssueService: Send + Sync {
    /// Create a new issue.
    async fn create_issue(
        &self,
        repository_id: RepositoryId,
        author_id: UserId,
        title: &str,
        body: &str,
    ) -> Result<Issue, DomainError>;

    /// Get an issue by ID.
    async fn get_issue(&self, id: IssueId) -> Result<Issue, DomainError>;

    /// List issues for a repository with pagination and optional state filter.
    async fn list_issues(
        &self,
        repository_id: RepositoryId,
        params: IssueFilterParams,
    ) -> Result<PaginatedResponse<Issue>, DomainError>;

    /// Update an issue's title, body, and state.
    async fn update_issue(
        &self,
        id: IssueId,
        title: &str,
        body: &str,
        state: IssueState,
    ) -> Result<Issue, DomainError>;

    /// Close an issue.
    async fn close_issue(&self, id: IssueId) -> Result<Issue, DomainError>;

    /// Delete an issue.
    async fn delete_issue(&self, id: IssueId) -> Result<(), DomainError>;
}

// ---------------------------------------------------------------------------
// IssueService implementation
// ---------------------------------------------------------------------------

/// Service for issue operations with permission checks.
pub struct IssueServiceImpl<'a> {
    db: &'a Database,
}

impl<'a> IssueServiceImpl<'a> {
    /// Create a new IssueServiceImpl.
    pub fn new(db: &'a Database) -> Self {
        Self { db }
    }

    /// Create a new issue. Caller must have CreateIssue permission.
    pub async fn create(
        &self,
        repository_id: RepositoryId,
        author_id: UserId,
        title: &str,
        body: &str,
    ) -> Result<Issue, DomainError> {
        let conn = self.db.connection();
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);
        let issue_repo = IssueRepository::new(conn);

        if title.is_empty() || title.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "title must be between 1 and 255 characters".to_string(),
            ));
        }

        // Get the repository to find its org
        let repo = repo_repo
            .find_by_id(repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repository_id:?}")))?;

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

        if !caller_membership.role.allows(Permission::CreateIssue) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to create issues".to_string(),
            ));
        }

        issue_repo
            .create(repository_id, author_id, title, body)
            .await
            .map_err(DomainError::from)
    }

    /// Get an issue by ID. Caller must have ViewRepository permission on the parent repo.
    pub async fn get(
        &self,
        issue_id: IssueId,
        caller_id: UserId,
    ) -> Result<Issue, DomainError> {
        let conn = self.db.connection();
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

        Ok(issue)
    }

    /// List issues for a repository. Caller must have ViewRepository permission.
    pub async fn list_by_repository(
        &self,
        repository_id: RepositoryId,
        state_filter: Option<IssueState>,
        caller_id: UserId,
    ) -> Result<Vec<Issue>, DomainError> {
        let conn = self.db.connection();
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        let repo = repo_repo
            .find_by_id(repository_id)
            .await
            .map_err(DomainError::from)?
            .ok_or_else(|| DomainError::NotFound(format!("repository {repository_id:?}")))?;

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

        match state_filter {
            Some(state) => issue_repo
                .list_by_repository_and_state(repository_id, state)
                .await
                .map_err(DomainError::from),
            None => issue_repo
                .list_by_repository(repository_id)
                .await
                .map_err(DomainError::from),
        }
    }

    /// Update an issue. Caller must have ViewRepository permission (reporter role).
    pub async fn update(
        &self,
        issue_id: IssueId,
        title: &str,
        body: &str,
        state: IssueState,
        caller_id: UserId,
    ) -> Result<Issue, DomainError> {
        let conn = self.db.connection();
        let issue_repo = IssueRepository::new(conn);
        let repo_repo = RepositoryRepository::new(conn);
        let project_repo = ProjectRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);

        if title.is_empty() || title.len() > 255 {
            return Err(DomainError::InvalidOperation(
                "title must be between 1 and 255 characters".to_string(),
            ));
        }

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

        if !caller_membership.role.allows(Permission::CommentOnIssue) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to update issues".to_string(),
            ));
        }

        issue_repo
            .update(issue_id, title, body, state)
            .await
            .map_err(DomainError::from)
    }

    /// Close an issue. Caller must have ViewRepository permission.
    pub async fn close(
        &self,
        issue_id: IssueId,
        caller_id: UserId,
    ) -> Result<Issue, DomainError> {
        let conn = self.db.connection();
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

        if !caller_membership.role.allows(Permission::CommentOnIssue) {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to close issues".to_string(),
            ));
        }

        issue_repo.close(issue_id).await.map_err(DomainError::from)
    }

    /// Delete an issue. Caller must have AdministerRepository permission.
    pub async fn delete(
        &self,
        issue_id: IssueId,
        caller_id: UserId,
    ) -> Result<(), DomainError> {
        let conn = self.db.connection();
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

        if !caller_membership
            .role
            .allows(Permission::AdministerRepository)
        {
            return Err(DomainError::PermissionDenied(
                "insufficient permissions to delete issues".to_string(),
            ));
        }

        issue_repo.delete(issue_id).await.map_err(DomainError::from)
    }

    /// List all issues the user has access to across their repositories.
    pub async fn list_for_user(&self, caller_id: UserId) -> Result<Vec<Issue>, DomainError> {
        let conn = self.db.connection();
        let issue_repo = IssueRepository::new(conn);
        let membership_repo = MembershipRepository::new(conn);
        let memberships = membership_repo
            .list_by_user(caller_id)
            .await
            .map_err(DomainError::from)?;

        let mut all_issues = Vec::new();
        for mship in &memberships {
            let projects = ProjectRepository::new(conn)
                .list_by_organisation(mship.organisation_id)
                .await
                .map_err(DomainError::from)?;
            for project in &projects {
                let repos = RepositoryRepository::new(conn)
                    .list_by_project(project.id)
                    .await
                    .map_err(DomainError::from)?;
                for repo in &repos {
                    let issues = issue_repo
                        .list_by_repository(repo.id)
                        .await
                        .map_err(DomainError::from)?;
                    all_issues.extend(issues);
                }
            }
        }

        all_issues.sort_by_key(|b| std::cmp::Reverse(b.created_at));
        Ok(all_issues)
    }
}

// ---------------------------------------------------------------------------
// Trait implementation
// ---------------------------------------------------------------------------

#[async_trait]
impl<'a> IssueService for IssueServiceImpl<'a> {
    async fn create_issue(
        &self,
        repository_id: RepositoryId,
        author_id: UserId,
        title: &str,
        body: &str,
    ) -> Result<Issue, DomainError> {
        // Delegate to the concrete method — author_id is the caller.
        self.create(repository_id, author_id, title, body).await
    }

    async fn get_issue(&self, _id: IssueId) -> Result<Issue, DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use get() instead".to_string(),
        ))
    }

    async fn list_issues(
        &self,
        _repository_id: RepositoryId,
        _params: IssueFilterParams,
    ) -> Result<PaginatedResponse<Issue>, DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use list_by_repository() instead"
                .to_string(),
        ))
    }

    async fn update_issue(
        &self,
        _id: IssueId,
        _title: &str,
        _body: &str,
        _state: IssueState,
    ) -> Result<Issue, DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use update() instead".to_string(),
        ))
    }

    async fn close_issue(&self, _id: IssueId) -> Result<Issue, DomainError> {
        Err(DomainError::PermissionDenied(
            "direct trait call requires authenticated caller; use close() instead".to_string(),
        ))
    }

    async fn delete_issue(&self, _id: IssueId) -> Result<(), DomainError> {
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

    async fn setup_db() -> (Database, UserId, RepositoryId) {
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
            .create("issueusr", "issue@test.com", "hash")
            .await
            .unwrap();
        let org_repo = OrganisationRepository::new(database.connection());
        let org = org_repo.create("issue-org", "Issue Org").await.unwrap();
        let mship = MembershipRepository::new(database.connection());
        mship.create(org.id, user.id, MembershipRole::Owner)
            .await
            .unwrap();
        let proj_repo = ProjectRepository::new(database.connection());
        let project = proj_repo
            .create(org.id, "issue-proj", "Issue Project")
            .await
            .unwrap();
        let storage_id = sourcelab_primitives::RepositoryStorageId::new();
        let repo_repo = RepositoryRepository::new(database.connection());
        let repo = repo_repo
            .create(
                project.id,
                storage_id,
                user.id,
                "issueusr",
                "issue-repo",
                RepositoryVisibility::Private,
            )
            .await
            .unwrap();
        (database, user.id, repo.id)
    }

    #[tokio::test]
    async fn test_create_issue() {
        let (db, uid, rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        let issue = svc.create(rid, uid, "Test Issue", "Test body").await.unwrap();
        assert_eq!(issue.title, "Test Issue");
        assert_eq!(issue.state, IssueState::Open);
    }

    #[tokio::test]
    async fn test_get_issue() {
        let (db, uid, rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        let issue = svc.create(rid, uid, "Get Me", "Body").await.unwrap();
        let got = svc.get(issue.id, uid).await.unwrap();
        assert_eq!(got.id, issue.id);
    }

    #[tokio::test]
    async fn test_list_by_repository() {
        let (db, uid, rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        svc.create(rid, uid, "I1", "B1").await.unwrap();
        svc.create(rid, uid, "I2", "B2").await.unwrap();
        let issues = svc.list_by_repository(rid, None, uid).await.unwrap();
        assert_eq!(issues.len(), 2);
    }

    #[tokio::test]
    async fn test_close_issue() {
        let (db, uid, rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        let issue = svc.create(rid, uid, "Close Me", "Body").await.unwrap();
        let closed = svc.close(issue.id, uid).await.unwrap();
        assert_eq!(closed.state, IssueState::Closed);
    }

    #[tokio::test]
    async fn test_update_issue() {
        let (db, uid, rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        let issue = svc.create(rid, uid, "Orig Title", "Orig body").await.unwrap();
        let upd = svc
            .update(issue.id, "New Title", "New body", IssueState::Closed, uid)
            .await
            .unwrap();
        assert_eq!(upd.title, "New Title");
        assert_eq!(upd.state, IssueState::Closed);
    }

    #[tokio::test]
    async fn test_delete_issue() {
        let (db, uid, rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        let issue = svc.create(rid, uid, "Delete Me", "Body").await.unwrap();
        svc.delete(issue.id, uid).await.unwrap();
        assert!(svc.get(issue.id, uid).await.is_err());
    }

    #[tokio::test]
    async fn test_list_for_user() {
        let (db, uid, rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        svc.create(rid, uid, "My Issue", "Body").await.unwrap();
        let issues = svc.list_for_user(uid).await.unwrap();
        assert_eq!(issues.len(), 1);
    }

    #[tokio::test]
    async fn test_invalid_empty_title() {
        let (db, uid, rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        assert!(svc.create(rid, uid, "", "Body").await.is_err());
    }

    #[tokio::test]
    async fn test_close_non_existent_issue() {
        let (db, uid, _rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        let fake_id =
            IssueId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.close(fake_id, uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_update_non_existent_issue() {
        let (db, uid, _rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        let fake_id =
            IssueId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc
            .update(fake_id, "Title", "Body", IssueState::Open, uid)
            .await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_delete_non_existent_issue() {
        let (db, uid, _rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        let fake_id =
            IssueId::from_uuid(uuid::Uuid::parse_str("00000000-0000-0000-0000-000000009999").unwrap());
        let result = svc.delete(fake_id, uid).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_too_long_title_rejected() {
        let (db, uid, rid) = setup_db().await;
        let svc = IssueServiceImpl::new(&db);
        let long_title = "a".repeat(256);
        let result = svc.create(rid, uid, &long_title, "Body").await;
        assert!(result.is_err());
    }
}
