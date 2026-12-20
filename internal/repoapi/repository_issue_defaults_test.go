package repoapi

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestRepositoryCreationKeepsIssueDefaultAfterRetainedAttempt(t *testing.T) {
	for _, oldReceipt := range []bool{false, true} {
		name := "pinned_issues_off"
		if oldReceipt {
			name = "legacy_receipt_without_issue_default"
		}
		t.Run(name, func(t *testing.T) {
			db := newTestDB(t)
			if _, err := db.Exec("ALTER TABLE users ADD COLUMN is_admin BOOLEAN NOT NULL DEFAULT FALSE"); err != nil {
				t.Fatal(err)
			}
			seed := seedBase(t, db)
			if _, err := db.Exec("UPDATE teams SET default_repository_issues_enabled=FALSE WHERE id=?", seed.TeamNamespaceID); err != nil {
				t.Fatal(err)
			}
			m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "instance.toml"), instanceconfig.Options{})
			if err != nil {
				t.Fatal(err)
			}
			setPublicVisibility(t, m, true)
			cli := &visibilityIntercept{beforeCreate: func() { setPublicVisibility(t, m, false) }}
			mux := http.NewServeMux()
			RegisterWithOptions(mux, db, testUserID, cli, Options{Root: t.TempDir(), Configuration: m})
			route := "/api/v1/projects/" + seed.ProjectID + "/repos"
			input := map[string]string{"slug": "resumed-with-issue-default", "visibility": "public"}
			first := request(t, mux, "POST", route, seed.OwnerID, input)
			if first.Code != http.StatusForbidden {
				t.Fatalf("expected retained creation, got %d %s", first.Code, first.Body)
			}
			var id string
			var pinned *bool
			if err := db.QueryRow("SELECT repository_id,issues_enabled FROM repository_creations WHERE slug=?", input["slug"]).Scan(&id, &pinned); err != nil {
				t.Fatal(err)
			}
			if pinned == nil || *pinned {
				t.Fatalf("expected a stored disabled issue default, got %v", pinned)
			}
			if oldReceipt {
				if _, err := db.Exec("UPDATE repository_creations SET issues_enabled=NULL WHERE repository_id=?", id); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Exec("UPDATE teams SET default_repository_issues_enabled=TRUE WHERE id=?", seed.TeamNamespaceID); err != nil {
				t.Fatal(err)
			}
			setPublicVisibility(t, m, true)
			cli.beforeCreate = func() {}
			retry := request(t, mux, "POST", route, seed.OwnerID, input)
			if retry.Code != http.StatusCreated {
				t.Fatalf("retry failed: %d %s", retry.Code, retry.Body)
			}
			var storedID string
			var enabled bool
			if err := db.QueryRow("SELECT id,issues_enabled FROM repositories WHERE slug=?", input["slug"]).Scan(&storedID, &enabled); err != nil {
				t.Fatal(err)
			}
			if storedID != id || enabled != oldReceipt {
				t.Fatalf("wanted same repository ID with issues enabled=%t; id match=%t, enabled=%t", oldReceipt, storedID == id, enabled)
			}
			fresh := request(t, mux, "POST", route, seed.OwnerID, map[string]string{"slug": "fresh-issue-default", "visibility": "private"})
			if fresh.Code != http.StatusCreated {
				t.Fatalf("fresh creation failed: %d %s", fresh.Code, fresh.Body)
			}
			if err := db.QueryRow("SELECT issues_enabled FROM repositories WHERE slug='fresh-issue-default'").Scan(&enabled); err != nil || !enabled {
				t.Fatalf("fresh repository did not inherit the new default: %t (%v)", enabled, err)
			}
		})
	}
}
