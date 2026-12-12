package repoapi

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func TestOfficialNativePullWebhookOutbox(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "pullhooks.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
		MirrorSecretKey: []byte(strings.Repeat("fixture", 8)),
	})
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	repoID, storageID := uuid.NewString(), uuid.NewString()
	workspace := filepath.Join(f.root, storageID)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
	VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`, repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/repos/" + repoID
	webhooks := base + "/webhooks"
	register := func(events any) repositoryhook.Endpoint {
		t.Helper()
		body := map[string]any{"url": "https://ci.example.test/webhooks", "secret": strings.Repeat("fixture", 8)}
		if events != nil {
			body["events"] = events
		}
		rec := request(t, mux, http.MethodPost, webhooks, seed.OwnerID, body)
		if rec.Code != 201 {
			t.Fatalf("register %d %s", rec.Code, rec.Body)
		}
		return decode[repositoryhook.Endpoint](t, rec)
	}
	release := register(nil)
	open := register([]string{repositoryhook.PullOpened})
	both := register([]string{repositoryhook.PullOpened, repositoryhook.PullSourceUpdated})
	assertCount := func(endpoint string, want int) {
		t.Helper()
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM repository_webhook_deliveries WHERE endpoint_id=?", endpoint).Scan(&count); err != nil || count != want {
			t.Fatalf("count %q = %d, err %v, want %d", endpoint, count, err, want)
		}
	}
	assertPayload := func(endpoint, event, pr, head, prev string, draft bool, source, target pullBranch) {
		t.Helper()
		var raw string
		if err := db.QueryRow("SELECT payload FROM repository_webhook_deliveries WHERE endpoint_id=? AND event=?", endpoint, event).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var got repositoryhook.Payload
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err)
		}
		want := repositoryhook.Pull{ID: pr, Draft: draft, SourceBranchID: source.ID, SourceRevision: head, TargetBranchID: target.ID, TargetRevision: target.Latest, PreviousSourceRevision: prev}
		if got.Pull == nil || *got.Pull != want || got.Event != event || got.RepositoryID != repoID || got.DeliveryID == "" || got.Release != nil || strings.Contains(raw, "private content") {
			t.Fatalf("unexpected event payload: %s", raw)
		}
	}
	f.commit(workspace, "base.txt", "base")
	f.run(workspace, "branch", "create", "feature", "--scope", "default")
	f.run(workspace, "branch", "switch", "feature")
	f.commit(workspace, "source.txt", "source")
	source := f.get(workspace, "feature", false)
	f.run(workspace, "branch", "switch", "main")
	f.commit(workspace, "target.txt", "target")
	target := f.get(workspace, "main", false)
	body := map[string]any{"title": "private content to exclude", "description": "private content", "source": source.ID, "target": target.ID, "draft": true, "request_id": uuid.NewString()}
	if denied := request(t, mux, http.MethodPost, base+"/pulls", seed.OutsiderID, body); denied.Code != 404 {
		t.Fatalf("private native open: %d %s", denied.Code, denied.Body)
	}
	var failOutbox = `CREATE TRIGGER reject_pull_hook BEFORE INSERT ON repository_webhook_deliveries BEGIN SELECT RAISE(ABORT,'injected outbox failure'); END`
	if _, err := db.Exec(failOutbox); err != nil {
		t.Fatal(err)
	}
	rec := request(t, mux, http.MethodPost, base+"/pulls", seed.OwnerID, body)
	if rec.Code != 500 {
		t.Fatalf("failed enqueue did not roll back create: %d %s", rec.Code, rec.Body)
	}
	var pulls int
	if err := db.QueryRow("SELECT COUNT(*) FROM pull_requests").Scan(&pulls); err != nil || pulls != 0 {
		t.Fatalf("pulls after rollback: %d %v", pulls, err)
	}
	if _, err := db.Exec("DROP TRIGGER reject_pull_hook"); err != nil {
		t.Fatal(err)
	}
	rec = request(t, mux, http.MethodPost, base+"/pulls", seed.OwnerID, body)
	if rec.Code != 201 {
		t.Fatalf("create ordinary pull: %d %s", rec.Code, rec.Body)
	}
	pr := decode[map[string]string](t, rec)["id"]
	rec = request(t, mux, http.MethodPost, base+"/pulls", seed.OwnerID, body)
	if rec.Code != 200 || decode[map[string]string](t, rec)["id"] != pr {
		t.Fatalf("creation retry: %d %s", rec.Code, rec.Body)
	}
	assertCount(release.ID, 0)
	assertCount(open.ID, 1)
	assertCount(both.ID, 1)
	assertPayload(open.ID, repositoryhook.PullOpened, pr, source.Latest, "", true, source, target)
	refresh := base + "/pulls/" + pr + "/refresh-source"
	f.run(workspace, "branch", "switch", "feature")
	f.commit(workspace, "further.txt", "another stock native revision")
	newer := f.get(workspace, "feature", false)
	// A direct native push must not generate these events before explicit refresh.
	assertCount(both.ID, 1)
	if _, err := db.Exec(failOutbox); err != nil {
		t.Fatal(err)
	}
	refreshBody := map[string]string{"head_revision": source.Latest}
	if rec := request(t, mux, http.MethodPost, refresh, seed.OwnerID, refreshBody); rec.Code != 500 {
		t.Fatalf("failed refresh enqueue: %d %s", rec.Code, rec.Body)
	}
	var head string
	if err := db.QueryRow("SELECT head_revision FROM pull_requests WHERE id=?", pr).Scan(&head); err != nil || head != source.Latest {
		t.Fatalf("pin after rollback: %s %v", head, err)
	}
	if _, err := db.Exec("DROP TRIGGER reject_pull_hook"); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodPost, refresh, seed.OwnerID, refreshBody); rec.Code != 200 {
		t.Fatalf("native refresh: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPost, refresh, seed.OwnerID, refreshBody); rec.Code != 409 {
		t.Fatalf("stale native refresh: %d %s", rec.Code, rec.Body)
	}
	assertCount(release.ID, 0)
	assertCount(open.ID, 1)
	assertCount(both.ID, 2)
	assertPayload(both.ID, repositoryhook.PullSourceUpdated, pr, newer.Latest, source.Latest, true, source, target)
}
