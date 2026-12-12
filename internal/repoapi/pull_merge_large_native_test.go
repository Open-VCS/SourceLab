package repoapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

type pauseMergeClone struct {
	lore.CLI
	started chan struct{}
	first   atomic.Bool
}

func (cli *pauseMergeClone) RunMirrorTransfer(ctx context.Context, dir, token string, args ...string) error {
	if slices.Contains(args, "clone") && cli.first.CompareAndSwap(false, true) {
		// Model a canceled native transfer that wrote scratch before exiting.
		if err := os.WriteFile(filepath.Join(dir, "partial-transfer"), []byte("partial"), 0o600); err != nil {
			return err
		}
		close(cli.started)
		<-ctx.Done()
		return ctx.Err()
	}
	return cli.CLI.RunMirrorTransfer(ctx, dir, token, args...)
}

func TestOfficialRemoteLargeOrdinaryWebMerge(t *testing.T) {
	f := newNativeMergeTrial(t)
	const assetSize = 513 << 20
	required, err := mergeDiskBudget([]mirrorbridge.LoreMergeTreeUsage{{Bytes: assetSize}})
	if err != nil {
		t.Fatal(err)
	}
	if available, err := mergeAvailableDisk(f.root); err != nil || available < required+(3<<30) {
		t.Skipf("large stock Lore fixture requires %d bytes of free disk, have %d (%v)", required+(3<<30), available, err)
	}
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "large-merge.db"))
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
	native := &pauseMergeClone{CLI: cli, started: make(chan struct{})}
	service := RegisterWithOptions(mux, db, testUserID, native, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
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
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	f.commit(workspace, "base.txt", "base")
	target := f.get(workspace, "main", false)
	f.run(workspace, "branch", "create", "feature", "--scope", "default")
	f.run(workspace, "branch", "switch", "feature")

	// Write actual bytes (not a sparse file) without holding the asset in Go
	// memory. Reuse random blocks to keep local CI transport load bounded.
	data := make([]byte, 1<<20)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(workspace, "assets.bin"))
	if err != nil {
		t.Fatal(err)
	}
	expected := sha256.New()
	for range assetSize / len(data) {
		if _, err := io.Copy(io.MultiWriter(file, expected), bytes.NewReader(data)); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "stage", "assets.bin")
	f.run(workspace, "commit", "large source content")
	f.run(workspace, "push")
	source := f.get(workspace, "feature", false)
	f.run(workspace, "branch", "switch", "main")
	f.commit(workspace, "target.txt", "target-only edit")
	target = f.get(workspace, "main", false)

	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_requests
		(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,
			source_branch_id,target_branch_id,base_revision,head_revision)
		VALUES (?,?,?,'Large ordinary merge','','open','feature','main',?,?,?,?,?,?)`,
		id, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp(), source.ID, target.ID, target.Latest, source.Latest); err != nil {
		t.Fatal(err)
	}
	canceledDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-Cancel") != "" {
			defer close(canceledDone)
		}
		mux.ServeHTTP(w, r)
	}))
	defer server.Close()
	endpoint := server.URL + "/api/v1/repos/" + repoID + "/pulls/" + id + "/merge"
	cancelCtx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cancelRequest, err := http.NewRequestWithContext(cancelCtx, http.MethodPost, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	cancelRequest.Header.Set("X-Test-User", seed.OwnerID)
	cancelRequest.Header.Set("X-Test-Cancel", "1")
	fromClient := make(chan error, 1)
	go func() {
		response, err := server.Client().Do(cancelRequest)
		if response != nil {
			_ = response.Body.Close()
		}
		fromClient <- err
	}()
	select {
	case <-native.started:
		cancel()
	case err := <-fromClient:
		t.Fatalf("HTTP canceled merge did not reach the native transfer: %v", err)
	case <-cancelCtx.Done():
		t.Fatal("native transfer did not start before deadline")
	}
	select {
	case <-canceledDone:
	case <-time.After(5 * time.Second):
		t.Fatal("merge handler did not stop on client disconnect")
	}
	if err := <-fromClient; err == nil {
		t.Fatal("canceled request unexpectedly returned a success response")
	}
	var pendingBefore string
	if err := db.QueryRow("SELECT COALESCE(merge_revision,'') FROM pull_requests WHERE id = ?", id).Scan(&pendingBefore); err != nil || pendingBefore != "" {
		t.Fatalf("canceled attempt recorded a candidate: %q (%v)", pendingBefore, err)
	}
	tipBefore, err := service.actualMergeBranch(t.Context(), workspace, "", target.ID)
	if err != nil || tipBefore != target.Latest {
		t.Fatalf("canceled attempt moved native target: %s (%v)", tipBefore, err)
	}
	if entries, err := os.ReadDir(service.mergeRoot(false)); err != nil || len(entries) != 0 {
		t.Fatalf("canceled attempt left staging: %v %v", entries, err)
	}

	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Test-User", seed.OwnerID)
	response, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var result pullMergeResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil || response.StatusCode != http.StatusOK || result.State != "merged" {
		t.Fatalf("large API merge = %d %+v (%v)", response.StatusCode, result, err)
	}
	tip, err := service.actualMergeBranch(t.Context(), workspace, "", target.ID)
	if err != nil || tip != result.Revision {
		t.Fatalf("published exact tip = %s (%v), merge %s", tip, err, result.Revision)
	}
	clone := f.clone("verify-large-merge", target.ID)
	tree := f.run(clone, "--offline", "revision", "info", result.Revision)
	if !strings.Contains(tree, `"parent":["`+target.Latest+`","`+source.Latest+`"]`) {
		t.Fatalf("native merge did not record both parents: %s", tree)
	}
	file, err = os.Open(filepath.Join(clone, "assets.bin"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	observed := sha256.New()
	n, err := io.Copy(observed, file)
	if err != nil || n != assetSize || !bytes.Equal(observed.Sum(nil), expected.Sum(nil)) {
		t.Fatalf("native clone contains different asset (%d bytes, %v)", n, err)
	}
	if file, err := os.ReadFile(filepath.Join(clone, "target.txt")); err != nil || string(file) != "target-only edit" {
		t.Fatalf("native clone contains different target edit (%q, %v)", file, err)
	}
	var state, revision, pending string
	err = db.QueryRow("SELECT state, COALESCE(merged_revision,''), COALESCE(merge_revision,'') FROM pull_requests WHERE id = ?", id).Scan(&state, &revision, &pending)
	if err != nil || state != "merged" || revision != result.Revision || pending != "" {
		t.Fatalf("database result = %s %s %s (%v)", state, revision, pending, err)
	}
	server.Close()
	entries, err := os.ReadDir(service.mergeRoot(false))
	if err != nil || len(entries) != 0 {
		t.Fatalf("merge left scratch after confirmation: %v %v", entries, err)
	}
	t.Logf("verified %d-byte asset and both native merge parents at %s", n, result.Revision)
}
