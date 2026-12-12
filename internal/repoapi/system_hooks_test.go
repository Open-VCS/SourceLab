package repoapi

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestSystemHookRoutesAndReleaseFanout(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "system-hooks.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	public, publicStorage := insertRepositoryWithSlug(t, db, seed, "public-release", "public")
	private, privateStorage := insertRepositoryWithSlug(t, db, seed, "private-release", "private")
	for _, storage := range []string{publicStorage, privateStorage} {
		if err := os.Mkdir(filepath.Join(root, storage), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	branchID, revision := strings.Repeat("1", 32), strings.Repeat("a", 64)
	cli := &fakeCLI{run: func(_ context.Context, _ string, _ bool, _ []string) (string, error) {
		return `{"tagName":"branchInfo","data":{"id":"` + branchID + `","name":"main","latestRemote":"` + revision + `"}}`, nil
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: root, RemoteBaseURL: "lore://127.0.0.1:41337",
		MirrorSecretKey: []byte(strings.Repeat("master", 8))})
	const api = "/api/v1/admin/system-hooks"
	secret := strings.Repeat("fixture", 8)
	input := map[string]string{"url": "https://ci.example.test/versionlab", "secret": secret}
	expect := func(method, path, actor string, input any, want int) string {
		t.Helper()
		response := request(t, mux, method, path, actor, input)
		body := response.Body.String()
		if response.Code != want || strings.Contains(body, secret) || strings.Contains(body, "payload") {
			t.Fatalf("%s %s: %d want %d: %s", method, path, response.Code, want, body)
		}
		return body
	}
	expect(http.MethodGet, api, "", nil, 401)
	expect(http.MethodPost, api, seed.OutsiderID, input, 403)
	expect(http.MethodPost, api, seed.OwnerID, map[string]string{"url": "https://127.0.0.1/blocked", "secret": secret}, 422)
	expect(http.MethodPost, api, seed.OwnerID, map[string]any{"url": input["url"], "secret": secret, "events": []string{"pull_request.opened"}}, 422)
	r := request(t, mux, http.MethodPost, api, seed.OwnerID, input)
	if r.Code != 201 || strings.Contains(r.Body.String(), secret) {
		t.Fatalf("create system hook: %d %s", r.Code, r.Body)
	}
	hook := decode[repositoryhook.Endpoint](t, r)
	path := api + "/" + hook.ID
	expect(http.MethodGet, api, seed.OwnerID, nil, 200)
	expect(http.MethodGet, path+"/deliveries", seed.OutsiderID, nil, 403)
	expect(http.MethodGet, "/api/v1/repos/"+public+"/webhooks/"+hook.ID+"/deliveries", seed.OwnerID, nil, 404)
	expect(http.MethodGet, "/api/v1/teams/"+seed.TeamNamespaceID+"/webhooks/"+hook.ID+"/deliveries", seed.OwnerID, nil, 404)
	for _, repo := range []string{public, private} {
		expect(http.MethodPost, "/api/v1/repos/"+repo+"/releases", seed.OwnerID, releaseInput("v1.0", branchID, revision), 201)
	}
	expect(http.MethodPost, path+"/ping", seed.OwnerID, nil, 202)
	response := request(t, mux, http.MethodGet, path+"/deliveries", seed.OwnerID, nil)
	history := decode[struct {
		Items []repositoryhook.Delivery `json:"items"`
	}](t, response)
	if len(history.Items) != 2 {
		t.Fatalf("expected public release and ping, got %+v", history)
	}
	var releaseDelivery repositoryhook.Delivery
	for _, d := range history.Items {
		if d.Event == repositoryhook.ReleasePublished {
			releaseDelivery = d
		}
	}
	if releaseDelivery.ID == "" {
		t.Fatalf("missing system release: %+v", history)
	}
	var payload string
	if err := db.QueryRow("SELECT payload FROM repository_webhook_deliveries WHERE id=?", releaseDelivery.ID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, public) || strings.Contains(payload, private) || strings.Contains(payload, "First release") || strings.Contains(payload, "**Stable**") {
		t.Fatalf("system hook payload exceeded public release metadata: %s", payload)
	}
	if _, err := db.Exec("UPDATE repository_webhook_deliveries SET attempts=1, state='failed', error='receiver_rejected' WHERE id=?", releaseDelivery.ID); err != nil {
		t.Fatal(err)
	}
	expect(http.MethodPost, path+"/deliveries/"+releaseDelivery.ID+"/retry", seed.OwnerID, nil, 202)
	expect(http.MethodDelete, path, seed.OwnerID, nil, 204)
	expect(http.MethodGet, path+"/deliveries", seed.OwnerID, nil, 404)
}
