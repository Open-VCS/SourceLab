//! Repository adapter for Project entities.
//!
//! All operations are transactional. SeaORM is kept internal.

use sea_orm::{
    ActiveModelTrait, ColumnTrait, DatabaseConnection, EntityTrait, PaginatorTrait, QueryFilter,
    QueryOrder, Set,
};
use sourcelab_domain::{OrganisationId, Project, ProjectId, UserId};

use crate::entities::project;
use crate::error::{DbError, Result};
use crate::mapping::project as project_map;

/// Repository for Project CRUD operations.
pub struct ProjectRepository<'a> {
    db: &'a DatabaseConnection,
}

impl<'a> ProjectRepository<'a> {
    /// Create a new ProjectRepository with the given database connection.
    pub fn new(db: &'a DatabaseConnection) -> Self {
        Self { db }
    }

    /// Insert a new project. Returns the created project.
    pub async fn create(
        &self,
        organisation_id: OrganisationId,
        slug: &str,
        name: &str,
    ) -> Result<Project> {
        let id = ProjectId::new();
        let active = project_map::new_active_model(id, organisation_id, slug, name);
        let model = active.insert(self.db).await.map_err(DbError::from)?;
        project_map::model_to_domain(&model).map_err(DbError::Internal)
    }

    /// Find a project by ID.
    pub async fn find_by_id(&self, id: ProjectId) -> Result<Option<Project>> {
        let model = project::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                project_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// Find a project by organisation and slug.
    pub async fn find_by_org_and_slug(
        &self,
        organisation_id: OrganisationId,
        slug: &str,
    ) -> Result<Option<Project>> {
        let model = project::Entity::find()
            .filter(project::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .filter(project::Column::Slug.eq(slug))
            .one(self.db)
            .await
            .map_err(DbError::from)?;
        match model {
            Some(m) => Ok(Some(
                project_map::model_to_domain(&m).map_err(DbError::Internal)?,
            )),
            None => Ok(None),
        }
    }

    /// List all projects for an organisation, ordered by slug.
    pub async fn list_by_organisation(
        &self,
        organisation_id: OrganisationId,
    ) -> Result<Vec<Project>> {
        let models = project::Entity::find()
            .filter(project::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .order_by_asc(project::Column::Slug)
            .all(self.db)
            .await
            .map_err(DbError::from)?;
        models
            .iter()
            .map(|m| project_map::model_to_domain(m).map_err(DbError::Internal))
            .collect()
    }

    /// List all projects the user has access to via organisation memberships.
    pub async fn list_by_user(&self, user_id: UserId) -> Result<Vec<Project>> {
        let membership_repo = crate::repositories::MembershipRepository::new(self.db);
        let memberships = membership_repo.list_by_user(user_id).await?;

        let mut all_projects = Vec::new();
        for membership in &memberships {
            let projects = self
                .list_by_organisation(membership.organisation_id)
                .await?;
            all_projects.extend(projects);
        }

        Ok(all_projects)
    }

    /// Update a project's slug and name.
    pub async fn update(&self, id: ProjectId, slug: &str, name: &str) -> Result<Project> {
        let model = project::Entity::find_by_id(id.as_uuid().to_string())
            .one(self.db)
            .await
            .map_err(DbError::from)?
            .ok_or_else(|| DbError::NotFound(format!("project {id:?}")))?;

        let mut active: project::ActiveModel = model.into();
        active.slug = Set(slug.to_string());
        active.name = Set(name.to_string());
        let updated = active.update(self.db).await.map_err(DbError::from)?;
        project_map::model_to_domain(&updated).map_err(DbError::Internal)
    }

    /// Delete a project by ID.
    pub async fn delete(&self, id: ProjectId) -> Result<()> {
        let result = project::Entity::delete_by_id(id.as_uuid().to_string())
            .exec(self.db)
            .await
            .map_err(DbError::from)?;
        if result.rows_affected == 0 {
            return Err(DbError::NotFound(format!("project {id:?}")));
        }
        Ok(())
    }

    /// Count projects in an organisation.
    pub async fn count_by_organisation(&self, organisation_id: OrganisationId) -> Result<u64> {
        let count = project::Entity::find()
            .filter(project::Column::OrganisationId.eq(organisation_id.as_uuid().to_string()))
            .count(self.db)
            .await
            .map_err(DbError::from)?;
        Ok(count)
    }
}
