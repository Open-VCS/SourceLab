package repoapi

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestBranchTipParsesOnlyPinnedRevision(t *testing.T) {
	revision := strings.Repeat("a", 64)
	events := parseLoreEvents(strings.Join([]string{
		`{"tagName":"metadata","data":{"key":"message","value":{"data":"not the revision"}}}`,
		`{"tagName":"revisionHistoryEntry","data":{"revision":"` + revision + `"}}`,
		`{"tagName":"metadata","data":{"key":"message","value":{"data":"First line\nSecond line"}}}`,
		`{"tagName":"metadata","data":{"key":"timestamp","value":{"data":1767225600000}}}`,
		`{"tagName":"revisionHistoryEntry","data":{"revision":"other"}}`,
	}, "\n"))
	if _, ok := parseBranchTip(events, strings.Repeat("b", 64)); ok {
		t.Fatal("accepted metadata for the wrong revision")
	}
	value, ok := parseBranchTip(events, revision)
	if !ok || value.Summary != "First line" || value.CommittedAt != "2026-01-01T00:00:00Z" {
		t.Fatalf("tip metadata = %+v, %v", value, ok)
	}
}

func TestOfficialRemoteBranchCatalogAndPublish(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "branches.db"))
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
	repoIdentity, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(repoIdentity), nowTimestamp())
	if err != nil {
		t.Fatal(err)
	}
	f.commit(workspace, "base.txt", "base")
	main := f.get(workspace, "main", true)
	repoPath := "/api/v1/repos/" + repoID
	catalog := request(t, mux, http.MethodGet, repoPath+"/branch-catalog", seed.OwnerID, nil)
	if catalog.Code != http.StatusOK || !strings.Contains(catalog.Body.String(), `"default_id":"`+main.ID+`"`) {
		t.Fatalf("catalog = %d %s", catalog.Code, catalog.Body)
	}
	tip := request(t, mux, http.MethodGet, repoPath+"/branches/"+main.ID+"/tip?revision="+main.Latest, seed.OwnerID, nil)
	if tip.Code != http.StatusOK || !strings.Contains(tip.Body.String(), "change base.txt") {
		t.Fatalf("tip = %d %s", tip.Code, tip.Body)
	}
	path := repoPath + "/branches"
	input := createBranchInput{Name: "Feature/Camera", From: main.ID, Revision: main.Latest}
	if denied := request(t, mux, http.MethodPost, path, "", input); denied.Code < 400 {
		t.Fatalf("anonymous mutation = %d", denied.Code)
	}
	bad := input
	bad.Name = "--force"
	if response := request(t, mux, http.MethodPost, path, seed.OwnerID, bad); response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid name = %d %s", response.Code, response.Body)
	}
	stale := input
	stale.Revision = strings.Repeat("f", 64)
	if response := request(t, mux, http.MethodPost, path, seed.OwnerID, stale); response.Code != http.StatusConflict {
		t.Fatalf("stale source = %d %s", response.Code, response.Body)
	}
	created := request(t, mux, http.MethodPost, path, seed.OwnerID, input)
	var branch workbenchBranch
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &branch) != nil || branch.Revision != main.Latest {
		t.Fatalf("publication = %d %s", created.Code, created.Body)
	}
	copied := f.clone("published", branch.ID)
	if contents, err := os.ReadFile(filepath.Join(copied, "base.txt")); err != nil || string(contents) != "base" {
		t.Fatalf("native client couldn't read published branch: %q %v", contents, err)
	}
	if target := f.get(workspace, "main", true); target.Latest != main.Latest {
		t.Fatalf("source branch was moved: %+v", target)
	}
}
