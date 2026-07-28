//! Mapping between domain Project and SeaORM project entity.

use chrono::Utc;
use sourcelab_primitives::{OrganisationId, ProjectId};

use crate::types::Project;
use sourcelab_database::entities::project;

/// Convert a domain Project to a SeaORM entity model.
pub fn domain_to_model(domain: &Project) -> project::Model {
    project::Model {
        id: domain.id.as_uuid().to_string(),
        organisation_id: domain.organisation_id.as_uuid().to_string(),
        slug: domain.slug.clone(),
        name: domain.name.clone(),
        created_at: domain.created_at,
    }
}

/// Convert a SeaORM entity model to a domain Project.
pub fn model_to_domain(model: &project::Model) -> Result<Project, String> {
    let id =
        uuid::Uuid::parse_str(&model.id).map_err(|e| format!("invalid project id UUID: {e}"))?;
    let org_id = uuid::Uuid::parse_str(&model.organisation_id)
        .map_err(|e| format!("invalid organisation id UUID: {e}"))?;
    Ok(Project {
        id: ProjectId::from_uuid(id),
        organisation_id: OrganisationId::from_uuid(org_id),
        slug: model.slug.clone(),
        name: model.name.clone(),
        created_at: model.created_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: ProjectId,
    organisation_id: OrganisationId,
    slug: &str,
    name: &str,
) -> project::ActiveModel {
    project::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        organisation_id: sea_orm::ActiveValue::Set(organisation_id.as_uuid().to_string()),
        slug: sea_orm::ActiveValue::Set(slug.to_string()),
        name: sea_orm::ActiveValue::Set(name.to_string()),
        created_at: sea_orm::ActiveValue::Set(Utc::now()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_domain_to_model_and_back() {
        let project = Project {
            id: ProjectId::new(),
            organisation_id: OrganisationId::new(),
            slug: "my-project".to_string(),
            name: "My Project".to_string(),
            created_at: Utc::now(),
        };
        let model = domain_to_model(&project);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(project, back);
    }
}
