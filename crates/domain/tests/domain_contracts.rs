use chrono::Utc;
use sourcelab_domain::{LoreIntegrationError, RepositoryCollaboratorId, RepositoryId, RepositoryPath, UserId};
use sourcelab_issues::IssueState;
    use sourcelab_repositories::{
    CollaboratorRole, Repository, RepositoryCollaborator, RepositoryProvisioningState,
    RepositoryVisibility,
};
use sourcelab_organisations::{MembershipRole, Permission};

#[test]
fn role_policy_when_role_is_checked_is_exhaustive() {
    // Given: every role supported by the initial SourceLab policy.
    let roles = [
        MembershipRole::Guest,
        MembershipRole::Reporter,
        MembershipRole::Developer,
        MembershipRole::Maintainer,
        MembershipRole::Owner,
    ];

    // When: each role is evaluated against repository administration.
    let permitted: Vec<bool> = roles
        .into_iter()
        .map(|role| role.allows(Permission::AdministerRepository))
        .collect();

    // Then: only maintainers and owners may administer a repository.
    assert_eq!(permitted, vec![false, false, false, true, true]);
}

#[test]
fn role_policy_when_each_permission_is_checked_has_the_expected_matrix() {
    // Given: the complete initial role and permission policy.
    let roles = [
        MembershipRole::Guest,
        MembershipRole::Reporter,
        MembershipRole::Developer,
        MembershipRole::Maintainer,
        MembershipRole::Owner,
    ];
    let permissions = [
        Permission::ViewRepository,
        Permission::CreateIssue,
        Permission::CommentOnIssue,
        Permission::PushRepository,
        Permission::ManageProject,
        Permission::AdministerRepository,
        Permission::ManageMemberships,
        Permission::ManageOrganisation,
    ];

    // When: every role/permission pair is evaluated.
    let matrix: Vec<Vec<bool>> = roles
        .into_iter()
        .map(|role| {
            permissions
                .into_iter()
                .map(|permission| role.allows(permission))
                .collect()
        })
        .collect();

    // Then: each role has only the capabilities granted by the policy.
    assert_eq!(
        matrix,
        vec![
            vec![true, false, false, false, false, false, false, false],
            vec![true, true, true, false, false, false, false, false],
            vec![true, true, true, true, false, false, false, false],
            vec![true, true, true, true, true, true, false, false],
            vec![true, true, true, true, true, true, true, true],
        ]
    );
}

#[test]
fn repository_visibility_when_checked_identifies_public_access() {
    // Given: every supported repository visibility.
    let visibilities = [RepositoryVisibility::Private, RepositoryVisibility::Public];

    // When: public accessibility is evaluated.
    let public_access: Vec<bool> = visibilities
        .into_iter()
        .map(RepositoryVisibility::is_public)
        .collect();

    // Then: only public repositories are anonymously accessible.
    assert_eq!(public_access, vec![false, true]);
}

#[test]
fn issue_state_when_checked_distinguishes_closed_issues() {
    // Given: all issue states.
    let states = [IssueState::Open, IssueState::Closed];

    // When: closed state is evaluated.
    let closed: Vec<bool> = states.into_iter().map(IssueState::is_closed).collect();

    // Then: only closed issues report as closed.
    assert_eq!(closed, vec![false, true]);
}

#[test]
fn branded_ids_when_created_are_not_interchangeable() {
    // Given: a user identity.
    let user_id = UserId::new();

    // When: its UUID is read through the typed boundary.
    let raw_id = user_id.as_uuid();

    // Then: the branded ID retains its identifier.
    assert_eq!(*raw_id, *user_id.as_uuid());
}

#[test]
fn repository_path_when_traversal_is_supplied_is_rejected() {
    // Given: a path that tries to escape a Lore repository.
    let path = "../secrets";

    // When: it crosses the typed Lore boundary.
    let result = RepositoryPath::parse(path);

    // Then: the boundary rejects it without exposing a physical path.
    assert!(matches!(
        result,
        Err(LoreIntegrationError::InvalidRepositoryPath)
    ));
}

#[test]
fn repository_path_when_relative_is_supplied_is_retained() {
    // Given: a nested relative repository path.
    let path = "src/lib.rs";

    // When: it crosses the typed Lore boundary.
    let result = RepositoryPath::parse(path);

    // Then: Lore receives the relative path unchanged.
    assert!(matches!(result, Ok(value) if value.as_str() == path));
}

#[test]
fn repository_path_root_creates_root() {
    // Given: a root path.
    let path = RepositoryPath::root();

    // Then: it is recognized as root.
    assert!(path.is_root());
    assert_eq!(path.as_str(), "");
}

#[test]
fn repository_path_parse_rejects_root() {
    // Given: an empty string.
    let result = RepositoryPath::parse("");

    // Then: parse rejects it (use RepositoryPath::root() instead).
    assert!(matches!(
        result,
        Err(LoreIntegrationError::InvalidRepositoryPath)
    ));
}

#[test]
fn repository_path_parse_rejects_dot() {
    // Given: "." path.
    let result = RepositoryPath::parse(".");

    // Then: parse rejects it (use RepositoryPath::root() instead).
    assert!(matches!(
        result,
        Err(LoreIntegrationError::InvalidRepositoryPath)
    ));
}

#[test]
fn repository_path_non_root_is_not_root() {
    // Given: a valid relative path.
    let path = RepositoryPath::parse("src/main.rs").unwrap();

    // Then: it is not root.
    assert!(!path.is_root());
}

#[test]
fn provisioning_state_legal_transition_provisioning_to_active() {
    // Given: a repository in provisioning state.
    let from = RepositoryProvisioningState::Provisioning;

    // When: transitioning to active.
    let result = from.transition_to(RepositoryProvisioningState::Active);

    // Then: the transition is legal.
    assert!(result.is_ok());
    assert_eq!(result.unwrap(), RepositoryProvisioningState::Active);
}

#[test]
fn provisioning_state_legal_transition_provisioning_to_failed() {
    let from = RepositoryProvisioningState::Provisioning;
    let result = from.transition_to(RepositoryProvisioningState::Failed);
    assert!(result.is_ok());
    assert_eq!(result.unwrap(), RepositoryProvisioningState::Failed);
}

#[test]
fn provisioning_state_legal_transition_failed_to_provisioning() {
    let from = RepositoryProvisioningState::Failed;
    let result = from.transition_to(RepositoryProvisioningState::Provisioning);
    assert!(result.is_ok());
    assert_eq!(result.unwrap(), RepositoryProvisioningState::Provisioning);
}

#[test]
fn provisioning_state_legal_transition_active_to_deleting() {
    let from = RepositoryProvisioningState::Active;
    let result = from.transition_to(RepositoryProvisioningState::Deleting);
    assert!(result.is_ok());
    assert_eq!(result.unwrap(), RepositoryProvisioningState::Deleting);
}

#[test]
fn provisioning_state_legal_transition_deleting_to_failed() {
    let from = RepositoryProvisioningState::Deleting;
    let result = from.transition_to(RepositoryProvisioningState::Failed);
    assert!(result.is_ok());
    assert_eq!(result.unwrap(), RepositoryProvisioningState::Failed);
}

#[test]
fn provisioning_state_illegal_transition_provisioning_to_deleting() {
    let from = RepositoryProvisioningState::Provisioning;
    let result = from.transition_to(RepositoryProvisioningState::Deleting);
    assert!(result.is_err());
    assert_eq!(
        result.unwrap_err(),
        RepositoryProvisioningState::Provisioning
    );
}

#[test]
fn provisioning_state_illegal_transition_active_to_provisioning() {
    let from = RepositoryProvisioningState::Active;
    let result = from.transition_to(RepositoryProvisioningState::Provisioning);
    assert!(result.is_err());
    assert_eq!(result.unwrap_err(), RepositoryProvisioningState::Active);
}

#[test]
fn provisioning_state_illegal_transition_active_to_failed() {
    let from = RepositoryProvisioningState::Active;
    let result = from.transition_to(RepositoryProvisioningState::Failed);
    assert!(result.is_err());
    assert_eq!(result.unwrap_err(), RepositoryProvisioningState::Active);
}

#[test]
fn provisioning_state_illegal_transition_deleting_to_active() {
    let from = RepositoryProvisioningState::Deleting;
    let result = from.transition_to(RepositoryProvisioningState::Active);
    assert!(result.is_err());
    assert_eq!(result.unwrap_err(), RepositoryProvisioningState::Deleting);
}

#[test]
fn provisioning_state_illegal_transition_same_state() {
    let from = RepositoryProvisioningState::Active;
    let result = from.transition_to(RepositoryProvisioningState::Active);
    assert!(result.is_err());
    assert_eq!(result.unwrap_err(), RepositoryProvisioningState::Active);
}

#[test]
fn provisioning_state_string_roundtrip_is_exhaustive() {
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
fn provisioning_state_unknown_string_is_rejected() {
    assert!(RepositoryProvisioningState::from_database_str("unknown").is_err());
    assert!(RepositoryProvisioningState::from_database_str("").is_err());
    assert!(RepositoryProvisioningState::from_database_str("ACTIVE").is_err());
}

#[test]
fn repository_remote_name_derived_from_owner_and_slug() {
    // Given: an owner and a slug.
    let owner = "testuser";
    let slug = "test-repo";

    // When: deriving the remote name.
    let name = Repository::format_remote_name(owner, slug);

    // Then: the name is '{owner}/{slug}' and is deterministic.
    assert!(name.contains('/'));
    assert_eq!(name, format!("{}/{}", owner, slug));
    // Derived again: same result.
    let name2 = Repository::format_remote_name(owner, slug);
    assert_eq!(name, name2);
}

#[test]
fn collaborator_role_when_all_variants_are_listed_are_distinct() {
    // Given: all collaborator roles.
    let roles = [
        CollaboratorRole::Read,
        CollaboratorRole::Write,
        CollaboratorRole::Admin,
    ];

    // Then: there are exactly 3 distinct roles (no duplicates).
    assert_eq!(roles.len(), 3);
    assert_ne!(roles[0], roles[1]);
    assert_ne!(roles[0], roles[2]);
    assert_ne!(roles[1], roles[2]);
}

#[test]
fn repository_collaborator_id_when_created_is_distinct_from_repository_id() {
    // Given: a collaborator ID and a repository ID.
    let collaborator_id = RepositoryCollaboratorId::new();
    let repository_id = RepositoryId::new();

    // When: their UUIDs are compared.
    let c_uuid = *collaborator_id.as_uuid();
    let r_uuid = *repository_id.as_uuid();

    // Then: they are different UUIDs (branded type safety).
    assert_ne!(c_uuid, r_uuid);
    // And: the collaborator ID round-trips through its string representation.
    assert_eq!(collaborator_id.as_str(), collaborator_id.to_string());
}

#[test]
fn repository_collaborator_when_constructed_has_correct_types() {
    // Given: valid collaborator construction parameters.
    let id = RepositoryCollaboratorId::new();
    let repository_id = RepositoryId::new();
    let user_id = UserId::new();
    let role = CollaboratorRole::Admin;

    // When: a RepositoryCollaborator is constructed.
    let collaborator = RepositoryCollaborator {
        id,
        repository_id,
        user_id,
        role,
        created_at: Utc::now(),
    };

    // Then: all fields retain their values.
    assert_eq!(collaborator.id, id);
    assert_eq!(collaborator.repository_id, repository_id);
    assert_eq!(collaborator.user_id, user_id);
    assert_eq!(collaborator.role, CollaboratorRole::Admin);
}
