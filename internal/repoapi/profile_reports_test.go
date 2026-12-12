package repoapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/adminapi"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestPublicProfileReportsShareModerationWithoutDisclosingPrivateProfiles(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "reports.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	if _, err := db.Exec("UPDATE users SET is_admin = TRUE WHERE id = ?", seed.OutsiderID); err != nil {
		t.Fatal(err)
	}
	repository, _ := insertActiveRepository(t, db, seed, "public")
	caller := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil }
	mux := http.NewServeMux()
	RegisterWithCLI(mux, db, caller, nil, t.TempDir())
	adminapi.Register(mux, db, caller, adminapi.Options{})
	hit := func(method, path, actor string, body any, wanted int) string {
		t.Helper()
		rec := request(t, mux, method, path, actor, body)
		if rec.Code != wanted {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, wanted, rec.Body.String())
		}
		if strings.HasPrefix(path, "/api/v1/admin/repository-reports") && rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("cacheable moderation response: %s", path)
		}
		return rec.Body.String()
	}
	const queue = "/api/v1/admin/repository-reports"
	const public = "/api/v1/users/owner/profile/report"
	const reason = "Please review the public profile contents."
	body := map[string]string{"category": "abuse", "reason": reason}
	hit("POST", public, "", body, 401)
	hidden := hit("POST", public, seed.OutsiderID, body, 404)
	missing := hit("POST", "/api/v1/users/not-an-account/profile/report", seed.OutsiderID, body, 404)
	if hidden != missing {
		t.Fatalf("hidden profile exposed: %s != %s", hidden, missing)
	}
	hit("PUT", "/api/v1/user/profile", seed.OwnerID, map[string]any{"published": true}, 200)
	hit("POST", public, seed.OwnerID, body, 422)
	hit("POST", public, seed.OutsiderID, body, 204)
	hit("POST", public, seed.OutsiderID, body, 409)
	hit("POST", "/api/v1/repos/"+repository+"/report", seed.OutsiderID, body, 204)

	denied := hit("GET", queue+"?target=all", seed.OwnerID, nil, 403)
	if strings.Contains(denied, reason) {
		t.Fatal("ordinary account received report data")
	}
	list := func(query string, wanted int) string {
		t.Helper()
		return hit("GET", queue+query, seed.OutsiderID, nil, wanted)
	}
	if got := list("", 200); strings.Contains(got, "profile_username") || !strings.Contains(got, repository) {
		t.Fatalf("legacy list contract changed: %s", got)
	}
	if got := list("?target=all", 200); !strings.Contains(got, "profile_username") || !strings.Contains(got, repository) {
		t.Fatalf("mixed queue did not include both types: %s", got)
	}
	list("?target=unknown", 422)
	got := list("?target=profile", 200)
	var result struct {
		Items []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(got), &result); err != nil || len(result.Items) != 1 ||
		!strings.Contains(got, `"profile_username":"owner"`) || strings.Contains(got, "repository_id") || strings.Contains(got, "repository_path") ||
		strings.Contains(got, seed.OutsiderID) || strings.Contains(got, seed.OwnerID) {
		t.Fatalf("unsafe or incorrect profile moderation list: %s", got)
	}

	id := queue + "/" + result.Items[0].ID
	hit("PATCH", id, seed.OwnerID, map[string]string{"status": "dismissed"}, 403)
	hit("PATCH", id, seed.OutsiderID, map[string]string{"status": "dismissed"}, 204)
	hit("GET", "/api/v1/users/owner/profile", "", nil, 200)
	if got := list("?target=profile&status=dismissed", 200); !strings.Contains(got, reason) {
		t.Fatalf("dismissed profile absent: %s", got)
	}

	// One shared budget: two submissions and three more unrelated repository reports.
	for range 3 {
		repoID, _ := insertActiveRepository(t, db, seed, "public")
		hit("POST", "/api/v1/repos/"+repoID+"/report", seed.OutsiderID, body, 204)
	}
	hit("POST", public, seed.OutsiderID, body, 429)
	hit("PUT", "/api/v1/user/profile", seed.OwnerID, map[string]any{"published": false}, 200)
	hit("POST", public, seed.OutsiderID, body, 404)
	hit("PUT", "/api/v1/user/profile", seed.OwnerID, map[string]any{"published": true}, 200)
	if _, err := db.Exec("UPDATE users SET suspended = TRUE WHERE id = ?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	hit("POST", public, seed.OutsiderID, body, 404)
}
