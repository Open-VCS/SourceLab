package repoapi

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/store"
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
	if !slices.Equal(hook.Events, []string{repositoryhook.ReleasePublished}) {
		t.Fatalf("default events: %+v", hook.Events)
	}
	prefs := map[string]any{"events": []string{repositoryhook.PullOpened, repositoryhook.PullSourceUpdated}}
	if r := request(t, mux, http.MethodPatch, id, seed.OutsiderID, prefs); r.Code != 403 {
		t.Fatalf("writer subscription update: %d %s", r.Code, r.Body)
	}
	if r := request(t, mux, http.MethodPatch, "/api/v1/repos/"+other+"/webhooks/"+hook.ID, seed.OwnerID, prefs); r.Code != 404 {
		t.Fatalf("cross-repo subscription update: %d %s", r.Code, r.Body)
	}
	if r := request(t, mux, http.MethodPatch, id, seed.OwnerID, map[string]any{"events": []string{"all"}}); r.Code != 422 {
		t.Fatalf("unknown event update: %d %s", r.Code, r.Body)
	}
	if r := request(t, mux, http.MethodPatch, id, seed.OwnerID, prefs); r.Code != 200 || !slices.Equal(decode[repositoryhook.Endpoint](t, r).Events, []string{repositoryhook.PullOpened, repositoryhook.PullSourceUpdated}) {
		t.Fatalf("owner subscription update: %d %s", r.Code, r.Body)
	}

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

func TestWebhookSubscriptionMigrationKeepsOnlyReleaseEvents(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "legacy-webhook.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	repo, _ := insertRepositoryWithSlug(t, db, seed, "old-hook", "private")
	if _, err := db.Exec("ALTER TABLE repository_webhooks DROP COLUMN subscriptions"); err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if _, err := db.Exec("INSERT INTO repository_webhooks(id,repository_id,url,secret,dropped) VALUES (?,?,?,?,?)", id, repo, "https://ci.example.test/hook", "encrypted-fixture", 0); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, nil, Options{Root: t.TempDir(), MirrorSecretKey: []byte(strings.Repeat("key", 20))})
	r := request(t, mux, http.MethodGet, "/api/v1/repos/"+repo+"/webhooks", seed.OwnerID, nil)
	got := decode[struct{ Items []repositoryhook.Endpoint }](t, r)
	if r.Code != 200 || len(got.Items) != 1 || !slices.Equal(got.Items[0].Events, []string{repositoryhook.ReleasePublished}) {
		t.Fatalf("migrated webhook did not preserve release-only: %d %s", r.Code, r.Body)
	}
}
