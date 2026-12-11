package repositoryacl

// LinkedRead matches ownership, a direct collaborator grant, or the
// repository project's teamNamespace membership. The outer repository table
// must be aliased r. Bind the returned values through GORM, which expands the
// role lists for the configured dialect. EXISTS keeps multiple grants from
// duplicating rows before a LIMIT, pagination, or an aggregate.
//
// The caller separately decides whether public visibility counts, filters
// provisioning state, and ensures actorID is the current authenticated user.
func LinkedRead(actorID string) (string, []any) {
	direct, membership := Canonical.roles(ViewRepository)
	return grantSQL("r", "?", "?", "?", false), []any{actorID, actorID, direct, actorID, membership}
}
