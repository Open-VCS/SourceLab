package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestOfficialLoreObservedTipCanDriveExactCIStatus(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if bin == "" || daemon == "" {
		t.Skip("official stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstance(t, bin, daemon)
	repo := d.create(t, "observed-ci")
	old := d.seed(t, repo, "initial.txt", []byte("initial"))
	path := "/api/v1/repos/" + repo.ID
	code, body := d.owner.request(t, http.MethodPost, path+"/webhooks", map[string]any{
		"url": "https://receiver.example.test/ci", "secret": strings.Repeat("fixture", 8), "events": []string{repositoryhook.BranchTipChanged},
	})
	var endpoint repositoryhook.Endpoint
	if code != 201 || json.Unmarshal(body, &endpoint) != nil || endpoint.ID == "" {
		t.Fatalf("enable observer: %d %s", code, body)
	}
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	wait := func(fn func() bool) {
		t.Helper()
		deadline := time.Now().Add(35 * time.Second)
		for time.Now().Before(deadline) {
			if fn() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("observer did not verify and persist expected native branch state")
	}
	var baseline string
	wait(func() bool {
		err := db.QueryRow("SELECT baseline FROM repository_webhook_branch_subscriptions WHERE endpoint_id=?", endpoint.ID).Scan(&baseline)
		return err == nil && strings.Contains(baseline, old)
	})
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_webhook_deliveries WHERE endpoint_id=?", endpoint.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("first observation sent history: %d %v", count, err)
	}
	native := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "lore")
	mirrorLogin(t, bin, t.TempDir(), home, d.ca, d.webURL, native, d.owner.createManagedToken(t, "native-observer-writer"))
	dir := filepath.Join(t.TempDir(), "native")
	mirrorCLI(t, bin, t.TempDir(), home, d.ca, "clone", native, dir)
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("changed natively"), 0600); err != nil {
		t.Fatal(err)
	}
	mirrorCLI(t, bin, dir, home, d.ca, "stage", "new.txt")
	mirrorCLI(t, bin, dir, home, d.ca, "commit", "Advance the stock native branch")
	mirrorCLI(t, bin, dir, home, d.ca, "push")
	branch := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "repository", "info", native), "repositoryData", "defaultBranch")
	next := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	if next == old {
		t.Fatal("native push did not advance branch")
	}
	if _, err := db.Exec("UPDATE repository_webhook_branch_subscriptions SET next_scan=0 WHERE endpoint_id=?", endpoint.ID); err != nil {
		t.Fatal(err)
	}
	var raw string
	wait(func() bool {
		return db.QueryRow("SELECT payload FROM repository_webhook_deliveries WHERE endpoint_id=? AND event=?", endpoint.ID, repositoryhook.BranchTipChanged).Scan(&raw) == nil
	})
	var event repositoryhook.Payload
	if json.Unmarshal([]byte(raw), &event) != nil || event.RepositoryID != repo.ID || event.Branch == nil || *event.Branch != (repositoryhook.BranchTip{ID: branch, Revision: next, PreviousRevision: old}) {
		t.Fatalf("unexpected event: %s", raw)
	}
	code, body = d.owner.request(t, http.MethodPost, path+"/revision-status-credentials", map[string]any{"context": "ci/observed", "expires_in_days": 30})
	var credential struct{ Token string }
	if code != 201 || json.Unmarshal(body, &credential) != nil || credential.Token == "" {
		t.Fatalf("create scoped CI credential: %d", code)
	}
	input, _ := json.Marshal(map[string]string{"branch_id": event.Branch.ID, "revision": event.Branch.Revision, "state": "success"})
	req, err := http.NewRequest(http.MethodPost, d.webURL+repoapi.RevisionStatusIngestPath, bytes.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+credential.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != 204 {
		t.Fatalf("verified native observed status was refused: %d", res.StatusCode)
	}
	code, body = d.owner.request(t, http.MethodGet, path+"/revision-statuses?revision="+next, nil)
	if code != 200 || !strings.Contains(string(body), "ci/observed") {
		t.Fatalf("observed status missing %d %s", code, body)
	}
	code, body = d.owner.request(t, http.MethodGet, path+"/revision-statuses?revision="+old, nil)
	if code != 200 || strings.Contains(string(body), "ci/observed") {
		t.Fatalf("observed status leaked onto previous pin %d %s", code, body)
	}
}
