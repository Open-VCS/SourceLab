package repoapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func setPublicVisibility(t *testing.T, m *instanceconfig.Manager, open bool) {
	t.Helper()
	flag, _ := json.Marshal(open)
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.AllowUserPublicVisibilityKey: flag}); err != nil {
		t.Fatal(err)
	}
}

func TestPublicVisibilityPolicyAppliesToCreationRecoveryAndChanges(t *testing.T) {
	db := newTestDB(t)
	if _, err := db.Exec("ALTER TABLE users ADD COLUMN is_admin BOOLEAN NOT NULL DEFAULT FALSE"); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "instance.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{"repositories.default_visibility": json.RawMessage(`"public"`)}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	cli := &fakeCLI{}
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: t.TempDir(), Configuration: m})
	path := "/api/v1/projects/" + seed.ProjectID + "/repos"
	existingID, _ := insertRepositoryWithSlug(t, db, seed, "existing", "public")
	legacy, _ := insertRepositoryWithSlug(t, db, seed, "legacy", "public")
	if _, err := db.Exec("UPDATE repositories SET provisioning_state='failed' WHERE id=?", legacy); err != nil {
		t.Fatal(err)
	}
	check := func(method, path, actor string, body any, want int, message string) {
		t.Helper()
		rec := request(t, mux, method, path, actor, body)
		if rec.Code != want || !strings.Contains(rec.Body.String(), message) {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, want, rec.Body)
		}
	}
	denied := "only instance administrators can make repositories public"
	setPublicVisibility(t, m, false)
	check("POST", path, seed.OwnerID, map[string]string{"slug": "direct-public", "visibility": "public"}, 403, denied)
	check("POST", path, seed.OwnerID, map[string]string{"slug": "inherited-public"}, 403, denied)
	check("POST", path, seed.OwnerID, map[string]string{"slug": ".sourcelab"}, 403, denied)
	check("POST", path, seed.OwnerID, map[string]string{"slug": "legacy", "visibility": "private"}, 403, denied)
	if len(cli.calls) != 0 {
		t.Fatal("denied public creation started native provisioning")
	}
	check("POST", path, seed.OwnerID, map[string]string{"slug": "allowed-private", "visibility": "private"}, 201, `"visibility":"private"`)
	repoPath := "/api/v1/repos/" + existingID
	check("GET", repoPath, "", nil, 200, `"visibility":"public"`)
	check("PATCH", repoPath, seed.OwnerID, map[string]string{"visibility": "public", "description": "Public was unchanged"}, 200, "Public was unchanged")
	check("PATCH", repoPath, seed.OwnerID, map[string]string{"visibility": "private"}, 200, `"visibility":"private"`)
	check("PATCH", repoPath, seed.OwnerID, map[string]string{"visibility": "public"}, 403, denied)
	check("GET", repoPath, "", nil, 404, "")
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id IN (?,?)", seed.OutsiderID, seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	check("POST", path, seed.OutsiderID, map[string]string{"slug": "outside", "visibility": "public"}, 403, "insufficient permissions")
	check("PATCH", repoPath, seed.OutsiderID, map[string]string{"visibility": "public"}, 403, "insufficient permissions")
	check("PATCH", repoPath, seed.OwnerID, map[string]string{"visibility": "public"}, 200, `"visibility":"public"`)
	check("POST", path, seed.OwnerID, map[string]string{"slug": "admin-public", "visibility": "public"}, 201, `"visibility":"public"`)
	setPublicVisibility(t, m, true)
	if _, err := db.Exec("UPDATE users SET is_admin=FALSE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	check("POST", path, seed.OwnerID, map[string]string{"slug": "ordinary-public", "visibility": "public"}, 201, `"visibility":"public"`)
}

type visibilityIntercept struct {
	fakeCLI
	beforeCreate func()
}

func (c *visibilityIntercept) Create(ctx context.Context, dir, name string) (string, error) {
	c.beforeCreate()
	return c.fakeCLI.Create(ctx, dir, name)
}

func TestPublicVisibilityPolicyRechecksBeforePublishingNativeProvision(t *testing.T) {
	db := newTestDB(t)
	if _, err := db.Exec("ALTER TABLE users ADD COLUMN is_admin BOOLEAN NOT NULL DEFAULT FALSE"); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "instance.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cli := &visibilityIntercept{beforeCreate: func() { setPublicVisibility(t, m, false) }}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: t.TempDir(), Configuration: m})
	result := request(t, mux, "POST", "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "in-flight-public", "visibility": "public"})
	if result.Code != 403 || !strings.Contains(result.Body.String(), "only instance administrators") || len(cli.calls) != 1 {
		t.Fatalf("in-flight native attempt bypassed policy: %d %s calls %v", result.Code, result.Body, cli.calls)
	}
	var published, receipt int
	if err := db.QueryRow("SELECT COUNT(*) FROM repositories WHERE slug='in-flight-public'").Scan(&published); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_creations WHERE slug='in-flight-public'").Scan(&receipt); err != nil {
		t.Fatal(err)
	}
	if published != 0 || receipt != 1 {
		t.Fatalf("published=%d retained receipts=%d", published, receipt)
	}
	var visibility string
	if err := db.QueryRow("SELECT visibility FROM repository_creations WHERE slug='in-flight-public'").Scan(&visibility); err != nil || visibility != "public" {
		t.Fatalf("interrupted creation did not pin visibility: %q %v", visibility, err)
	}
	if _, err := db.Exec("UPDATE teams SET default_repository_visibility='private' WHERE id=?", seed.TeamNamespaceID); err != nil {
		t.Fatal(err)
	}
	result = request(t, mux, "POST", "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, map[string]string{"slug": "in-flight-public"})
	if result.Code != 403 || !strings.Contains(result.Body.String(), "only instance administrators") || len(cli.calls) != 1 {
		t.Fatalf("omitted retry ignored its pinned visibility: %d %s calls %v", result.Code, result.Body, cli.calls)
	}
}

func TestTeamPrivateVisibilityRestrictsCreationRecoveryAndChanges(t *testing.T) {
	db := newTestDB(t)
	if _, err := db.Exec("ALTER TABLE users ADD COLUMN is_admin BOOLEAN NOT NULL DEFAULT FALSE"); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	change := func(required bool) {
		t.Helper()
		if _, err := db.Exec("UPDATE teams SET require_private_repositories=?, default_repository_visibility='public' WHERE id=?", required, seed.TeamNamespaceID); err != nil {
			t.Fatal(err)
		}
	}
	change(false)
	cli := &visibilityIntercept{beforeCreate: func() { change(true) }}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: t.TempDir()})
	create := "/api/v1/projects/" + seed.ProjectID + "/repos"
	alreadyPublic, _ := insertRepositoryWithSlug(t, db, seed, "previously-public", "public")
	held := map[string]string{"slug": "retained-public", "visibility": "public"}
	check := func(method, path, actor string, body any, want int, message string) {
		t.Helper()
		r := request(t, mux, method, path, actor, body)
		if r.Code != want || !strings.Contains(r.Body.String(), message) {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, r.Code, want, r.Body)
		}
	}
	const denied = "this Team requires private repositories"
	check("POST", create, seed.OwnerID, held, 403, denied)
	cli.beforeCreate = func() {}
	check("POST", create, seed.OwnerID, map[string]string{"slug": held["slug"]}, 403, denied)
	check("POST", create, seed.OwnerID, map[string]string{"slug": ".sourcelab"}, 403, denied)
	check("POST", create, seed.OwnerID, map[string]string{"slug": "explicit-public", "visibility": "public"}, 403, denied)
	if len(cli.calls) != 1 {
		t.Fatalf("expected only the existing native provisioning attempt, got %d", len(cli.calls))
	}
	check("POST", create, seed.OwnerID, map[string]string{"slug": "applies-private"}, 201, `"visibility":"private"`)
	repo := "/api/v1/repos/" + alreadyPublic
	check("GET", repo, "", nil, 200, `"visibility":"public"`)
	check("PATCH", repo, seed.OwnerID, map[string]string{"description": "still public"}, 200, "still public")
	check("PATCH", repo, seed.OwnerID, map[string]string{"visibility": "private"}, 200, `"visibility":"private"`)
	check("PATCH", repo, seed.OwnerID, map[string]string{"visibility": "public"}, 403, denied)
	check("GET", repo+"/settings", seed.OwnerID, nil, 200, `"team_requires_private":true`)
	change(false)
	check("PATCH", repo, seed.OwnerID, map[string]string{"visibility": "public"}, 200, `"visibility":"public"`)
	check("POST", create, seed.OwnerID, map[string]string{"slug": "restored-public-default"}, 201, `"visibility":"public"`)
}
