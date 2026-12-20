package repoapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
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
	retry := id + "/deliveries/" + items[0].ID + "/retry"
	crossRetry := "/api/v1/repos/" + other + "/webhooks/" + hook.ID + "/deliveries/" + items[0].ID + "/retry"
	for _, tc := range []struct {
		url, actor string
		want       int
	}{
		{retry, "", 401},
		{retry, seed.OutsiderID, 403},
		{crossRetry, seed.OwnerID, 404},
		{id + "/deliveries/" + uuid.NewString() + "/retry", seed.OwnerID, 404},
		{retry, seed.OwnerID, 409}, // automatic dispatch still pending
	} {
		if r := request(t, mux, http.MethodPost, tc.url, tc.actor, nil); r.Code != tc.want {
			t.Fatalf("retry code %d, want %d: %s", r.Code, tc.want, r.Body)
		}
	}
	if _, err := db.Exec("UPDATE repository_webhook_deliveries SET state='failed', attempts=1, error='receiver_rejected' WHERE id=?", items[0].ID); err != nil {
		t.Fatal(err)
	}
	history := func() repositoryhook.Delivery {
		t.Helper()
		res := request(t, mux, http.MethodGet, id+"/deliveries", seed.OwnerID, nil)
		got := decode[struct{ Items []repositoryhook.Delivery }](t, res).Items
		if res.Code != 200 || len(got) != 1 || got[0].ID != items[0].ID {
			t.Fatalf("delivery history changed: %d %s", res.Code, res.Body)
		}
		return got[0]
	}
	if !history().CanRetry {
		t.Fatal("rejected delivery should be eligible")
	}
	if _, err := db.Exec("UPDATE repositories SET archived=TRUE WHERE id=?", repo); err != nil {
		t.Fatal(err)
	}
	if history().CanRetry {
		t.Fatal("archive advertised a retry")
	}
	if r := request(t, mux, http.MethodPost, retry, seed.OwnerID, nil); r.Code != 403 {
		t.Fatalf("archived retry: %d %s", r.Code, r.Body)
	}
	if _, err := db.Exec("UPDATE repositories SET archived=FALSE WHERE id=?", repo); err != nil {
		t.Fatal(err)
	}
	if r := request(t, mux, http.MethodPost, retry, seed.OwnerID, nil); r.Code != 202 {
		t.Fatalf("eligible retry: %d %s", r.Code, r.Body)
	}
	if r := request(t, mux, http.MethodPost, retry, seed.OwnerID, nil); r.Code != 409 {
		t.Fatalf("duplicate retry: %d %s", r.Code, r.Body)
	}
	if got := history(); got.State != "queued" || got.CanRetry || got.Attempts != 1 {
		t.Fatalf("incorrect retry state: %+v", got)
	}
	var retryAudits int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_audit_events WHERE repository_id=? AND actor_id=? AND action='retry_webhook_delivery'", repo, seed.OwnerID).Scan(&retryAudits); err != nil || retryAudits != 1 {
		t.Fatalf("retry audit count=%d, err=%v", retryAudits, err)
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
	if _, err := db.Exec("ALTER TABLE repository_webhook_deliveries DROP COLUMN retry_from"); err != nil {
		t.Fatal(err)
	}
	delivery := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO repository_webhook_deliveries
		(id,endpoint_id,event,payload,state,attempts,due_at,created_at,lease_until,lease_id,status_code,error)
		VALUES (?,?,'release.published','{}','failed',1,0,1,0,'',400,'receiver_rejected')`, delivery, id); err != nil {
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
	r = request(t, mux, http.MethodPost, "/api/v1/repos/"+repo+"/webhooks/"+id+"/deliveries/"+delivery+"/retry", seed.OwnerID, nil)
	if r.Code != 202 {
		t.Fatalf("could not retry a preserved pre-upgrade delivery: %d %s", r.Code, r.Body)
	}

}

func TestWebhookScopesReportRunningDeliveryPolicy(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "webhook-policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	repo, _ := insertRepositoryWithSlug(t, db, seed, "project-hooks", "private")
	file := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := instanceconfig.Open(file, instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	newMux := func() *http.ServeMux {
		mux := http.NewServeMux()
		RegisterWithOptions(mux, db, testUserID, nil, Options{
			Root: t.TempDir(), MirrorSecretKey: []byte(strings.Repeat("key", 20)), Configuration: cfg,
		})
		return mux
	}
	mux := newMux()
	routes := []string{"/api/v1/repos/" + repo + "/webhooks", "/api/v1/teams/" + seed.TeamNamespaceID + "/webhooks", "/api/v1/admin/system-hooks"}
	var histories []string
	check := func(path, reason string, count int) {
		t.Helper()
		rec := request(t, mux, "GET", path, seed.OwnerID, nil)
		var body struct {
			Items  []json.RawMessage
			Reason *string `json:"delivery_pause_reason"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil || body.Reason == nil || *body.Reason != reason || body.Items == nil || len(body.Items) != count {
			t.Fatalf("unexpected %s response: %d %s", path, rec.Code, rec.Body)
		}
	}
	set := func(k string, v bool) {
		t.Helper()
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{k: raw}); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range routes {
		check(path, "", 0)
	}
	set(instanceconfig.WebhookDeliveryEnabledKey, false)
	for _, path := range routes {
		check(path, "instance_policy", 0)
		rec := request(t, mux, "POST", path, seed.OwnerID, map[string]string{"url": "https://fixture.example.test/events", "secret": strings.Repeat("fixture", 8)})
		if rec.Code != 201 {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		hook := decode[repositoryhook.Endpoint](t, rec)
		check(path, "instance_policy", 1)
		history := path + "/" + hook.ID + "/deliveries"
		check(history, "instance_policy", 0)
		rec = request(t, mux, "POST", path+"/"+hook.ID+"/ping", seed.OwnerID, nil)
		if rec.Code != 202 {
			t.Fatalf("paused queue admission: %d %s", rec.Code, rec.Body)
		}
		check(history, "instance_policy", 1)
		for _, protected := range []string{path, history} {
			rec = request(t, mux, "GET", protected, seed.OutsiderID, nil)
			if rec.Code < 400 || strings.Contains(rec.Body.String(), "delivery_pause_reason") {
				t.Fatalf("policy exposed to non-owner: %d %s", rec.Code, rec.Body)
			}
		}
		histories = append(histories, history)
	}
	set(instanceconfig.WebhookDeliveryEnabledKey, true)
	set(instanceconfig.ReadOnlyModeKey, true) // pending restart, not active
	for _, path := range append(routes, histories...) {
		check(path, "", 1)
	}
	set(instanceconfig.WebhookDeliveryEnabledKey, false)
	cfg, err = instanceconfig.Open(file, instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux = newMux()
	for _, path := range append(routes, histories...) {
		check(path, "instance_read_only", 1)
	}
}
