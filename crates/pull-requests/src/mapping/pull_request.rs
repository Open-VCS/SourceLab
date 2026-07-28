//! Mapping between domain PullRequest and SeaORM pull_request entity.

use chrono::Utc;
use sourcelab_primitives::{PullRequestId, RepositoryId, UserId};

use crate::types::{PullRequest, PullRequestState};
use sourcelab_database::entities::pull_request;

/// Convert a domain PullRequest to a SeaORM entity model.
pub fn domain_to_model(domain: &PullRequest) -> pull_request::Model {
    pull_request::Model {
        id: domain.id.as_uuid().to_string(),
        repository_id: domain.repository_id.as_uuid().to_string(),
        author_id: domain.author_id.as_uuid().to_string(),
        title: domain.title.clone(),
        description: domain.description.clone(),
        state: state_to_string(domain.state),
        source_branch: domain.source_branch.clone(),
        target_branch: domain.target_branch.clone(),
        created_at: domain.created_at,
        updated_at: domain.updated_at,
    }
}

/// Convert a SeaORM entity model to a domain PullRequest.
pub fn model_to_domain(model: &pull_request::Model) -> Result<PullRequest, String> {
    let id = uuid::Uuid::parse_str(&model.id)
        .map_err(|e| format!("invalid pull request id UUID: {e}"))?;
    let repo_id = uuid::Uuid::parse_str(&model.repository_id)
        .map_err(|e| format!("invalid repository id UUID: {e}"))?;
    let author_id = uuid::Uuid::parse_str(&model.author_id)
        .map_err(|e| format!("invalid author id UUID: {e}"))?;
    let state = string_to_state(&model.state)?;
    Ok(PullRequest {
        id: PullRequestId::from_uuid(id),
        repository_id: RepositoryId::from_uuid(repo_id),
        author_id: UserId::from_uuid(author_id),
        title: model.title.clone(),
        description: model.description.clone(),
        state,
        source_branch: model.source_branch.clone(),
        target_branch: model.target_branch.clone(),
        created_at: model.created_at,
        updated_at: model.updated_at,
    })
}

#[allow(clippy::too_many_arguments)]
/// Create a new SeaORM ActiveModel from domain fields for insertion.
pub fn new_active_model(
    id: PullRequestId,
    repository_id: RepositoryId,
    author_id: UserId,
    title: &str,
    description: &str,
    state: PullRequestState,
    source_branch: &str,
    target_branch: &str,
) -> pull_request::ActiveModel {
    let now = Utc::now();
    pull_request::ActiveModel {
        id: sea_orm::ActiveValue::Set(id.as_uuid().to_string()),
        repository_id: sea_orm::ActiveValue::Set(repository_id.as_uuid().to_string()),
        author_id: sea_orm::ActiveValue::Set(author_id.as_uuid().to_string()),
        title: sea_orm::ActiveValue::Set(title.to_string()),
        description: sea_orm::ActiveValue::Set(description.to_string()),
        state: sea_orm::ActiveValue::Set(state_to_string(state)),
        source_branch: sea_orm::ActiveValue::Set(source_branch.to_string()),
        target_branch: sea_orm::ActiveValue::Set(target_branch.to_string()),
        created_at: sea_orm::ActiveValue::Set(now),
        updated_at: sea_orm::ActiveValue::Set(now),
    }
}

/// Convert PullRequestState to a database string.
pub fn state_to_string(state: PullRequestState) -> String {
    match state {
        PullRequestState::Open => "open".to_string(),
        PullRequestState::Merged => "merged".to_string(),
        PullRequestState::Closed => "closed".to_string(),
    }
}

/// Convert a database string to PullRequestState.
pub fn string_to_state(s: &str) -> Result<PullRequestState, String> {
    match s {
        "open" => Ok(PullRequestState::Open),
        "merged" => Ok(PullRequestState::Merged),
        "closed" => Ok(PullRequestState::Closed),
        _ => Err(format!("unknown pull request state: {s}")),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn roundtrip_domain_to_model_and_back() {
        let pr = PullRequest {
            id: PullRequestId::new(),
            repository_id: RepositoryId::new(),
            author_id: UserId::new(),
            title: "Test PR".to_string(),
            description: "Some description".to_string(),
            state: PullRequestState::Open,
            source_branch: "feature".to_string(),
            target_branch: "main".to_string(),
            created_at: Utc::now(),
            updated_at: Utc::now(),
        };
        let model = domain_to_model(&pr);
        let back = model_to_domain(&model).unwrap();
        assert_eq!(pr.id, back.id);
        assert_eq!(pr.repository_id, back.repository_id);
        assert_eq!(pr.author_id, back.author_id);
        assert_eq!(pr.title, back.title);
        assert_eq!(pr.description, back.description);
        assert_eq!(pr.state, back.state);
        assert_eq!(pr.source_branch, back.source_branch);
        assert_eq!(pr.target_branch, back.target_branch);
    }

    #[test]
    fn state_string_roundtrip() {
        let states = [
            PullRequestState::Open,
            PullRequestState::Merged,
            PullRequestState::Closed,
        ];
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
