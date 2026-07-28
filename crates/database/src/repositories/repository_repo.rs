//! Repository adapter for Repository entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, ConnectionTrait, DatabaseConnection, EntityTrait,
    PaginatorTrait, QueryFilter, QueryOrder, Set,
};
use sea_query::{Alias, Expr, ExprTrait, Query};
use sourcelab_domain::{
    CollaboratorRole, LoreRepositoryId, Repository, RepositoryCollaborator,
    RepositoryProvisioningState, RepositoryVisibility,
    };
use sourcelab_primitives::{ProjectId, RepositoryCollaboratorId, RepositoryId, RepositoryStorageId, UserId};

use crate::entities::repository;
use crate::entities::repository_collaborator;
use crate::error::{DbError, Result};
use crate::mapping::repository as repo_map;
use crate::mapping::repository_collaborator as repo_collab_map;

/// Repository for Repository CRUD operations.
pub struct RepositoryRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> RepositoryRepository<'a> {
    /// Create a new RepositoryRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new repository. Returns the created repository.
    pub async fn create(
        &self,
        project_id: ProjectId,
        storage_id: RepositoryStorageId,
        owner_id: UserId,
        owner: &str,
        slug: &str,
        visibility: RepositoryVisibility,
    ) -> Result<Repository> {
        let id = RepositoryId::new();
        let active = repo_map::new_active_model(
            id, project_id, storage_id, owner_id, owner, slug, visibility,
        );
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        repo_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find a repository by ID.
    pub async fn find_by_id(&self, id: RepositoryId) -> Result<Option<Repository>> {
        let model = repository::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                repo_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find a repository by storage ID.
    pub async fn find_by_storage_id(
        &self,
        storage_id: RepositoryStorageId,
    ) -> Result<Option<Repository>> {
        let model = repository::Entity::find()
            .filter(repository::Column::StorageId.eq(storage_id.as_uuid().to_string()))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                repo_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find a repository by project and slug.
    pub async fn find_by_project_and_slug(
        &self,
        project_id: ProjectId,
        slug: &str,
    ) -> Result<Option<Repository>> {
        let model = repository::Entity::find()
            .filter(repository::Column::ProjectId.eq(project_id.as_uuid().to_string()))
            .filter(repository::Column::Slug.eq(slug))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                repo_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// List all repositories for a project, ordered by slug.
    pub async fn list_by_project(&self, project_id: ProjectId) -> Result<Vec<Repository>> {
        let models = repository::Entity::find()
            .filter(repository::Column::ProjectId.eq(project_id.as_uuid().to_string()))
            .order_by_asc(repository::Column::Slug)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| repo_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// List all repositories the user has access to via organisation memberships.
    pub async fn list_by_user(&self, user_id: UserId) -> Result<Vec<Repository>> {
        let membership_repo = crate::repositories::MembershipRepository::new(self.db);
        let memberships = membership_repo.list_by_user(user_id).await?;

        let org_ids: Vec<sourcelab_domain::OrganisationId> =
            memberships.iter().map(|m| m.organisation_id).collect();

        let project_repo = crate::repositories::ProjectRepository::new(self.db);
        let mut all_repos = Vec::new();

        for org_id in &org_ids {
            let projects = project_repo.list_by_organisation(*org_id).await?;
            for project in projects {
                let repos = self.list_by_project(project.id).await?;
                all_repos.extend(repos);
            }
        }

        Ok(all_repos)
    }

    /// Update a repository's slug and visibility.
    pub async fn update(
        &self,
        id: RepositoryId,
        slug: &str,
        visibility: RepositoryVisibility,
    ) -> Result<Repository> {
        let model = repository::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("repository {id:?}")))?;

        let mut active: repository::ActiveModel = model.into();
        active.slug = Set(slug.to_string());
        active.visibility = Set(repo_map::visibility_to_string(visibility));
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        repo_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Delete a repository by ID.
    pub async fn delete(&self, id: RepositoryId) -> Result<()> {
        let result = repository::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("repository {id:?}")));
        }
        Ok(())
    }

    /// Count repositories in a project.
    pub async fn count_by_project(&self, project_id: ProjectId) -> Result<u64> {
        let count = repository::Entity::find()
            .filter(repository::Column::ProjectId.eq(project_id.as_uuid().to_string()))
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
    }
    pub async fn find_by_lore_remote_name(&self, remote_name: &str) -> Result<Option<Repository>> {
        let model = repository::Entity::find()
            .filter(repository::Column::LoreRemoteName.eq(remote_name))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                repo_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find a repository by its Lore repository ID.
    pub async fn find_by_lore_repository_id(&self, lore_id: &str) -> Result<Option<Repository>> {
        let model = repository::Entity::find()
            .filter(repository::Column::LoreRepositoryId.eq(lore_id))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                repo_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Atomically transition a repository's provisioning state.
    ///
    /// A single conditional UPDATE `SET provisioning_state = to`
    /// `WHERE id = ? AND provisioning_state = from` ensures no TOCTOU race.
    /// Returns `Err(Conflict)` when the row exists but its state has changed.
    pub async fn transition_provisioning_state(
        &self,
        id: RepositoryId,
        from: RepositoryProvisioningState,
        to: RepositoryProvisioningState,
    ) -> Result<Repository> {
        // Validate the transition is legal at the domain level.
        from.transition_to(to).map_err(|current| {
            DbError::Internal(format!(
                "illegal transition: {} -> {}",
                current.as_str(),
                to.as_str()
            ))
        })?;

        // Single atomic conditional UPDATE.
        let update = Query::update()
            .table(Alias::new("repositories"))
            .value(Alias::new("provisioning_state"), to.as_str())
            .and_where(Expr::col(Alias::new("id")).equals(id.as_uuid().to_string()))
            .and_where(Expr::col(Alias::new("provisioning_state")).equals(from.as_str()))
            .to_owned();

        let result = self.db.execute(&update).await.map_err(DbError::from)?;

        if result.rows_affected() == 0 {
            // Distinguish not-found from stale-state.
            let existing = repository::Entity::find_by_id(id.as_uuid().to_string())
                .one(self.db)
                .await
                .map_err(DbError::from)?;

            return match existing {
                None => Err(DbError::NotFound(format!("repository {id:?}"))),
                Some(_) => Err(DbError::Conflict(
                    "stale transition: repository state has changed since read".into(),
                )),
            };
        }

        // Fetch and return the updated repository.
        let model = repository::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("repository {id:?}")))?;

        repo_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Atomically set the opaque Lore repository ID and transition to active.
    ///
    /// A single conditional UPDATE `SET lore_repository_id = ?,
    /// provisioning_state = 'active' WHERE id = ? AND
    /// provisioning_state = 'provisioning'` ensures no TOCTOU race.
    /// Returns `Err(Conflict)` when the row exists but is not in provisioning state.
    pub async fn set_lore_repository_id(
        &self,
        id: RepositoryId,
        lore_id: LoreRepositoryId,
    ) -> Result<Repository> {
        // Single atomic conditional UPDATE: only succeeds from provisioning state.
        let update = Query::update()
            .table(Alias::new("repositories"))
            .value(Alias::new("lore_repository_id"), lore_id.as_str())
            .value(
                Alias::new("provisioning_state"),
                RepositoryProvisioningState::Active.as_str(),
            )
            .and_where(Expr::col(Alias::new("id")).equals(id.as_uuid().to_string()))
            .and_where(
                Expr::col(Alias::new("provisioning_state"))
                    .equals(RepositoryProvisioningState::Provisioning.as_str()),
            )
            .to_owned();

        let result = self.db.execute(&update).await.map_err(DbError::from)?;

        if result.rows_affected() == 0 {
            // Distinguish not-found from invalid-state.
            let existing = repository::Entity::find_by_id(id.as_uuid().to_string())
                .one(self.db)
                .await
                .map_err(DbError::from)?;

            return match existing {
                None => Err(DbError::NotFound(format!("repository {id:?}"))),
                Some(model) => {
                    let state =
                        RepositoryProvisioningState::from_database_str(&model.provisioning_state)
                            .map_err(|e| {
                            DbError::Internal(format!("corrupt provisioning state: {e}"))
                        })?;
                    Err(DbError::Conflict(format!(
                        "cannot set lore id from state {}",
                        state.as_str()
                    )))
                }
            };
        }

        // Fetch and return the updated repository.
        let model = repository::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("repository {id:?}")))?;

        repo_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Add a collaborator to a repository.
    ///
    /// # Errors
    ///
    /// Returns `Err(DbError::Conflict)` if the user is already a collaborator.
    pub async fn add_collaborator(
        &self,
        repository_id: RepositoryId,
        user_id: UserId,
        role: CollaboratorRole,
    ) -> Result<RepositoryCollaborator> {
        // Check for duplicate before inserting.
        let existing = self.find_collaborator(repository_id, user_id).await?;
        if existing.is_some() {
            return Err(DbError::Conflict(
                "user is already a collaborator on this repository".to_string(),
            ));
        }

        let id = RepositoryCollaboratorId::new();
        let active = repo_collab_map::new_active_model(id, repository_id, user_id, role);
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        repo_collab_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Remove a collaborator from a repository.
    ///
    /// # Errors
    ///
    /// Returns `Err(DbError::NotFound)` if the collaborator does not exist.
    pub async fn remove_collaborator(
        &self,
        repository_id: RepositoryId,
        user_id: UserId,
    ) -> Result<()> {
        let collab = self
            .find_collaborator(repository_id, user_id)
            .await?
            .ok_or_else(|| {
                DbError::NotFound(format!(
                    "collaborator for repository {repository_id:?} and user {user_id:?}",
                ))
            })?;

        repository_collaborator::Entity::delete_by_id(collab.id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(())
    }

    /// List all collaborators for a repository, ordered by creation date.
    pub async fn list_collaborators(
        &self,
        repository_id: RepositoryId,
    ) -> Result<Vec<RepositoryCollaborator>> {
        let models = repository_collaborator::Entity::find()
            .filter(
                repository_collaborator::Column::RepositoryId
                    .eq(repository_id.as_uuid().to_string()),
            )
            .order_by_asc(repository_collaborator::Column::CreatedAt)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| repo_collab_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// Check whether a user has at least the given collaborator role on a
    /// repository.
    ///
    /// The repository owner always passes this check regardless of explicit
    /// collaborators.
    ///
    /// # Errors
    ///
    /// Returns `Err(DbError::NotFound)` if the repository does not exist.
    pub async fn has_collaborator_with_permission(
        &self,
        repository_id: RepositoryId,
        user_id: UserId,
        minimum_role: CollaboratorRole,
    ) -> Result<bool> {
        // Owner always has full access.
        let repo = self
            .find_by_id(repository_id)
            .await?
            .ok_or_else(|| DbError::NotFound(format!("repository {repository_id:?}")))?;

        if repo.owner_id == user_id {
            return Ok(true);
        }

        let collab = self.find_collaborator(repository_id, user_id).await?;
        Ok(match collab {
            Some(c) => repo_collab_map::role_satisfies(c.role, minimum_role),
            None => false,
        })
    }

    // ------------------------------------------------------------------
    // Internal helpers
    // ------------------------------------------------------------------

    /// Find a collaborator by repository and user.
    async fn find_collaborator(
        &self,
        repository_id: RepositoryId,
        user_id: UserId,
    ) -> Result<Option<RepositoryCollaborator>> {
        let model = repository_collaborator::Entity::find()
            .filter(
                repository_collaborator::Column::RepositoryId
                    .eq(repository_id.as_uuid().to_string()),
            )
            .filter(repository_collaborator::Column::UserId.eq(user_id.as_uuid().to_string()))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                repo_collab_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{Database, DatabaseConfig};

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

    async fn seed_org_project(db: &Database) -> (sourcelab_domain::OrganisationId, ProjectId, UserId) {
        let user_id = UserId::new();
        let now = chrono::Utc::now();
        crate::entities::user::ActiveModel {
            id: Set(user_id.as_uuid().to_string()),
            username: Set("repo_owner".to_string()),
            email: Set("owner@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        let org_repo = crate::OrganisationRepository::new(db.connection());
        let org = org_repo.create("repo-org", "Repo Org").await.unwrap();
        let proj_repo = crate::ProjectRepository::new(db.connection());
        let proj = proj_repo.create(org.id, "repo-proj", "Repo Proj").await.unwrap();
        (org.id, proj.id, user_id)
    }

    fn make_storage_id() -> RepositoryStorageId {
        RepositoryStorageId::new()
    }

    #[tokio::test]
    async fn test_create_repository() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let storage_id = make_storage_id();
        let r = repo.create(proj_id, storage_id, user_id, "owner", "my-repo", RepositoryVisibility::Private).await.unwrap();
        assert_eq!(r.slug, "my-repo");
        assert_eq!(r.owner_id, user_id);
        assert_eq!(r.visibility, RepositoryVisibility::Private);
        assert_eq!(r.provisioning_state, RepositoryProvisioningState::Provisioning);
        assert!(r.lore_repository_id.is_none());
        assert!(r.lore_remote_name.contains("/"));
    }

    #[tokio::test]
    async fn test_find_by_id() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let storage_id = make_storage_id();
        let r = repo.create(proj_id, storage_id, user_id, "o", "find-by-id", RepositoryVisibility::Public).await.unwrap();
        let found = repo.find_by_id(r.id).await.unwrap().unwrap();
        assert_eq!(found.id, r.id);
        assert_eq!(found.slug, "find-by-id");
    }

    #[tokio::test]
    async fn test_find_by_id_not_found() {
        let db = create_test_db().await;
        let repo = RepositoryRepository::new(db.connection());
        let result = repo.find_by_id(RepositoryId::new()).await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_by_storage_id() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let storage_id = make_storage_id();
        repo.create(proj_id, storage_id, user_id, "o", "by-sid", RepositoryVisibility::Private).await.unwrap();
        let found = repo.find_by_storage_id(storage_id).await.unwrap().unwrap();
        assert_eq!(found.slug, "by-sid");
    }

    #[tokio::test]
    async fn test_find_by_project_and_slug() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let storage_id = make_storage_id();
        repo.create(proj_id, storage_id, user_id, "o", "slug-test", RepositoryVisibility::Private).await.unwrap();
        let found = repo.find_by_project_and_slug(proj_id, "slug-test").await.unwrap().unwrap();
        assert_eq!(found.slug, "slug-test");
    }

    #[tokio::test]
    async fn test_list_by_project() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        repo.create(proj_id, make_storage_id(), user_id, "o", "r1", RepositoryVisibility::Private).await.unwrap();
        repo.create(proj_id, make_storage_id(), user_id, "o", "r2", RepositoryVisibility::Private).await.unwrap();
        let list = repo.list_by_project(proj_id).await.unwrap();
        assert_eq!(list.len(), 2);
    }

    #[tokio::test]
    async fn test_update_repository() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "old", RepositoryVisibility::Private).await.unwrap();
        let updated = repo.update(r.id, "new-slug", RepositoryVisibility::Public).await.unwrap();
        assert_eq!(updated.slug, "new-slug");
        assert_eq!(updated.visibility, RepositoryVisibility::Public);
    }

    #[tokio::test]
    async fn test_delete_repository() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "del", RepositoryVisibility::Private).await.unwrap();
        repo.delete(r.id).await.unwrap();
        let found = repo.find_by_id(r.id).await.unwrap();
        assert!(found.is_none());
    }

    #[tokio::test]
    async fn test_delete_repository_not_found() {
        let db = create_test_db().await;
        let repo = RepositoryRepository::new(db.connection());
        let result = repo.delete(RepositoryId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_count_by_project() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        assert_eq!(repo.count_by_project(proj_id).await.unwrap(), 0);
        repo.create(proj_id, make_storage_id(), user_id, "o", "c1", RepositoryVisibility::Private).await.unwrap();
        assert_eq!(repo.count_by_project(proj_id).await.unwrap(), 1);
    }

    #[tokio::test]
    async fn test_find_by_lore_remote_name() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "owner", "lore-test", RepositoryVisibility::Private).await.unwrap();
        let found = repo.find_by_lore_remote_name(&r.lore_remote_name).await.unwrap().unwrap();
        assert_eq!(found.id, r.id);
    }

    #[tokio::test]
    async fn test_find_by_lore_remote_name_not_found() {
        let db = create_test_db().await;
        let repo = RepositoryRepository::new(db.connection());
        let result = repo.find_by_lore_remote_name("nonexistent/nonexistent").await.unwrap();
        assert!(result.is_none());
    }

    #[tokio::test]
    async fn test_find_by_lore_repository_id() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "lore-id-test", RepositoryVisibility::Private).await.unwrap();
        let lore_id = LoreRepositoryId::new("test-lore-id".to_string());
        repo.set_lore_repository_id(r.id, lore_id.clone()).await.unwrap();
        let found = repo.find_by_lore_repository_id("test-lore-id").await.unwrap().unwrap();
        assert_eq!(found.id, r.id);
    }

    #[tokio::test]
    async fn test_transition_provisioning_state() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "trans", RepositoryVisibility::Private).await.unwrap();
        let r = repo.transition_provisioning_state(r.id, RepositoryProvisioningState::Provisioning, RepositoryProvisioningState::Active).await.unwrap();
        assert_eq!(r.provisioning_state, RepositoryProvisioningState::Active);
    }

    #[tokio::test]
    async fn test_transition_provisioning_state_conflict() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "trans-conflict", RepositoryVisibility::Private).await.unwrap();
        // Wrong from-state should fail
        let result = repo.transition_provisioning_state(r.id, RepositoryProvisioningState::Active, RepositoryProvisioningState::Failed).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_set_lore_repository_id() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "set-lore", RepositoryVisibility::Private).await.unwrap();
        let lore_id = LoreRepositoryId::new("my-lore-id".to_string());
        let r = repo.set_lore_repository_id(r.id, lore_id.clone()).await.unwrap();
        assert_eq!(r.lore_repository_id, Some(lore_id));
        assert_eq!(r.provisioning_state, RepositoryProvisioningState::Active);
    }

    #[tokio::test]
    async fn test_set_lore_repository_id_wrong_state() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "wrong-state", RepositoryVisibility::Private).await.unwrap();
        // Transition to active first
        let r = repo.transition_provisioning_state(r.id, RepositoryProvisioningState::Provisioning, RepositoryProvisioningState::Active).await.unwrap();
        // Now setting lore id from active should fail
        let lore_id = LoreRepositoryId::new("oops".to_string());
        let result = repo.set_lore_repository_id(r.id, lore_id).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_add_and_list_collaborators() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "collab", RepositoryVisibility::Private).await.unwrap();
        let collab_user_id = UserId::new();
        let now = chrono::Utc::now();
        crate::entities::user::ActiveModel {
            id: Set(collab_user_id.as_uuid().to_string()),
            username: Set("collab".to_string()),
            email: Set("collab@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        let c = repo.add_collaborator(r.id, collab_user_id, CollaboratorRole::Write).await.unwrap();
        assert_eq!(c.repository_id, r.id);
        assert_eq!(c.role, CollaboratorRole::Write);
        let list = repo.list_collaborators(r.id).await.unwrap();
        assert_eq!(list.len(), 1);
    }

    #[tokio::test]
    async fn test_add_collaborator_duplicate() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "dup-collab", RepositoryVisibility::Private).await.unwrap();
        let collab_user_id = UserId::new();
        let now = chrono::Utc::now();
        crate::entities::user::ActiveModel {
            id: Set(collab_user_id.as_uuid().to_string()),
            username: Set("dup".to_string()),
            email: Set("dup@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        repo.add_collaborator(r.id, collab_user_id, CollaboratorRole::Read).await.unwrap();
        let result = repo.add_collaborator(r.id, collab_user_id, CollaboratorRole::Admin).await;
        assert!(result.is_err());
        assert!(matches!(result.unwrap_err(), DbError::Conflict(_)));
    }

    #[tokio::test]
    async fn test_remove_collaborator() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "rm-collab", RepositoryVisibility::Private).await.unwrap();
        let collab_user_id = UserId::new();
        let now = chrono::Utc::now();
        crate::entities::user::ActiveModel {
            id: Set(collab_user_id.as_uuid().to_string()),
            username: Set("rm".to_string()),
            email: Set("rm@test.com".to_string()),
            password_hash: Set("hash".to_string()),
            created_at: Set(now),
        }.insert(db.connection()).await.unwrap();
        repo.add_collaborator(r.id, collab_user_id, CollaboratorRole::Read).await.unwrap();
        repo.remove_collaborator(r.id, collab_user_id).await.unwrap();
        let list = repo.list_collaborators(r.id).await.unwrap();
        assert_eq!(list.len(), 0);
    }

    #[tokio::test]
    async fn test_remove_collaborator_not_found() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "missing-collab", RepositoryVisibility::Private).await.unwrap();
        let result = repo.remove_collaborator(r.id, UserId::new()).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_has_collaborator_with_permission() {
        let db = create_test_db().await;
        let (_, proj_id, user_id) = seed_org_project(&db).await;
        let repo = RepositoryRepository::new(db.connection());
        let r = repo.create(proj_id, make_storage_id(), user_id, "o", "perm", RepositoryVisibility::Private).await.unwrap();
        // Owner always has permission
        let result = repo.has_collaborator_with_permission(r.id, user_id, CollaboratorRole::Admin).await.unwrap();
        assert!(result);
    }

    #[tokio::test]
    async fn test_has_collaborator_with_permission_no_repo() {
        let db = create_test_db().await;
        let repo = RepositoryRepository::new(db.connection());
        let result = repo.has_collaborator_with_permission(RepositoryId::new(), UserId::new(), CollaboratorRole::Read).await;
        assert!(result.is_err());
    }

    #[tokio::test]
    async fn test_list_by_user() {
        let db = create_test_db().await;
        let (org_id, proj_id, user_id) = seed_org_project(&db).await;
        // Add user as member of org
        let membership_repo = crate::MembershipRepository::new(db.connection());
        membership_repo.create(org_id, user_id, sourcelab_domain::MembershipRole::Developer).await.unwrap();
        let repo = RepositoryRepository::new(db.connection());
        repo.create(proj_id, make_storage_id(), user_id, "o", "user-repo", RepositoryVisibility::Private).await.unwrap();
        let list = repo.list_by_user(user_id).await.unwrap();
        assert_eq!(list.len(), 1);
    }
}
