//! Mapping between domain Repository and SeaORM repository entity.

use chrono::Utc;
use sourcelab_domain::{
    ProjectId, Repository, RepositoryId, RepositoryStorageId, RepositoryVisibility,
};

use crate::entities::repository;

/// Convert a domain Repository to a SeaORM entity model.
pub fn domain_to_model(domain: &Repository) -> repository::Model {
    repository::Model {
        id: domain.id.as_uuid().to_string(),
        project_id: domain.project_id.as_uuid().to_string(),
        storage_id: domain.storage_id.as_uuid().to_string(),
        slug: domain.slug.clone(),
        visibility: visibility_to_string(domain.visibility),
        created_at: domain.created_at,
    }
}

/// Convert a SeaORM entity model to a domain Repository.
pub fn model_to_domain(model: &repository::Model) -> Result<Repository, String> {
    let id =
        uuid::Uuid::parse_str(&model.id).map_err(|e| format!("invalid repository id UUID: {e}"))?;
    let project_id = uuid::Uuid::parse_str(&model.project_id)
        .map_err(|e| format!("invalid project id UUID: {e}"))?;
    let storage_id = uuid::Uuid::parse_str(&model.storage_id)
        .map_err(|e| format!("invalid storage id UUID: {e}"))?;
    let visibility = string_to_visibility(&model.visibility)?;
    Ok(Repository {
        id: RepositoryId::from_uuid(id),
        project_id: ProjectId::from_uuid(project_id),
        storage_id: RepositoryStorageId::from_uuid(storage_id),
        slug: model.slug.clone(),
        visibility,
        created_at: model.created_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: RepositoryId,
    project_id: ProjectId,
    storage_id: RepositoryStorageId,
    slug: &str,
    visibility: RepositoryVisibility,
) -> repository::ActiveModel {
    repository::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        project_id: sea_orm::ActiveValue::Set(project_id.as_uuid().to_string()),
        storage_id: sea_orm::ActiveValue::Set(storage_id.as_uuid().to_string()),
        slug: sea_orm::ActiveValue::Set(slug.to_string()),
        visibility: sea_orm::ActiveValue::Set(visibility_to_string(visibility)),
        created_at: sea_orm::ActiveValue::Set(Utc::now()),
    }
}

/// Convert RepositoryVisibility to a database string.
pub fn visibility_to_string(vis: RepositoryVisibility) -> String {
    match vis {
        RepositoryVisibility::Private => "private".to_string(),
        RepositoryVisibility::Public => "public".to_string(),
    }
}

/// Convert a database string to RepositoryVisibility.
pub fn string_to_visibility(s: &str) -> Result<RepositoryVisibility, String> {
    match s {
        "private" => Ok(RepositoryVisibility::Private),
        "public" => Ok(RepositoryVisibility::Public),
        _ => Err(format!("unknown repository visibility: {s}")),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_domain_to_model_and_back() {
        let repo = Repository {
            id: RepositoryId::new(),
            project_id: ProjectId::new(),
            storage_id: RepositoryStorageId::new(),
            slug: "my-repo".to_string(),
            visibility: RepositoryVisibility::Public,
            created_at: Utc::now(),
        };
        let model = domain_to_model(&repo);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(repo, back);
    }

    #[test]
    fn visibility_string_roundtrip() {
        let visibilities = [RepositoryVisibility::Private, RepositoryVisibility::Public];
        for vis in visibilities {
            let s = visibility_to_string(vis);
            let back = string_to_visibility(&s).unwrap();
            assert_eq!(vis, back);
        }
    }

    #[test]
    fn unknown_visibility_string_fails() {
        assert!(string_to_visibility("unknown").is_err());
    }
}
