package repoapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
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

type releaseTestList struct {
	Releases   []releaseView `json:"releases"`
	Total      int           `json:"total"`
	CanPublish bool          `json:"can_publish"`
	CanEdit    bool          `json:"can_edit"`
}

func releaseInput(version, branchID, revision string) map[string]string {
	return map[string]string{"version": version, "branch_id": branchID, "revision": revision,
		"title": "First release", "notes": "**Stable**"}
}

func TestRepositoryReleasePermissionsAndImmutableMetadata(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertRepositoryWithSlug(t, db, seed, "private", "private")
	otherID, _ := insertRepositoryWithSlug(t, db, seed, "other", "public")
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,?,?)`,
		uuid.NewString(), repoID, seed.OutsiderID, "write", nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	branchID, hash := strings.Repeat("1", 32), strings.Repeat("a", 64)
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, storageID), 0o700); err != nil {
		t.Fatal(err)
	}
	calls := 0
	cli := &fakeCLI{run: func(_ context.Context, dir string, offline bool, args []string) (string, error) {
		calls++
		if offline || dir != filepath.Join(root, storageID) || !strings.HasSuffix(strings.Join(args, " "), "--remote branch info "+branchID) {
			t.Fatalf("wrong native branch check: %v %q %v", offline, dir, args)
		}
		return `{"tagName":"branchInfo","data":{"id":"` + branchID + `","name":"main","latestRemote":"` + hash + `"}}`, nil
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: root, RemoteBaseURL: "lore://127.0.0.1:41337"})
	url := "/api/v1/repos/" + repoID + "/releases"
	otherURL := "/api/v1/repos/" + otherID + "/releases"
	for _, row := range []struct {
		method, actor string
		status        int
	}{
		{http.MethodGet, "", http.StatusNotFound},
		{http.MethodPost, "", http.StatusUnauthorized},
		{http.MethodPost, seed.OutsiderID, http.StatusForbidden},
	} {
		if rec := request(t, mux, row.method, url, row.actor, nil); rec.Code != row.status {
			t.Fatalf("%s release status %d, want %d: %s", row.method, rec.Code, row.status, rec.Body)
		}
	}
	if calls != 0 {
		t.Fatal("unauthorized call read native repository")
	}
	stale := request(t, mux, http.MethodPost, url, seed.OwnerID, releaseInput("v1.0", branchID, strings.Repeat("b", 64)))
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale release: %d %s", stale.Code, stale.Body)
	}
	start := request(t, mux, http.MethodPost, url, seed.OwnerID, releaseInput("v1.0", branchID, strings.ToUpper(hash)))
	if start.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", start.Code, start.Body)
	}
	release := decode[releaseView](t, start)
	if release.Revision != hash || release.Version != "v1.0" || release.DownloadURL == "" {
		t.Fatalf("release pin not persisted: %+v", release)
	}
	if rec := request(t, mux, http.MethodPost, url, seed.OwnerID, releaseInput("V1.0", branchID, hash)); rec.Code != http.StatusConflict {
		t.Fatalf("case-folded duplicate = %d %s", rec.Code, rec.Body)
	}
	path := url + "/" + release.ID
	if rec := request(t, mux, http.MethodPatch, path, seed.OwnerID, map[string]string{"title": "Not allowed", "revision": strings.Repeat("b", 64)}); rec.Code != http.StatusBadRequest {
		t.Fatalf("repin = %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPatch, otherURL+"/"+release.ID, seed.OwnerID, map[string]string{"title": "Wrong repository"}); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-repo edit = %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPatch, path, seed.OutsiderID, map[string]string{"title": "Writer cannot edit"}); rec.Code != http.StatusForbidden {
		t.Fatalf("writer edit = %d %s", rec.Code, rec.Body)
	}
	rec := request(t, mux, http.MethodPatch, path, seed.OwnerID, map[string]string{"title": "Edited notes", "notes": "New notes"})
	if rec.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body)
	}
	result := decode[releaseView](t, rec)
	if result.Title != "Edited notes" || result.Notes != "New notes" || result.Revision != release.Revision || result.Version != release.Version {
		t.Fatalf("unexpected edit: %+v", result)
	}
	stats := decode[releaseTestList](t, request(t, mux, http.MethodGet, url+"?limit=0", seed.OwnerID, nil))
	if stats.Total != 1 || len(stats.Releases) != 0 || !stats.CanPublish {
		t.Fatalf("summary: %+v", stats)
	}
	if _, err := db.Exec(`UPDATE repositories SET archived = true, visibility = 'public' WHERE id = ?`, repoID); err != nil {
		t.Fatal(err)
	}
	archive := decode[releaseTestList](t, request(t, mux, http.MethodGet, url+"?id="+release.ID, "", nil))
	if archive.Total != 1 || len(archive.Releases) != 1 || archive.CanPublish || archive.CanEdit {
		t.Fatalf("archived list: %+v", archive)
	}
	for _, op := range []struct{ method, path string }{{http.MethodPost, url}, {http.MethodPatch, path}} {
		if rec := request(t, mux, op.method, op.path, seed.OwnerID, nil); rec.Code != http.StatusConflict {
			t.Fatalf("archived %s: %d %s", op.method, rec.Code, rec.Body)
		}
	}
}

func TestOfficialReleaseRetainsPinAsBranchAdvances(t *testing.T) {
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "releases.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: f.root, MirrorSecretKey: []byte(strings.Repeat("local-fixture-key", 4)), RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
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
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	hook := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/webhooks", seed.OwnerID, map[string]string{
		"url": "https://ci.example.com/events", "secret": strings.Repeat("test-only-key", 4),
	})
	if hook.Code != http.StatusCreated {
		t.Fatalf("configure release webhook: %d %s", hook.Code, hook.Body)
	}
	repoHook := decode[repositoryhook.Endpoint](t, hook)
	orgHookResponse := request(t, mux, http.MethodPost, "/api/v1/teams/"+seed.TeamNamespaceID+"/webhooks", seed.OwnerID, map[string]string{
		"url": "https://ci.example.com/org-events", "secret": strings.Repeat("org-fixture-key", 4),
	})
	if orgHookResponse.Code != http.StatusCreated {
		t.Fatalf("configure teamNamespace release webhook: %d %s", orgHookResponse.Code, orgHookResponse.Body)
	}
	orgHook := decode[repositoryhook.Endpoint](t, orgHookResponse)
	if _, err := db.Exec("UPDATE users SET is_admin=TRUE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	systemHookResponse := request(t, mux, http.MethodPost, "/api/v1/admin/system-hooks", seed.OwnerID, map[string]string{
		"url": "https://ci.example.test/system-events", "secret": strings.Repeat("system-fixture-key", 4),
	})
	if systemHookResponse.Code != http.StatusCreated {
		t.Fatalf("configure system release hook: %d %s", systemHookResponse.Code, systemHookResponse.Body)
	}
	systemHook := decode[repositoryhook.Endpoint](t, systemHookResponse)
	f.commit(workspace, "version.txt", "original release")
	head := f.get(workspace, "main", true)
	path := "/api/v1/repos/" + repoID + "/releases"
	rec := request(t, mux, http.MethodPost, path, seed.OwnerID, releaseInput("v1.0", head.ID, head.Latest))
	if rec.Code != http.StatusCreated {
		t.Fatalf("publish stock Lore pin: %d %s", rec.Code, rec.Body)
	}
	release := decode[releaseView](t, rec)
	if release.Revision != head.Latest || release.BranchID != head.ID || release.DownloadURL == "" {
		t.Fatalf("wrong native pin: %+v", release)
	}
	var queued string
	if err := db.QueryRow("SELECT payload FROM repository_webhook_deliveries WHERE event='release.published' AND endpoint_id=?", repoHook.ID).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	var event repositoryhook.Payload
	if err := json.Unmarshal([]byte(queued), &event); err != nil || event.RepositoryID != repoID ||
		event.Event != repositoryhook.ReleasePublished || event.Release == nil || event.Release.Revision != head.Latest ||
		event.Release.BranchID != head.ID || event.Release.Version != "v1.0" || event.DeliveryID == "" {
		t.Fatalf("incorrect webhook release payload: %+v (%v)", event, err)
	}
	if err := db.QueryRow("SELECT payload FROM repository_webhook_deliveries WHERE event='release.published' AND endpoint_id=?", orgHook.ID).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	var orgEvent repositoryhook.Payload
	if err := json.Unmarshal([]byte(queued), &orgEvent); err != nil || orgEvent.TeamID != seed.TeamNamespaceID ||
		orgEvent.RepositoryID != repoID || orgEvent.Release == nil || orgEvent.Release.Revision != head.Latest ||
		orgEvent.Release.BranchID != head.ID || orgEvent.DeliveryID == event.DeliveryID {
		t.Fatalf("incorrect teamNamespace delivery: %+v (%v)", orgEvent, err)
	}
	// Test public fanout before advancing the branch. The head was already
	// verified by the release endpoint; a separate list immediately after
	// push can observe a stale remote tip on the official Lore server.
	var systemCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_webhook_deliveries WHERE endpoint_id=?", systemHook.ID).Scan(&systemCount); err != nil || systemCount != 0 {
		t.Fatalf("private release reached the system outbox: %d %v", systemCount, err)
	}
	if _, err := db.Exec("UPDATE repositories SET visibility='public' WHERE id=?", repoID); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodPost, path, seed.OwnerID, releaseInput("v2.0", head.ID, head.Latest)); rec.Code != http.StatusCreated {
		t.Fatalf("publish the unchanged public Lore pin: %d %s", rec.Code, rec.Body)
	}
	if err := db.QueryRow("SELECT payload FROM repository_webhook_deliveries WHERE event='release.published' AND endpoint_id=?", systemHook.ID).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	var systemEvent repositoryhook.Payload
	if err := json.Unmarshal([]byte(queued), &systemEvent); err != nil || systemEvent.TeamID != "" ||
		systemEvent.RepositoryID != repoID || systemEvent.Release == nil || systemEvent.Release.Revision != head.Latest ||
		systemEvent.Release.BranchID != head.ID || systemEvent.Release.Version != "v2.0" {
		t.Fatalf("incorrect system delivery: %+v (%v)", systemEvent, err)
	}
	if _, err := db.Exec("UPDATE repositories SET visibility='private' WHERE id=?", repoID); err != nil {
		t.Fatal(err)
	}
	f.commit(workspace, "version.txt", "branch now advanced")
	result := request(t, mux, http.MethodPost, path, seed.OwnerID, releaseInput("v3.0", head.ID, head.Latest))
	if result.Code != http.StatusConflict {
		t.Fatalf("stale native selection: %d %s", result.Code, result.Body)
	}
	result = request(t, mux, http.MethodGet, release.DownloadURL, seed.OwnerID, nil)
	if result.Code != http.StatusOK {
		t.Fatalf("historical download: %d %s", result.Code, result.Body)
	}
	z, err := zip.NewReader(bytes.NewReader(result.Body.Bytes()), int64(result.Body.Len()))
	if err != nil || len(z.File) != 1 || z.File[0].Name != "version.txt" {
		t.Fatalf("unexpected ZIP: %v", err)
	}
	in, err := z.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	b, err := io.ReadAll(in)
	if err != nil || string(b) != "original release" {
		t.Fatalf("download changed after advance: %q (%v)", b, err)
	}
	if denied := request(t, mux, http.MethodGet, release.DownloadURL, "", nil); denied.Code != http.StatusNotFound {
		t.Fatalf("private release ZIP visible: %d", denied.Code)
	}

}
