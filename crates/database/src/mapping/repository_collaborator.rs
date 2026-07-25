//! Mapping between domain RepositoryCollaborator and SeaORM repository_collaborator entity.

use chrono::Utc;
use sourcelab_domain::{
    CollaboratorRole, RepositoryCollaborator, RepositoryCollaboratorId, RepositoryId, UserId,
};

use crate::entities::repository_collaborator;

/// Convert a domain RepositoryCollaborator to a SeaORM entity model.
pub fn domain_to_model(domain: &RepositoryCollaborator) -> repository_collaborator::Model {
    repository_collaborator::Model {
        id: domain.id.as_uuid().to_string(),
        repository_id: domain.repository_id.as_uuid().to_string(),
        user_id: domain.user_id.as_uuid().to_string(),
        role: role_to_string(domain.role),
        created_at: domain.created_at,
    }
}

/// Convert a SeaORM entity model to a domain RepositoryCollaborator.
pub fn model_to_domain(
    model: &repository_collaborator::Model,
) -> Result<RepositoryCollaborator, String> {
    let id = uuid::Uuid::parse_str(&model.id)
        .map_err(|e| format!("invalid repository collaborator id UUID: {e}"))?;
    let repo_id = uuid::Uuid::parse_str(&model.repository_id)
        .map_err(|e| format!("invalid repository id UUID: {e}"))?;
    let user_id =
        uuid::Uuid::parse_str(&model.user_id).map_err(|e| format!("invalid user id UUID: {e}"))?;
    let role = string_to_role(&model.role)?;
    Ok(RepositoryCollaborator {
        id: RepositoryCollaboratorId::from_uuid(id),
        repository_id: RepositoryId::from_uuid(repo_id),
        user_id: UserId::from_uuid(user_id),
        role,
        created_at: model.created_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: RepositoryCollaboratorId,
    repository_id: RepositoryId,
    user_id: UserId,
    role: CollaboratorRole,
) -> repository_collaborator::ActiveModel {
    repository_collaborator::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        repository_id: sea_orm::ActiveValue::Set(repository_id.as_uuid().to_string()),
        user_id: sea_orm::ActiveValue::Set(user_id.as_uuid().to_string()),
        role: sea_orm::ActiveValue::Set(role_to_string(role)),
        created_at: sea_orm::ActiveValue::Set(Utc::now()),
    }
}

/// Convert CollaboratorRole to a database string.
pub fn role_to_string(role: CollaboratorRole) -> String {
    match role {
        CollaboratorRole::Read => "read".to_string(),
        CollaboratorRole::Write => "write".to_string(),
        CollaboratorRole::Admin => "admin".to_string(),
    }
}

/// Convert a database string to CollaboratorRole.
pub fn string_to_role(s: &str) -> Result<CollaboratorRole, String> {
    match s {
        "read" => Ok(CollaboratorRole::Read),
        "write" => Ok(CollaboratorRole::Write),
        "admin" => Ok(CollaboratorRole::Admin),
        _ => Err(format!("unknown collaborator role: {s}")),
    }
}

/// Check whether `actual` role satisfies at least the `required` level.
///
/// Hierarchy: Read < Write < Admin. Higher roles satisfy all lower requirements.
#[must_use]
pub fn role_satisfies(actual: CollaboratorRole, required: CollaboratorRole) -> bool {
    use CollaboratorRole::*;
    match (actual, required) {
        (Admin, _) => true,
        (Write, Read | Write) => true,
        (Read, Read) => true,
        _ => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_domain_to_model_and_back() {
        let collaborator = RepositoryCollaborator {
            id: RepositoryCollaboratorId::new(),
            repository_id: RepositoryId::new(),
            user_id: UserId::new(),
            role: CollaboratorRole::Write,
            created_at: Utc::now(),
        };
        let model = domain_to_model(&collaborator);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(collaborator, back);
    }

    #[test]
    fn role_string_roundtrip() {
        let roles = [
            CollaboratorRole::Read,
            CollaboratorRole::Write,
            CollaboratorRole::Admin,
        ];
        for role in roles {
            let s = role_to_string(role);
            let back = string_to_role(&s).unwrap();
            assert_eq!(role, back);
        }
    }

    #[test]
    fn unknown_role_string_fails() {
        assert!(string_to_role("unknown").is_err());
    }

    #[test]
    fn role_satisfies_hierarchy() {
        // Admin satisfies all.
        assert!(role_satisfies(
            CollaboratorRole::Admin,
            CollaboratorRole::Read
        ));
        assert!(role_satisfies(
            CollaboratorRole::Admin,
            CollaboratorRole::Write
        ));
        assert!(role_satisfies(
            CollaboratorRole::Admin,
            CollaboratorRole::Admin
        ));
        // Write satisfies Read and Write but not Admin.
        assert!(role_satisfies(
            CollaboratorRole::Write,
            CollaboratorRole::Read
        ));
        assert!(role_satisfies(
            CollaboratorRole::Write,
            CollaboratorRole::Write
        ));
        assert!(!role_satisfies(
            CollaboratorRole::Write,
            CollaboratorRole::Admin
        ));
        // Read satisfies only Read.
        assert!(role_satisfies(
            CollaboratorRole::Read,
            CollaboratorRole::Read
        ));
        assert!(!role_satisfies(
            CollaboratorRole::Read,
            CollaboratorRole::Write
        ));
        assert!(!role_satisfies(
            CollaboratorRole::Read,
            CollaboratorRole::Admin
        ));
    }
}
