//! Mapping between domain Issue and SeaORM issue entity.

use chrono::Utc;
use sourcelab_database::entities::issue;
use sourcelab_primitives::{IssueId, RepositoryId, UserId};

use crate::types::{Issue, IssueState};

/// Convert a domain Issue to a SeaORM entity model.
pub fn domain_to_model(domain: &Issue) -> issue::Model {
    issue::Model {
        id: domain.id.as_uuid().to_string(),
        repository_id: domain.repository_id.as_uuid().to_string(),
        author_id: domain.author_id.as_uuid().to_string(),
        title: domain.title.clone(),
        body: domain.body.clone(),
        state: state_to_string(domain.state),
        created_at: domain.created_at,
        closed_at: domain.closed_at,
    }
}

/// Convert a SeaORM entity model to a domain Issue.
pub fn model_to_domain(model: &issue::Model) -> Result<Issue, String> {
    let id = uuid::Uuid::parse_str(&model.id).map_err(|e| format!("invalid issue id UUID: {e}"))?;
    let repo_id = uuid::Uuid::parse_str(&model.repository_id)
        .map_err(|e| format!("invalid repository id UUID: {e}"))?;
    let author_id = uuid::Uuid::parse_str(&model.author_id)
        .map_err(|e| format!("invalid author id UUID: {e}"))?;
    let state = string_to_state(&model.state)?;
    Ok(Issue {
        id: IssueId::from_uuid(id),
        repository_id: RepositoryId::from_uuid(repo_id),
        author_id: UserId::from_uuid(author_id),
        title: model.title.clone(),
        body: model.body.clone(),
        state,
        created_at: model.created_at,
        closed_at: model.closed_at,
    })
}

/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: IssueId,
    repository_id: RepositoryId,
    author_id: UserId,
    title: &str,
    body: &str,
    state: IssueState,
) -> issue::ActiveModel {
    issue::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        repository_id: sea_orm::ActiveValue::Set(repository_id.as_uuid().to_string()),
        author_id: sea_orm::ActiveValue::Set(author_id.as_uuid().to_string()),
        title: sea_orm::ActiveValue::Set(title.to_string()),
        body: sea_orm::ActiveValue::Set(body.to_string()),
        state: sea_orm::ActiveValue::Set(state_to_string(state)),
        created_at: sea_orm::ActiveValue::Set(Utc::now()),
        closed_at: sea_orm::ActiveValue::NotSet,
    }
}

/// Convert IssueState to a database string.
pub fn state_to_string(state: IssueState) -> String {
    match state {
        IssueState::Open => "open".to_string(),
        IssueState::Closed => "closed".to_string(),
    }
}

/// Convert a database string to IssueState.
pub fn string_to_state(s: &str) -> Result<IssueState, String> {
    match s {
        "open" => Ok(IssueState::Open),
        "closed" => Ok(IssueState::Closed),
        _ => Err(format!("unknown issue state: {s}")),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_domain_to_model_and_back() {
        let issue = Issue {
            id: IssueId::new(),
            repository_id: RepositoryId::new(),
            author_id: UserId::new(),
            title: "Test issue".to_string(),
            body: "Some body text".to_string(),
            state: IssueState::Open,
            created_at: Utc::now(),
            closed_at: None,
        };
        let model = domain_to_model(&issue);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(issue, back);
    }

    #[test]
    fn state_string_roundtrip() {
        let states = [IssueState::Open, IssueState::Closed];
        for state in states {
            let s = state_to_string(state);
            let back = string_to_state(&s).unwrap();
            assert_eq!(state, back);
        }
    }

    #[test]
    fn unknown_state_string_fails() {
        assert!(string_to_state("unknown").is_err());
    }
}
