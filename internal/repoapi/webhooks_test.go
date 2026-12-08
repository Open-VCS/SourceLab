package repoapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/google/uuid"
)

func TestWebhookAdministrationAndQueuedPing(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repo, _ := insertRepositoryWithSlug(t, db, seed, "hook-project", "private")
	other, _ := insertRepositoryWithSlug(t, db, seed, "different", "private")
	if _, err := db.Exec("INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,?,?)",
		uuid.NewString(), repo, seed.OutsiderID, "write", nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, nil, Options{Root: t.TempDir(), MirrorSecretKey: []byte(strings.Repeat("key", 20))})
	root := "/api/v1/repos/" + repo + "/webhooks"
	key := strings.Repeat("secret", 10)
	in := map[string]string{"url": "https://ci.example.com/hooks", "secret": key}
	for _, verb := range []string{http.MethodGet, http.MethodPost} {
		if r := request(t, mux, verb, root, "", nil); r.Code != 401 {
			t.Fatalf("anonymous %s=%d", verb, r.Code)
		}
		if r := request(t, mux, verb, root, seed.OutsiderID, in); r.Code != 403 {
			t.Fatalf("writer %s=%d", verb, r.Code)
		}
	}
	r := request(t, mux, http.MethodPost, root, seed.OwnerID, in)
	if r.Code != 201 || strings.Contains(r.Body.String(), key) || strings.Contains(r.Body.String(), "secret") {
		t.Fatalf("unsafe creation response: %d %s", r.Code, r.Body)
	}
	hook := decode[repositoryhook.Endpoint](t, r)
	id := root + "/" + hook.ID
	if r := request(t, mux, http.MethodPost, id+"/ping", seed.OwnerID, nil); r.Code != 202 {
		t.Fatalf("ping: %d %s", r.Code, r.Body)
	}
	if r := request(t, mux, http.MethodGet, id+"/deliveries", seed.OutsiderID, nil); r.Code != 403 {
		t.Fatalf("writer delivery history=%d", r.Code)
	}
	if r := request(t, mux, http.MethodGet, "/api/v1/repos/"+other+"/webhooks/"+hook.ID+"/deliveries", seed.OwnerID, nil); r.Code != 404 {
		t.Fatalf("cross-repo history=%d", r.Code)
	}
	r = request(t, mux, http.MethodGet, id+"/deliveries", seed.OwnerID, nil)
	items := decode[struct{ Items []repositoryhook.Delivery }](t, r).Items
	if r.Code != 200 || len(items) != 1 || items[0].Event != repositoryhook.Ping || items[0].Payload != "" {
		t.Fatalf("history: %d %s", r.Code, r.Body)
	}
	if r := request(t, mux, http.MethodDelete, id, seed.OwnerID, nil); r.Code != 204 {
		t.Fatalf("delete: %d %s", r.Code, r.Body)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_webhook_deliveries").Scan(&count); err != nil || count != 0 {
		t.Fatalf("left deliveries: %d %v", count, err)
	}
}
