package projectapi

import "testing"

func TestRolePermissionMatrix(t *testing.T) {
	all := []permission{
		permissionViewRepository,
		permissionCreateIssue,
		permissionCommentOnIssue,
		permissionPushRepository,
		permissionManageProject,
		permissionAdministerRepository,
		permissionManageMemberships,
		permissionManageTeamNamespace,
	}
	expected := map[role]map[permission]bool{
		roleGuest: {
			permissionViewRepository: true,
		},
		roleReporter: {
			permissionViewRepository: true,
			permissionCreateIssue:    true,
			permissionCommentOnIssue: true,
		},
		roleDeveloper: {
			permissionViewRepository: true,
			permissionCreateIssue:    true,
			permissionCommentOnIssue: true,
			permissionPushRepository: true,
		},
		roleMaintainer: {
			permissionViewRepository:       true,
			permissionCreateIssue:          true,
			permissionCommentOnIssue:       true,
			permissionPushRepository:       true,
			permissionManageProject:        true,
			permissionAdministerRepository: true,
		},
		roleOwner: {
			permissionViewRepository:       true,
			permissionCreateIssue:          true,
			permissionCommentOnIssue:       true,
			permissionPushRepository:       true,
			permissionManageProject:        true,
			permissionAdministerRepository: true,
			permissionManageMemberships:    true,
			permissionManageTeamNamespace:  true,
		},
	}
	for r, allowed := range expected {
		for _, p := range all {
			if got := r.allows(p); got != allowed[p] {
				t.Errorf("role %s permission %d = %v, want %v", r, p, got, allowed[p])
			}
		}
	}
	if role("wizard").allows(permissionViewRepository) {
		t.Error("unknown role should grant nothing")
	}
}

func TestParseRole(t *testing.T) {
	for _, r := range []role{roleGuest, roleReporter, roleDeveloper, roleMaintainer, roleOwner} {
		got, ok := parseRole(string(r))
		if !ok || got != r {
			t.Errorf("parseRole(%q) = %q, %v", r, got, ok)
		}
	}
	if _, ok := parseRole("wizard"); ok {
		t.Error("parseRole accepted unknown role")
	}
}
