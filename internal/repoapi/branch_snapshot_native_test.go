package repoapi

import (
	"archive/zip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func TestOfficialRemoteLargePinnedBranchZIP(t *testing.T) {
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
	scratch := t.TempDir()
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	setLimits := func(bytes, paths int64) {
		t.Helper()
		if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
			instanceconfig.SnapshotMaxBytesKey: json.RawMessage(fmt.Sprint(bytes)),
			instanceconfig.SnapshotMaxPathsKey: json.RawMessage(fmt.Sprint(paths)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Configuration: manager, Root: f.root, MirrorWorkspace: scratch, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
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

	const size = 65 << 20
	asset, err := os.Create(filepath.Join(workspace, "asset.bin"))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.New()
	n, copyErr := io.CopyN(io.MultiWriter(asset, digest), rand.Reader, size)
	if err := asset.Close(); err != nil {
		t.Fatal(err)
	}
	if copyErr != nil || n != size {
		t.Fatalf("fixture byte count %d: %v", n, copyErr)
	}
	const files = int(instanceconfig.DefaultSnapshotMaxPaths)
	if err := os.Mkdir(filepath.Join(workspace, "entries"), 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range files {
		if err := os.WriteFile(filepath.Join(workspace, "entries", fmt.Sprintf("%04d.txt", i)), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.run(workspace, "stage", "asset.bin", "entries")
	f.run(workspace, "commit", "large source archive")
	f.run(workspace, "push")
	pin := f.get(workspace, "main", true)
	f.commit(workspace, "later.txt", "must be omitted from historical download")
	latest, err := (&Server{lore: cli}).actualMergeBranch(t.Context(), workspace, "", pin.ID)
	if err != nil || latest == pin.Latest {
		t.Fatalf("test did not advance the native branch: %q %v", latest, err)
	}

	server := httptest.NewServer(mux)
	defer server.Close()
	path := server.URL + "/api/v1/repos/" + repoID + "/branches/" + pin.ID + "/snapshot?revision=" + pin.Latest
	download := func() *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Test-User", seed.OwnerID)
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	for _, limit := range [][2]int64{{int64(size - 1), int64(files + 2)}, {instanceconfig.DefaultSnapshotMaxBytes, int64(files)}, {int64(size + files), int64(files + 1)}} {
		setLimits(limit[0], limit[1])
		denied := download()
		data, err := io.ReadAll(io.LimitReader(denied.Body, 4096))
		_ = denied.Body.Close()
		if err != nil || denied.StatusCode != http.StatusRequestEntityTooLarge ||
			!strings.Contains(string(data), fmt.Sprintf("%d tracked bytes, %d paths", limit[0], limit[1])) {
			t.Fatalf("operator limit not enforced: %d %s %v", denied.StatusCode, data, err)
		}
	}
	// Raising the limits takes effect without restarting the server. The
	// fixture is exactly on both limits, including its implicit directory.
	setLimits(int64(size+files), int64(files+2))
	response := download()
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/zip" || response.ContentLength <= 64<<20 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		t.Fatalf("download %d length %d: %s", response.StatusCode, response.ContentLength, body)
	}
	staged, err := os.Create(filepath.Join(t.TempDir(), "snapshot.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Close()
	n, err = io.Copy(staged, response.Body)
	if err != nil || n != response.ContentLength {
		t.Fatalf("response byte count %d: %v", n, err)
	}
	archive, err := zip.NewReader(staged, n)
	if err != nil || len(archive.File) != files+1 {
		t.Fatalf("ZIP reader or file count: %v", err)
	}
	if _, err := archive.Open("later.txt"); !os.IsNotExist(err) {
		t.Fatalf("download contained branch head rather than pin: %v", err)
	}
	reader, err := archive.Open("asset.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	actual := sha256.New()
	n, err = io.Copy(actual, reader)
	if err != nil || n != size || hex.EncodeToString(actual.Sum(nil)) != hex.EncodeToString(digest.Sum(nil)) {
		t.Fatalf("archived asset differs from stock Lore payload: %d %v", n, err)
	}
	t.Logf("verified %d-byte ZIP, %d entries, %d-byte SHA-256 checked asset", response.ContentLength, len(archive.File), n)
	server.Close() // Wait for the request cleanup before checking scratch.
	gotHead, err := (&Server{lore: cli}).actualMergeBranch(t.Context(), workspace, "", pin.ID)
	if err != nil || gotHead != latest {
		t.Fatalf("download moved the native branch: head=%q latest=%q err=%v", gotHead, latest, err)
	}
	later, err := os.ReadFile(filepath.Join(workspace, "later.txt"))
	if err != nil || string(later) != "must be omitted from historical download" {
		t.Fatalf("download mutated the existing workspace: %q %v", later, err)
	}

	matches, err := filepath.Glob(filepath.Join(scratch, ".branch-download-*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("download left staging directories: %v %v", matches, err)
	}
}
