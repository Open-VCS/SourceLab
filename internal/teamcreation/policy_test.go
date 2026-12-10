package teamcreation

import (
	"errors"
	"github.com/google/uuid"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func fixture(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "team.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := db.DB()
	t.Cleanup(func() { _ = sql.Close() })
	if err = db.AutoMigrate(&Policy{}, &AllowedCreator{}, &Lineage{}, &Audit{}); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"CREATE TABLE users (id text primary key,suspended boolean)",
		"CREATE TABLE organisations (id text primary key)",
		"CREATE TABLE projects (id text primary key, organisation_id text)",
		"CREATE TABLE organisation_teams (id text primary key,organisation_id text,owner_membership_id text)",
		"CREATE TABLE organisation_team_members (team_id text,membership_id text)",
		"CREATE TABLE organisation_team_repositories (team_id text,repository_id text,generation integer)",
		"CREATE TABLE memberships (id text primary key,user_id text,organisation_id text,role text)",
		"CREATE TABLE repositories (id text primary key,project_id text,archived boolean)",
		"INSERT INTO organisations VALUES ('studio'),('foreign')",
		"INSERT INTO projects VALUES ('movie','studio'),('personal','studio'),('foreign-project','foreign')",
		"INSERT INTO organisation_teams VALUES ('animation','studio','developer-id'),('other-team','studio',NULL),('foreign-team','foreign','external-id')",
		"INSERT INTO users VALUES ('developer',FALSE),('guest',FALSE),('owner',FALSE),('inactive',TRUE),('external',FALSE)",
		"INSERT INTO memberships VALUES ('developer-id','developer','studio','developer'),('guest-id','guest','studio','guest'),('owner-id','owner','studio','owner'),('inactive-id','inactive','studio','developer'),('external-id','external','foreign','owner')",
		"INSERT INTO organisation_team_members VALUES ('animation','developer-id'),('animation','guest-id'),('animation','owner-id'),('animation','inactive-id'),('animation','external-id')",
	} {
		if err = db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}
func TestNamedDelegationNeverAppliesOutsideExactProjectAndMembership(t *testing.T) {
	db := fixture(t)
	if err := db.Create(&Policy{ProjectID: "movie", OrganisationID: "studio", TeamID: "animation", Revision: "r1"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"developer-id", "guest-id", "inactive-id", "external-id"} { // even if a malformed API write were present
		if err := db.Create(&AllowedCreator{ProjectID: "movie", MembershipID: id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	expect := func(p, o, actor string, governed, allowed bool) {
		t.Helper()
		d, err := Check(db, p, o, actor)
		if err != nil || d.Governed != governed || d.Allowed != allowed {
			t.Fatalf("%s/%s/%s got %+v err=%v", o, p, actor, d, err)
		}
	}
	expect("movie", "studio", "developer", true, true)
	expect("movie", "studio", "owner", true, false)
	expect("movie", "studio", "guest", true, false)
	expect("movie", "studio", "inactive", true, false)
	expect("movie", "studio", "external", true, false)
	expect("movie", "foreign", "developer", true, false)
	expect("personal", "studio", "developer", false, false)
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM organisation_team_members WHERE membership_id='developer-id'").Error; err != nil {
			return err
		}
		return PruneOnTeamChange(tx, "animation")
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO organisation_team_members VALUES ('animation','developer-id')").Error; err != nil {
		t.Fatal(err)
	}
	expect("movie", "studio", "developer", true, false)
}
func TestPolicyManagersCannotRebindOutsideOrganisationAuthority(t *testing.T) {
	db := fixture(t)
	dev, guest := uuid.NewString(), uuid.NewString()
	for _, pair := range [][2]string{{"developer-id", dev}, {"guest-id", guest}} {
		for _, q := range []string{"UPDATE memberships SET id=? WHERE id=?", "UPDATE organisation_team_members SET membership_id=? WHERE membership_id=?", "UPDATE organisation_teams SET owner_membership_id=? WHERE owner_membership_id=?"} {
			if err := db.Exec(q, pair[1], pair[0]).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	now := time.Now()
	ownerChange := Change{TeamID: "animation", Allow: []string{dev}}
	if _, err := SavePolicy(db, "studio", "movie", "developer", ownerChange, now); !errors.Is(err, ErrPermissions) {
		t.Fatalf("team owner self-delegated: %v", err)
	}
	if _, err := SavePolicy(db, "studio", "movie", "owner", Change{TeamID: "foreign-team", Allow: []string{dev}}, now); !errors.Is(err, ErrTeam) {
		t.Fatalf("cross-org team attached: %v", err)
	}
	policy, err := SavePolicy(db, "studio", "movie", "owner", ownerChange, now)
	if err != nil {
		t.Fatalf("legal delegation failed: %v", err)
	}
	if _, err := SavePolicy(db, "studio", "movie", "developer", Change{ExpectedRevision: policy.Revision}, now); !errors.Is(err, ErrPermissions) {
		t.Fatalf("delegate disabled governing team: %v", err)
	}
	if _, err := SavePolicy(db, "studio", "movie", "developer", Change{ExpectedRevision: policy.Revision, TeamID: "animation", Allow: []string{guest}}, now); !errors.Is(err, ErrAssignment) {
		t.Fatalf("guest delegation accepted: %v", err)
	}
	if _, err := SavePolicy(db, "studio", "movie", "developer", Change{TeamID: "animation"}, now); !errors.Is(err, ErrRevision) {
		t.Fatalf("stale policy mutation accepted: %v", err)
	}
	if _, err := SavePolicy(db, "studio", "movie", "developer", Change{ExpectedRevision: policy.Revision, TeamID: "animation"}, now); err != nil {
		t.Fatalf("designated team owner couldn't update list: %v", err)
	}
	d, err := Check(db, "movie", "studio", "developer")
	if err != nil || !d.Governed || d.Allowed {
		t.Fatalf("empty allowlist did not lock creation: %+v %v", d, err)
	}
	var n int64
	if err = db.Model(&Audit{}).Where("project_id=?", "movie").Count(&n).Error; err != nil || n != 2 {
		t.Fatalf("bad mutation audit count: %d %v", n, err)
	}
}
