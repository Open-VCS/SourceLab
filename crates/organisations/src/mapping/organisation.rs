//! Mapping between domain Organisation and SeaORM organisation entity.

use chrono::Utc;
use sourcelab_primitives::OrganisationId;

use crate::types::Organisation;
use sourcelab_database::entities::organisation;

/// Convert a domain Organisation to a SeaORM entity model.
pub fn domain_to_model(domain: &Organisation) -> organisation::Model {
    organisation::Model {
        id: domain.id.as_uuid().to_string(),
        slug: domain.slug.clone(),
        name: domain.name.clone(),
        created_at: domain.created_at,
    }
}

/// Convert a SeaORM entity model to a domain Organisation.
pub fn model_to_domain(model: &organisation::Model) -> Result<Organisation, String> {
    let id = uuid::Uuid::parse_str(&model.id)
        .map_err(|e| format!("invalid organisation id UUID: {e}"))?;
    Ok(Organisation {
        id: OrganisationId::from_uuid(id),
        slug: model.slug.clone(),
        name: model.name.clone(),
        created_at: model.created_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(id: OrganisationId, slug: &str, name: &str) -> organisation::ActiveModel {
    organisation::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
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
        let org = Organisation {
            id: OrganisationId::new(),
            slug: "acme".to_string(),
            name: "Acme Corp".to_string(),
            created_at: Utc::now(),
        };
        let model = domain_to_model(&org);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(org, back);
    }
}
