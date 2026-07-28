//! Mapping between domain Repository and SeaORM repository entity.

use chrono::Utc;
use sourcelab_domain::LoreRepositoryId;
use sourcelab_primitives::{ProjectId, RepositoryId, RepositoryStorageId, UserId};

use crate::types::{Repository, RepositoryProvisioningState, RepositoryVisibility};
use sourcelab_database::entities::repository;

/// Convert a domain Repository to a SeaORM entity model.
pub fn domain_to_model(domain: &Repository) -> repository::Model {
    repository::Model {
        id: domain.id.as_uuid().to_string(),
        project_id: domain.project_id.as_uuid().to_string(),
        storage_id: domain.storage_id.as_uuid().to_string(),
        owner_id: domain.owner_id.as_uuid().to_string(),
        slug: domain.slug.clone(),
        visibility: visibility_to_string(domain.visibility),
        lore_repository_id: domain
            .lore_repository_id
            .as_ref()
            .map(|id| id.as_str().to_string()),
        lore_remote_name: domain.lore_remote_name.clone(),
        provisioning_state: domain.provisioning_state.as_str().to_string(),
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
    let owner_id = uuid::Uuid::parse_str(&model.owner_id)
        .map_err(|e| format!("invalid owner id UUID: {e}"))?;
    let visibility = string_to_visibility(&model.visibility)?;
    let lore_repository_id_value = model
        .lore_repository_id
        .as_ref()
        .map(|s| LoreRepositoryId::new(s.clone()));
    let provisioning_state =
        RepositoryProvisioningState::from_database_str(&model.provisioning_state)
            .map_err(|e| format!("invalid provisioning state: {e}"))?;
    Ok(Repository {
        id: RepositoryId::from_uuid(id),
        project_id: ProjectId::from_uuid(project_id),
        storage_id: RepositoryStorageId::from_uuid(storage_id),
        owner_id: UserId::from_uuid(owner_id),
        slug: model.slug.clone(),
        visibility,
        lore_repository_id: lore_repository_id_value,
        lore_remote_name: model.lore_remote_name.clone(),
        provisioning_state,
        created_at: model.created_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: RepositoryId,
    project_id: ProjectId,
    storage_id: RepositoryStorageId,
    owner_id: UserId,
    owner: &str,
    slug: &str,
    visibility: RepositoryVisibility,
) -> repository::ActiveModel {
    let remote_name = Repository::format_remote_name(owner, slug);
    repository::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        project_id: sea_orm::ActiveValue::Set(project_id.as_uuid().to_string()),
        storage_id: sea_orm::ActiveValue::Set(storage_id.as_uuid().to_string()),
        owner_id: sea_orm::ActiveValue::Set(owner_id.as_uuid().to_string()),
        slug: sea_orm::ActiveValue::Set(slug.to_string()),
        visibility: sea_orm::ActiveValue::Set(visibility_to_string(visibility)),
        lore_repository_id: sea_orm::ActiveValue::Set(None),
        lore_remote_name: sea_orm::ActiveValue::Set(remote_name),
        provisioning_state: sea_orm::ActiveValue::Set(
            RepositoryProvisioningState::Provisioning
                .as_str()
                .to_string(),
        ),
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
        let storage_id = RepositoryStorageId::new();
        let owner = "testuser";
        let slug = "my-repo";
        let repo = Repository {
            id: RepositoryId::new(),
            project_id: ProjectId::new(),
            owner_id: UserId::new(),
            storage_id,
            slug: slug.to_string(),
            visibility: RepositoryVisibility::Public,
            lore_repository_id: Some(LoreRepositoryId::new("lore-id-123".to_string())),
            lore_remote_name: Repository::format_remote_name(owner, slug),
            provisioning_state: RepositoryProvisioningState::Active,
            created_at: Utc::now(),
        };
        let model = domain_to_model(&repo);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(repo, back);
    }

    #[test]
    fn roundtrip_legacy_none_lore_id() {
        let storage_id = RepositoryStorageId::new();
        let owner = "testuser";
        let slug = "legacy";
        let repo = Repository {
            id: RepositoryId::new(),
            project_id: ProjectId::new(),
            owner_id: UserId::new(),
            storage_id,
            slug: slug.to_string(),
            visibility: RepositoryVisibility::Private,
            lore_repository_id: None,
            lore_remote_name: Repository::format_remote_name(owner, slug),
            provisioning_state: RepositoryProvisioningState::Failed,
            created_at: Utc::now(),
        };
        let model = domain_to_model(&repo);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(repo, back);
        assert!(back.lore_repository_id.is_none());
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
    fn provisioning_state_string_roundtrip() {
        let states = [
            RepositoryProvisioningState::Provisioning,
            RepositoryProvisioningState::Active,
            RepositoryProvisioningState::Failed,
            RepositoryProvisioningState::Deleting,
        ];
        for state in states {
            let s = state.as_str();
            let back = RepositoryProvisioningState::from_database_str(s).unwrap();
            assert_eq!(state, back);
        }
    }

    #[test]
    fn unknown_provisioning_state_fails() {
        assert!(RepositoryProvisioningState::from_database_str("unknown").is_err());
    }

    #[test]
    fn remote_name_derived_from_owner_and_slug() {
        let name = Repository::format_remote_name("testuser", "test-repo");
        assert!(name.contains('/'));
        assert_eq!(name, format!("{}/{}", "testuser", "test-repo"));
    }
}
