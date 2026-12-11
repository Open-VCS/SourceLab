package repoapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestRepositoryCreationPolicyRestrictsButNeverGrantsProjectAccess(t *testing.T) {
	db := newTestDB(t)
	if _, err := db.Exec("ALTER TABLE users ADD COLUMN is_admin BOOLEAN NOT NULL DEFAULT FALSE"); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "instance.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	cli := &fakeCLI{}
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: t.TempDir(), Configuration: m})
	path := "/api/v1/projects/" + seed.ProjectID + "/repos"
	check := func(actor, slug string, want int, text string) {
		t.Helper()
		resp := request(t, mux, "POST", path, actor, map[string]any{"slug": slug, "initialize_readme": true})
		if resp.Code != want || !strings.Contains(resp.Body.String(), text) {
			t.Fatalf("create %s returned %d: %s", slug, resp.Code, resp.Body)
		}
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.AllowUserRepositoryCreationKey: json.RawMessage("false"),
	}); err != nil {
		t.Fatal(err)
	}
	check("", "anonymous", 401, "")
	check(seed.OwnerID, "policy-denied", 403, "only instance administrators")
	if len(cli.calls) != 0 {
		t.Fatal("blocked creation attempted native provisioning")
	}
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", seed.OutsiderID); err != nil {
		t.Fatal(err)
	}
	check(seed.OutsiderID, "not-a-project-member", 403, "insufficient permissions")
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	if resp := request(t, mux, "POST", path, seed.OwnerID, map[string]string{"slug": "administrator-owner"}); resp.Code != 201 {
		t.Fatalf("admin with project authority = %d: %s", resp.Code, resp.Body)
	}
	if _, err := db.Exec("UPDATE users SET is_admin=FALSE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.AllowUserRepositoryCreationKey: json.RawMessage("true"),
		instanceconfig.AllowUserAccessGroupCreationKey:       json.RawMessage("false"),
	}); err != nil {
		t.Fatal(err)
	}
	// Team restrictions never gate repository creation. Omit optional initial
	// files here: this path uses a lightweight fake Lore adapter.
	resp := request(t, mux, "POST", path, seed.OwnerID, map[string]string{"slug": "policy-allowed"})
	if resp.Code != 201 {
		t.Fatalf("enabled create = %d: %s", resp.Code, resp.Body)
	}
}
