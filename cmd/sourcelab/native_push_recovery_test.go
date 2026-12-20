package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/loreserver"
	"github.com/Open-VCS/SourceLab/internal/nativepush"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/pelletier/go-toml/v2"
)

// Exercise an actual failed *first-party* post invocation. Do not shorten a
// deadline or call the observer in this test. The normal minute-scale scan
// must recover an exact revision that never reached the push receiver.
func TestOfficialNativePostPushLossRecoversByPolling(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if runtime.GOOS != "linux" || bin == "" || daemon == "" {
		t.Skip("requires managed Linux and both official Lore binaries")
	}
	requirePinnedLoreTools(t, bin, daemon)
	d := startMirrorInstance(t, bin, daemon)
	repo := d.create(t, "native-post-loss")
	old := d.seed(t, repo, "first.txt", []byte("old native tip"))
	path := "/api/v1/repos/" + repo.ID
	status, body := d.owner.request(t, http.MethodPost, path+"/webhooks", map[string]any{"url": "https://example.invalid/hook", "secret": strings.Repeat("fixture", 8), "events": []string{repositoryhook.BranchTipChanged}})
	var endpoint repositoryhook.Endpoint
	if status != 201 || json.Unmarshal(body, &endpoint) != nil || endpoint.ID == "" {
		t.Fatalf("cannot enable scoped branch observer: %d", status)
	}
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	wait := func(limit time.Duration, fn func() bool) {
		t.Helper()
		end := time.Now().Add(limit)
		for time.Now().Before(end) {
			if fn() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("timed out waiting for scheduled observation")
	}
	wait(25*time.Second, func() bool {
		var baseline, lease string
		var next int64
		err := db.QueryRow("SELECT baseline,lease,next_scan FROM repository_webhook_branch_subscriptions WHERE endpoint_id=?", endpoint.ID).Scan(&baseline, &lease, &next)
		return err == nil && lease == "" && strings.Contains(baseline, old) && next > time.Now().Unix()+30
	})
	fifo := isolatedNativePushFIFO(t, d.root)
	// Only this fixture's FIFO changes. Stock child, app, observer and ACLs
	// remain up; the production helper refuses an incorrectly-mode'd FIFO.
	if err := os.Chmod(fifo, 0400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(fifo, 0600) })
	remote := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "home")
	mirrorLogin(t, bin, t.TempDir(), home, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "native-post-notification-loss"))
	dir := filepath.Join(t.TempDir(), "checkout")
	mirrorCLI(t, bin, t.TempDir(), home, d.ca, "clone", remote, dir)
	branch := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "branch", "info"), "branchInfo", "id")
	var nativeID string
	if err := db.QueryRow("SELECT lore_repository_id FROM repositories WHERE id=?", repo.ID).Scan(&nativeID); err != nil {
		t.Fatal(err)
	}
	if err := nativepush.Send([]string{fifo, nativeID, branch}); err == nil {
		t.Fatal("failed to disable local notification delivery")
	}
	mirrorWrite(t, filepath.Join(dir, "after.txt"), []byte("new bytes despite notification loss"))
	mirrorCLI(t, bin, dir, home, d.ca, "stage", "after.txt")
	mirrorCLI(t, bin, dir, home, d.ca, "commit", "Native commit while hook delivery unavailable")
	mirrorCLI(t, bin, dir, home, d.ca, "push")
	next := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	if next == old || len(next) != 64 {
		t.Fatal("native push was not committed despite a failed notification")
	}
	var rawDelivery string
	start := time.Now()
	wait(80*time.Second, func() bool {
		return db.QueryRow("SELECT payload FROM repository_webhook_deliveries WHERE endpoint_id=? AND event=?", endpoint.ID, repositoryhook.BranchTipChanged).Scan(&rawDelivery) == nil
	})
	var e repositoryhook.Payload
	if json.Unmarshal([]byte(rawDelivery), &e) != nil || e.RepositoryID != repo.ID || e.Branch == nil || *e.Branch != (repositoryhook.BranchTip{ID: branch, PreviousRevision: old, Revision: next}) {
		t.Fatal("periodic recovery did not publish the authoritative old and new revisions")
	}
	t.Logf("First-party delivery unavailable; stock push succeeded, unmodified periodic observer found exact remote tip after %s", time.Since(start).Round(time.Second))
}

func TestNoManagedPushInReadOnlyOrOverriddenServer(t *testing.T) {
	for name, tc := range map[string]struct {
		readOnly bool
		expected string
	}{"read-only": {true, ""}, "older pinned server": {false, "0.15.0"}} {
		t.Run(name, func(t *testing.T) {
			cfg := loreserver.Config{ExpectedVersion: tc.expected}
			if h := managedPostPush(t.Context(), &cfg, tc.readOnly, io.Discard, func(context.Context, string, string) { t.Error("unexpected notification") }); h != nil {
				h.Close()
				t.Fatal("unexpected managed hook")
			}
		})
	}
}

func isolatedNativePushFIFO(t *testing.T, root string) string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root, "lore", "config", "run-*", "sourcelab.toml"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("could not locate isolated hook config: %v", err)
	}
	raw, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Hooks struct {
			Command struct{ Run []struct{ Args []string } }
		}
	}
	if err := toml.Unmarshal(raw, &config); err != nil || len(config.Hooks.Command.Run) != 1 {
		t.Fatalf("expected one fixed managed Lore command: %v", err)
	}
	args := config.Hooks.Command.Run[0].Args
	if len(args) != 4 || args[0] != nativepush.Command || args[2] != "{repository}" || args[3] != "{branch}" {
		t.Fatal("unexpected fixed managed Lore helper arguments")
	}
	p := args[1]
	if !filepath.IsAbs(p) || filepath.Base(p) != "notify" || !strings.HasPrefix(filepath.Base(filepath.Dir(p)), "sl-hook-") {
		t.Fatal("not an isolated native hook FIFO path")
	}
	if info, err := os.Lstat(p); err != nil || info.Mode()&os.ModeNamedPipe == 0 || info.Mode().Perm() != 0600 {
		t.Fatalf("not an isolated native hook FIFO: %v", err)
	}
	return p
}
