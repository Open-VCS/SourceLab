package repoapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
	"github.com/google/uuid"
)

func TestTeamNamespaceWebhookManagementAndScope(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repo, _ := insertRepositoryWithSlug(t, db, seed, "hook-scope", "private")
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, nil, Options{Root: t.TempDir(), MirrorSecretKey: []byte(strings.Repeat("key", 20))})
	root := "/api/v1/teams/" + seed.TeamNamespaceID + "/webhooks"
	key := strings.Repeat("fixture", 8)
	input := map[string]string{"url": "https://ci.example.test/releases", "secret": key}
	check := func(method, path, user string, payload any, want int) {
		t.Helper()
		r := request(t, mux, method, path, user, payload)
		if r.Code != want || strings.Contains(r.Body.String(), key) {
			t.Fatalf("%s %s: %d want %d: %s", method, path, r.Code, want, r.Body)
		}
	}
	check(http.MethodGet, root, "", nil, 401)
	check(http.MethodPost, root, seed.OutsiderID, input, 404)
	response := request(t, mux, http.MethodPost, root, seed.OwnerID, input)
	if response.Code != 201 || strings.Contains(response.Body.String(), key) {
		t.Fatalf("create: %d %s", response.Code, response.Body)
	}
	hook := decode[repositoryhook.Endpoint](t, response)
	p := root + "/" + hook.ID
	check(http.MethodPost, p+"/ping", seed.OwnerID, nil, 202)
	check(http.MethodGet, p+"/deliveries", seed.OutsiderID, nil, 404)
	check(http.MethodGet, "/api/v1/repos/"+repo+"/webhooks/"+hook.ID+"/deliveries", seed.OwnerID, nil, 404)
	check(http.MethodGet, p+"/deliveries", seed.OwnerID, nil, 200)
	if _, err := db.Exec("UPDATE memberships SET role='developer' WHERE team_id=? AND user_id=?", seed.TeamNamespaceID, seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO memberships VALUES (?,?,?,?,?)", uuid.NewString(), seed.TeamNamespaceID, seed.OutsiderID, "owner", nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	check(http.MethodGet, root, seed.OwnerID, nil, 404)
	check(http.MethodPost, p+"/ping", seed.OutsiderID, nil, 409)
	check(http.MethodDelete, p, seed.OutsiderID, nil, 204)
}
