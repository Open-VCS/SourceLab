//! Repository adapter for Repository entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, ConnectionTrait, DatabaseConnection, EntityTrait,
    PaginatorTrait, QueryFilter, QueryOrder, Set,
};
use sea_query::{Alias, Expr, ExprTrait, Query};
use sourcelab_domain::{
    LoreRepositoryId, ProjectId, Repository, RepositoryId, RepositoryProvisioningState,
    RepositoryStorageId, RepositoryVisibility, UserId,
};

use crate::entities::repository;
use crate::error::{DbError, Result};
use crate::mapping::repository as repo_map;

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
        owner: &str,
        slug: &str,
        visibility: RepositoryVisibility,
) -> Result<Repository> {
        let id = RepositoryId::new();
        let active = repo_map::new_active_model(id, project_id, storage_id, owner, slug, visibility);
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
}
