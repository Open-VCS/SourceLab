//! Mapping between domain IssueComment and SeaORM issue_comment entity.

use chrono::Utc;
use sourcelab_database::entities::issue_comment;
use sourcelab_primitives::{CommentId, IssueId, UserId};

use crate::types::IssueComment;

/// Convert a domain IssueComment to a SeaORM entity model.
pub fn domain_to_model(domain: &IssueComment) -> issue_comment::Model {
    issue_comment::Model {
        id: domain.id.as_uuid().to_string(),
        issue_id: domain.issue_id.as_uuid().to_string(),
        author_id: domain.author_id.as_uuid().to_string(),
        body: domain.body.clone(),
        created_at: domain.created_at,
    }
}

/// Convert a SeaORM entity model to a domain IssueComment.
pub fn model_to_domain(model: &issue_comment::Model) -> Result<IssueComment, String> {
    let id =
        uuid::Uuid::parse_str(&model.id).map_err(|e| format!("invalid comment id UUID: {e}"))?;
    let issue_id = uuid::Uuid::parse_str(&model.issue_id)
        .map_err(|e| format!("invalid issue id UUID: {e}"))?;
    let author_id = uuid::Uuid::parse_str(&model.author_id)
        .map_err(|e| format!("invalid author id UUID: {e}"))?;
    Ok(IssueComment {
        id: CommentId::from_uuid(id),
        issue_id: IssueId::from_uuid(issue_id),
        author_id: UserId::from_uuid(author_id),
        body: model.body.clone(),
        created_at: model.created_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: CommentId,
    issue_id: IssueId,
    author_id: UserId,
    body: &str,
) -> issue_comment::ActiveModel {
    issue_comment::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        issue_id: sea_orm::ActiveValue::Set(issue_id.as_uuid().to_string()),
        author_id: sea_orm::ActiveValue::Set(author_id.as_uuid().to_string()),
        body: sea_orm::ActiveValue::Set(body.to_string()),
        created_at: sea_orm::ActiveValue::Set(Utc::now()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_domain_to_model_and_back() {
        let comment = IssueComment {
            id: CommentId::new(),
            issue_id: IssueId::new(),
            author_id: UserId::new(),
            body: "A comment".to_string(),
            created_at: Utc::now(),
        };
        let model = domain_to_model(&comment);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(comment, back);
    }
}
