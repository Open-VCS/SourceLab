use sourcelab_tokens::{LoreScope, LoreScopeSet};

#[test]
fn scopes_canonicalize_write_to_read_and_write() {
    // Given a requested elevated token scope
    let scopes = LoreScopeSet::from_requested([LoreScope::Write]).expect("valid scopes");

    // When it is serialized for persistence
    let serialized = scopes.as_str();

    // Then write implies read in a stable canonical representation
    assert_eq!(serialized, "lore:read lore:write");
}

#[test]
fn scopes_reject_empty_sets() {
    // Given no requested scopes
    let requested: [LoreScope; 0] = [];

    // When the set is parsed
    let result = LoreScopeSet::from_requested(requested);

    // Then token creation is rejected
    assert!(result.is_err());
}
