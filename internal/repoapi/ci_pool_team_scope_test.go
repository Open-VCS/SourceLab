package repoapi

import (
	"context"
	"errors"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestCITeamRunnerScope(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	teamID := uuid.NewString()
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	siblingID, _ := insertActiveRepository(t, db, seed, "private")
	nativeID, siblingNativeID := "test-exact-native-id", "test-sibling-native-id"
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("ALTER TABLE organisation_team_repositories ADD COLUMN assignment_epoch TEXT NOT NULL DEFAULT ''")
	exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", nativeID, repoID)
	exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", siblingNativeID, siblingID)
	exec("INSERT INTO organisation_teams (id,organisation_id) VALUES (?,?)", teamID, seed.OrgID)
	exec("INSERT INTO organisation_team_repositories (team_id,repository_id,generation) VALUES (?,?,0)", teamID, repoID)

	server := Server{remote: "lore://example.test", lore: &fakeCLI{},
		tokens: TokenProviderFunc(func(context.Context, string) (string, error) {
			return "", errors.New("scope checks must not request a Lore token")
		})}
	authority := ciTeamRunnerAuthority{ActorID: seed.OwnerID, OrganisationID: seed.OrgID, TeamID: teamID}
	consent := ciTeamRepoConsent{TeamID: teamID, RepositoryID: repoID}
	expectDeny := func(err error) {
		t.Helper()
		if !errors.Is(err, errStatusScope) {
			t.Fatalf("expected scope denial, got %v", err)
		}
	}
	check := func() error { return server.ciTeamRunnerScope(ctx, orm, authority, repoID, nativeID, &consent, false) }
	if err := ciTeamRunnerOwner(ctx, orm, authority, false); err != nil {
		t.Fatal(err)
	}
	if err := orm.Transaction(func(tx *gorm.DB) error {
		return server.ciTeamRunnerScope(ctx, tx, authority, repoID, nativeID, &consent, true)
	}); err != nil {
		t.Fatal(err)
	}
	expectDeny(server.ciTeamRunnerScope(ctx, orm, authority, repoID, nativeID, nil, false))
	expectDeny(server.ciTeamRunnerScope(ctx, orm, authority, repoID, "different", &consent, false))
	expectDeny(server.ciTeamRunnerScope(ctx, orm, authority, siblingID, siblingNativeID, &consent, false))
	siblingConsent := ciTeamRepoConsent{TeamID: teamID, RepositoryID: siblingID}
	expectDeny(server.ciTeamRunnerScope(ctx, orm, authority, siblingID, siblingNativeID, &siblingConsent, false))
	exec("INSERT INTO organisation_team_repositories (team_id,repository_id,generation) VALUES (?,?,0)", teamID, siblingID)
	expectDeny(server.ciTeamRunnerScope(ctx, orm, authority, siblingID, siblingNativeID, nil, false))
	if err := server.ciTeamRunnerScope(ctx, orm, authority, siblingID, siblingNativeID, &siblingConsent, false); err != nil {
		t.Fatal(err)
	}
	wrongTeamConsent := ciTeamRepoConsent{TeamID: uuid.NewString(), RepositoryID: repoID}
	expectDeny(server.ciTeamRunnerScope(ctx, orm, authority, repoID, nativeID, &wrongTeamConsent, false))
	wrongOrgAuthority := ciTeamRunnerAuthority{ActorID: seed.OwnerID, OrganisationID: uuid.NewString(), TeamID: teamID}
	expectDeny(ciTeamRunnerOwner(ctx, orm, wrongOrgAuthority, false))
	expectDeny(server.ciTeamRunnerScope(ctx, orm, wrongOrgAuthority, repoID, nativeID, &consent, false))

	exec("UPDATE memberships SET role='maintainer' WHERE user_id=?", seed.OwnerID)
	expectDeny(ciTeamRunnerOwner(ctx, orm, authority, false))
	expectDeny(check())
	exec("UPDATE memberships SET role='owner' WHERE user_id=?", seed.OwnerID)

	exec("UPDATE users SET suspended=TRUE WHERE id=?", seed.OwnerID)
	expectDeny(ciTeamRunnerOwner(ctx, orm, authority, false))
	expectDeny(check())
	exec("UPDATE users SET suspended=FALSE WHERE id=?", seed.OwnerID)

	exec("UPDATE repositories SET archived=TRUE WHERE id=?", repoID)
	expectDeny(check())
	exec("UPDATE repositories SET archived=FALSE, provisioning_state='pending' WHERE id=?", repoID)
	expectDeny(check())
	exec("UPDATE repositories SET provisioning_state='active', lore_repository_id=NULL WHERE id=?", repoID)
	expectDeny(check())
	exec("UPDATE repositories SET lore_repository_id=?,team_grant_generation=1 WHERE id=?", nativeID, repoID)
	expectDeny(check())
	exec("UPDATE organisation_team_repositories SET generation=1 WHERE repository_id=?", repoID)
	expectDeny(check()) // A fresh assignment cannot revive prior-generation consent.
	consent.Generation = 1
	if err := check(); err != nil {
		t.Fatal(err)
	}

	exec("UPDATE organisation_team_repositories SET assignment_epoch='relinked' WHERE repository_id=?", repoID)
	expectDeny(check())
	consent.AssignmentEpoch = "relinked"
	if err := check(); err != nil {
		t.Fatal(err)
	}

	otherOrgID := uuid.NewString()
	exec("INSERT INTO organisations (id,slug,name,created_at) VALUES (?, 'other', 'Other', '')", otherOrgID)
	exec("UPDATE projects SET organisation_id=? WHERE id=?", otherOrgID, seed.ProjectID)
	expectDeny(check()) // Stale or malformed cross-org links are not sufficient.
	exec("UPDATE projects SET organisation_id=? WHERE id=?", seed.OrgID, seed.ProjectID)
	exec("DELETE FROM organisation_team_repositories WHERE team_id=?", teamID)
	expectDeny(check())
	if err := ciTeamRunnerOwner(ctx, orm, authority, false); err != nil {
		t.Fatal(err) // An owner can still manage the runner without assignments.
	}
	exec("DELETE FROM organisation_teams WHERE id=?", teamID)
	expectDeny(ciTeamRunnerOwner(ctx, orm, authority, false))
	expectDeny(check())
}
