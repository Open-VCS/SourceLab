//! Opaque identifiers for SourceLab domain entities.

use serde::{Deserialize, Serialize};
use uuid::Uuid;

macro_rules! branded_id {
    ($name:ident) => {
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
        #[serde(transparent)]
        pub struct $name(Uuid);

        impl Default for $name {
            fn default() -> Self {
                Self::new()
            }
        }

        impl $name {
            #[must_use]
            pub fn new() -> Self {
                Self(Uuid::new_v4())
            }

            #[must_use]
            pub const fn from_uuid(value: Uuid) -> Self {
                Self(value)
            }

            #[must_use]
            pub const fn as_uuid(&self) -> &Uuid {
                &self.0
            }

            /// Returns the UUID as a string.
            #[must_use]
            pub fn as_str(&self) -> String {
                self.0.to_string()
            }
        }

        impl std::fmt::Display for $name {
            fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                write!(f, "{}", self.0)
            }
        }

        impl std::str::FromStr for $name {
            type Err = uuid::Error;

            fn from_str(s: &str) -> Result<Self, Self::Err> {
                Ok(Self(Uuid::parse_str(s)?))
            }
        }
    };
}

branded_id!(UserId);
branded_id!(SessionId);
branded_id!(OrganisationId);
branded_id!(MembershipId);
branded_id!(ProjectId);
branded_id!(RepositoryId);
branded_id!(RepositoryStorageId);
branded_id!(IssueId);
branded_id!(CommentId);
branded_id!(PullRequestId);
branded_id!(RepositoryCollaboratorId);
branded_id!(LoreTokenId);

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn user_id_creation_and_default() {
        let id1 = UserId::new();
        let id2 = UserId::default();
        let id3 = UserId::new();
        assert_ne!(id1, id3);
        // Default creates a new UUID, so ids are distinct
        assert_ne!(id1, id2);
    }

    #[test]
    fn user_id_roundtrip() {
        let id = UserId::new();
        let s = id.to_string();
        let parsed: UserId = s.parse().unwrap();
        assert_eq!(id, parsed);
    }

    #[test]
    fn user_id_as_uuid_and_as_str() {
        let id = UserId::new();
        let uuid = *id.as_uuid();
        let as_str = id.as_str();
        assert_eq!(as_str, uuid.to_string());
    }

    #[test]
    fn user_id_from_uuid() {
        let uuid = Uuid::new_v4();
        let id = UserId::from_uuid(uuid);
        assert_eq!(id.as_uuid(), &uuid);
    }

    #[test]
    fn session_id_creation_and_roundtrip() {
        let id = SessionId::new();
        let s = id.to_string();
        let parsed: SessionId = s.parse().unwrap();
        assert_eq!(id, parsed);
    }

    #[test]
    fn organisation_id_creation() {
        let _id = OrganisationId::new();
        // Compile-time type safety: distinct types
        let oid = OrganisationId::new();
        let _s: String = oid.as_str();
        let _uuid = oid.as_uuid();
    }

    #[test]
    fn membership_id_creation() {
        let _id = MembershipId::new();
    }

    #[test]
    fn project_id_creation_and_roundtrip() {
        let id = ProjectId::new();
        let s = id.to_string();
        let parsed: ProjectId = s.parse().unwrap();
        assert_eq!(id, parsed);
    }

    #[test]
    fn repository_id_creation() {
        let _id = RepositoryId::new();
    }

    #[test]
    fn repository_storage_id_creation() {
        let _id = RepositoryStorageId::new();
    }

    #[test]
    fn issue_id_creation_and_roundtrip() {
        let id = IssueId::new();
        let s = id.to_string();
        let parsed: IssueId = s.parse().unwrap();
        assert_eq!(id, parsed);
    }

    #[test]
    fn comment_id_creation() {
        let _id = CommentId::new();
    }

    #[test]
    fn pull_request_id_creation_and_roundtrip() {
        let id = PullRequestId::new();
        let s = id.to_string();
        let parsed: PullRequestId = s.parse().unwrap();
        assert_eq!(id, parsed);
    }

    #[test]
    fn repository_collaborator_id_creation() {
        let _id = RepositoryCollaboratorId::new();
    }

    #[test]
    fn lore_token_id_creation_and_roundtrip() {
        let id = LoreTokenId::new();
        let s = id.to_string();
        let parsed: LoreTokenId = s.parse().unwrap();
        assert_eq!(id, parsed);
    }

    #[test]
    fn branded_id_types_are_not_interchangeable() {
        let user_id = UserId::new();
        let repo_id = RepositoryId::new();
        assert_ne!(user_id.as_str(), repo_id.as_str());
        // Type safety: UserId cannot be assigned to RepositoryId
        let _user_uuid: &Uuid = user_id.as_uuid();
        let _repo_uuid: &Uuid = repo_id.as_uuid();
    }

    #[test]
    fn display_includes_uuid() {
        let id = UserId::new();
        let display = id.to_string();
        // UUIDs are 36 characters in standard format
        assert_eq!(display.len(), 36);
        assert_eq!(display.chars().filter(|&c| c == '-').count(), 4);
    }

    #[test]
    fn from_str_invalid_uuid() {
        let result: Result<UserId, _> = "not-a-uuid".parse();
        assert!(result.is_err());
    }

    #[test]
    fn from_str_empty_string() {
        let result: Result<UserId, _> = "".parse();
        assert!(result.is_err());
    }
}
