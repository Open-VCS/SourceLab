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
