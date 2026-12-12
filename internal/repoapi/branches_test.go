package repoapi

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"

	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/store"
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
	service := RegisterWithOptions(mux, db, testUserID, cli, Options{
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
	f.commit(workspace, "main.txt", "default change")
	if err := os.Mkdir(filepath.Join(copied, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.commit(copied, "nested/feature.txt", "only on feature")
	main = f.get(workspace, "main", false)
	feature := f.get(copied, branch.Name, false)
	actionPath := path + "/" + feature.ID
	pins := "?revision=" + feature.Latest + "&base_branch=" + main.ID + "&base=" + main.Latest
	actions := request(t, mux, http.MethodGet, actionPath+"/actions"+pins, seed.OwnerID, nil)
	var details branchActionDetails
	if actions.Code != http.StatusOK || json.Unmarshal(actions.Body.Bytes(), &details) != nil || details.Counts == nil ||
		*details.Counts != (branchCounts{Ahead: 1, Behind: 1}) || details.Protected == nil || *details.Protected {
		t.Fatalf("branch actions = %d %s", actions.Code, actions.Body)
	}
	downloadPath := actionPath + "/snapshot?revision=" + feature.Latest
	if denial := request(t, mux, http.MethodGet, downloadPath, seed.OutsiderID, nil); denial.Code < 400 {
		t.Fatalf("ungranted snapshot = %d", denial.Code)
	}
	download := request(t, mux, http.MethodGet, downloadPath, seed.OwnerID, nil)
	if download.Code != http.StatusOK || download.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("download = %d %s", download.Code, download.Body)
	}
	archive, err := zip.NewReader(bytes.NewReader(download.Body.Bytes()), int64(download.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	contents := map[string]string{}
	for _, file := range archive.File {
		in, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		read, err := io.ReadAll(in)
		_ = in.Close()
		if err != nil {
			t.Fatal(err)
		}
		contents[file.Name] = string(read)
	}
	if len(contents) != 2 || contents["base.txt"] != "base" || contents["nested/feature.txt"] != "only on feature" {
		t.Fatalf("wrong ZIP contents: %+v", contents)
	}
	// A session revoked while an archive is prepared must not get a file.
	originalUserID := service.userID
	var checks int
	service.userID = func(r *http.Request) (string, error) {
		checks++
		if checks > 1 {
			return "", errors.New("session revoked")
		}
		return originalUserID(r)
	}
	revoked := request(t, mux, http.MethodGet, downloadPath, seed.OwnerID, nil)
	service.userID = originalUserID
	if checks != 2 || revoked.Code != http.StatusNotFound || revoked.Header().Get("Content-Disposition") != "" {
		t.Fatalf("snapshot after session revocation = %d, %d permission checks", revoked.Code, checks)
	}
	if granted := request(t, mux, http.MethodPost, repoPath+"/collaborators", seed.OwnerID,
		map[string]string{"user_id": seed.OutsiderID, "role": "write"}); granted.Code != http.StatusCreated {
		t.Fatalf("write grant = %d %s", granted.Code, granted.Body)
	}
	inputArchive := map[string]string{"revision": feature.Latest}
	if blocked := request(t, mux, http.MethodPost, actionPath+"/archive", seed.OutsiderID, inputArchive); blocked.Code != http.StatusForbidden {
		t.Fatalf("non-admin archive = %d %s", blocked.Code, blocked.Body)
	}
	if blocked := request(t, mux, http.MethodPost, path+"/"+main.ID+"/archive", seed.OwnerID, map[string]string{"revision": main.Latest}); blocked.Code != http.StatusConflict {
		t.Fatalf("default archive = %d %s", blocked.Code, blocked.Body)
	}
	if blocked := request(t, mux, http.MethodPost, actionPath+"/archive", seed.OwnerID, map[string]string{"revision": branch.Revision}); blocked.Code != http.StatusConflict {
		t.Fatalf("stale archive = %d %s", blocked.Code, blocked.Body)
	}
	f.run(workspace, "--remote", "branch", "protect", feature.ID)
	actions = request(t, mux, http.MethodGet, actionPath+"/actions"+pins, seed.OwnerID, nil)
	if actions.Code != http.StatusOK || json.Unmarshal(actions.Body.Bytes(), &details) != nil || details.Protected == nil || !*details.Protected {
		t.Fatalf("protected actions = %d %s", actions.Code, actions.Body)
	}
	if blocked := request(t, mux, http.MethodPost, actionPath+"/archive", seed.OwnerID, inputArchive); blocked.Code != http.StatusConflict {
		t.Fatalf("protected archive = %d %s", blocked.Code, blocked.Body)
	}
	f.run(workspace, "--remote", "branch", "unprotect", feature.ID)
	if archived := request(t, mux, http.MethodPost, actionPath+"/archive", seed.OwnerID, inputArchive); archived.Code != http.StatusNoContent {
		t.Fatalf("archive = %d %s", archived.Code, archived.Body)
	}
	info := f.run(workspace, "--remote", "branch", "info", feature.ID)
	if !strings.Contains(info, `"archived":true`) || !strings.Contains(info, feature.Latest) {
		t.Fatalf("native branch did not retain its archived tip: %s", info)
	}

}
