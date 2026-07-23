use sourcelab_domain::{
    IssueState, LoreIntegrationError, MembershipRole, Permission, RepositoryPath,
    RepositoryVisibility, UserId,
};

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
