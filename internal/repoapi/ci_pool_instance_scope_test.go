package repoapi

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/cijob"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestInstancePoolOptInIsRepositoryAndLeaseBound(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "scope.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&cijob.PoolShareGrant{}); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if err := db.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE users (id TEXT PRIMARY KEY, is_admin BOOLEAN, suspended BOOLEAN)")
	exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, lore_repository_id TEXT, access_group_grant_generation INTEGER, archived BOOLEAN, provisioning_state TEXT)")
	exec("INSERT INTO users VALUES ('operator', TRUE, FALSE), ('member', FALSE, FALSE)")
	exec("INSERT INTO repositories VALUES ('repo-a','native-a',1,FALSE,'active'), ('repo-b','native-b',1,FALSE,'active')")
	if err := requireCIInstanceRunnerIssuer(t.Context(), db, "operator"); err != nil {
		t.Fatal(err)
	}
	if err := requireCIInstanceRunnerIssuer(t.Context(), db, "member"); !errors.Is(err, errStatusScope) {
		t.Fatalf("nonadmin got instance authority: %v", err)
	}
	exec("UPDATE users SET suspended=TRUE WHERE id='operator'")
	if err := requireCIInstanceRunnerIssuer(t.Context(), db, "operator"); !errors.Is(err, errStatusScope) {
		t.Fatalf("suspended operator retained authority: %v", err)
	}

	check := func(repo, native, scope, scopeID, leaseGrant, want string) {
		t.Helper()
		got, err := lookupCIPoolShareGrant(t.Context(), db, repo, native, scope, scopeID, leaseGrant)
		if want == "" {
			if !errors.Is(err, errStatusScope) {
				t.Fatalf("made ineligible work visible: %v (%v)", got.ID, err)
			}
		} else if err != nil || got.ID != want {
			t.Fatalf("allowed grant = %q, %v; wanted %q", got.ID, err, want)
		}
	}
	check("repo-a", "native-a", ciSharedInstance, "", "", "")
	exec("INSERT INTO ci_pool_share_grants (id,repository_id,scope,scope_id,native_id,generation) VALUES (?,?,?,?,?,?)", "grant-1", "repo-a", ciSharedInstance, "", "native-a", 1)
	check("repo-a", "native-a", ciSharedInstance, "", "", "grant-1")
	check("repo-b", "native-b", ciSharedInstance, "", "", "")
	check("repo-a", "native-b", ciSharedInstance, "", "", "")
	check("repo-a", "native-a", ciSharedTeam, "team-1", "", "")
	exec("UPDATE repositories SET archived=TRUE WHERE id='repo-a'")
	check("repo-a", "native-a", ciSharedInstance, "", "grant-1", "")
	exec("UPDATE repositories SET archived=FALSE, access_group_grant_generation=2 WHERE id='repo-a'")
	check("repo-a", "native-a", ciSharedInstance, "", "grant-1", "")
	exec("DELETE FROM ci_pool_share_grants")
	exec("INSERT INTO ci_pool_share_grants (id,repository_id,scope,scope_id,native_id,generation) VALUES (?,?,?,?,?,?)", "grant-2", "repo-a", ciSharedInstance, "", "native-a", 2)
	check("repo-a", "native-a", ciSharedInstance, "", "grant-1", "")
	check("repo-a", "native-a", ciSharedInstance, "", "", "grant-2")
	exec("UPDATE repositories SET lore_repository_id='replacement-native' WHERE id='repo-a'")
	check("repo-a", "native-a", ciSharedInstance, "", "grant-2", "")
}
