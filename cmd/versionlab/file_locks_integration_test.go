package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Open-VCS/VersionLab/internal/loreserver"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOfficialNativeAdvisoryFileLocks(t *testing.T) {
	loreServer := os.Getenv("VERSIONLAB_TEST_LORESERVER")
	loreCLI := os.Getenv("VERSIONLAB_TEST_LORE")
	if loreServer == "" || loreCLI == "" {
		t.Skip("set VERSIONLAB_TEST_LORESERVER and VERSIONLAB_TEST_LORE to official v0.15.0 binaries")
	}

	const (
		orgID        = "33333333-3333-3333-3333-333333333333"
		projectID    = "44444444-4444-4444-4444-444444444444"
		legacySecret = "scope-integration-secret"
	)
	root := t.TempDir()
	dbPath := filepath.Join(root, "versionlab.db")
	seedOrgProject(t, dbPath, orgID, projectID)

	lorePort := freePort(t)
	healthPort := freePort(t)
	t.Setenv("VERSIONLAB_LORE_SERVER_BINARY", loreServer)
	t.Setenv("VERSIONLAB_LORE_DATA_ROOT", filepath.Join(root, "lore"))
	t.Setenv("VERSIONLAB_LORE_BIND_HOST", "127.0.0.1")
	t.Setenv("VERSIONLAB_LORE_PORT", fmt.Sprint(lorePort))
	t.Setenv("VERSIONLAB_LORE_HEALTH_PORT", fmt.Sprint(healthPort))
	t.Setenv("VERSIONLAB_LORE_EXPECTED_VERSION", loreserver.DefaultExpectedVersion)
	t.Setenv("VERSIONLAB_LORE_JWT_SECRET", legacySecret)
	t.Setenv("VERSIONLAB_LORE_AUTH_URL", "")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	baseURL := "http://" + listener.Addr().String()
	t.Setenv("VERSIONLAB_PUBLIC_URL", baseURL)
	cfg := loadConfig()
	cfg.loreBinary = loreCLI
	cfg.databaseURL = "sqlite://" + dbPath
	cfg.bindAddress = listener.Addr().String()
	cfg.publicURL = baseURL
	cfg.repoRoot = filepath.Join(root, "workspaces")
	cfg.loreAudience = []string{"lore"}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: io.Discard, listener: listener})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-result:
		case <-time.After(60 * time.Second):
			t.Error("serve did not stop")
		}
	})
	waitHTTPReady(t, baseURL+"/ready")

	owner := newSessionClient(t, baseURL)
	ownerID := owner.register(t, "owner", "owner@example.com", "strong-test-password")
	insertMembership(t, dbPath, orgID, ownerID, "owner")

	code, body := owner.request(t, http.MethodPost, "/api/v1/projects/"+projectID+"/repos",
		map[string]string{"slug": "read-only-scope", "visibility": "private"})
	if code != http.StatusCreated {
		t.Fatalf("HTTP create = %d: %s", code, body)
	}
	var created struct {
		ID                string `json:"id"`
		LoreRemoteName    string `json:"lore_remote_name"`
		ProvisioningState string `json:"provisioning_state"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.ProvisioningState != "active" || created.LoreRemoteName == "" {
		t.Fatalf("created = %+v", created)
	}

	workspace := workspaceFor(t, dbPath, cfg.repoRoot, created.ID)
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("scope baseline\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body = owner.request(t, http.MethodPost, "/api/v1/repos/"+created.ID+"/commit",
		map[string]any{"message": "baseline", "files": []string{"README.md"}})
	if code != http.StatusOK {
		t.Fatalf("HTTP commit = %d: %s", code, body)
	}

	remote := fmt.Sprintf("lore://127.0.0.1:%d/%s", lorePort, created.LoreRemoteName)

	ownerHome := filepath.Join(root, "owner-native")
	ownerToken := owner.createManagedToken(t, "owner-native")
	loginNativeToken(t, loreCLI, root, ownerHome, remote, ownerToken)
	ownerClone := filepath.Join(root, "owner-clone")
	mustRunLore(t, loreCLI, root, ownerHome, "clone", "--bare", remote, ownerClone)

	writer := newSessionClient(t, baseURL)
	writerID := writer.register(t, "writer", "writer@example.com", "strong-test-password")
	code, body = owner.request(t, http.MethodPost, "/api/v1/repos/"+created.ID+"/collaborators",
		map[string]string{"user_id": writerID, "role": "write"})
	if code != 201 {
		t.Fatalf("grant: %d %s", code, body)
	}
	writerHome := filepath.Join(root, "writer-native")
	writerToken := writer.createManagedToken(t, "writer-native")
	loginNativeToken(t, loreCLI, root, writerHome, remote, writerToken)
	writerClone := filepath.Join(root, "writer-clone")
	mustRunLore(t, loreCLI, root, writerHome, "clone", remote, writerClone)

	tip := func() (string, string) {
		raw, err := runLoreCommand(loreCLI, writerClone, writerHome,
			"--json", "--remote", "branch", "info", "main")
		if err != nil {
			t.Fatalf("native tip: %v %s", err, raw)
		}
		for line := range strings.SplitSeq(raw, "\n") {
			var row struct {
				TagName string
				Data    struct{ ID, LatestRemote string }
			}
			if json.Unmarshal([]byte(line), &row) == nil && row.TagName == "branchInfo" {
				return row.Data.ID, row.Data.LatestRemote
			}
		}
		t.Fatalf("native branch tip missing: %s", raw)
		return "", ""
	}
	type view struct {
		Locked     bool   `json:"locked"`
		HeldByYou  bool   `json:"held_by_you"`
		CanAcquire bool   `json:"can_acquire"`
		CanRelease bool   `json:"can_release"`
		Owner      string `json:"owner"`
		Branch     string `json:"branch"`
	}
	branch, pin := tip()
	path := "/api/v1/repos/" + created.ID + "/file-lock"
	query := func(rev string) string {
		return path + "?" + (url.Values{"path": {"README.md"}, "revision": {rev}}).Encode()
	}
	requireView := func(code int, data []byte) view {
		t.Helper()
		var v view
		if err := json.Unmarshal(data, &v); code != 200 || err != nil || v.Branch != branch {
			t.Fatalf("file lock state: %d %s (%v)", code, data, err)
		}
		return v
	}
	act := func(action, rev string) map[string]string {
		return map[string]string{"path": "README.md", "branch": branch, "revision": rev, "action": action}
	}

	reader := newSessionClient(t, baseURL)
	readerID := reader.register(t, "reader", "reader@example.com", "strong-test-password")
	if code, raw := reader.request(t, http.MethodGet, query(pin), nil); code != 404 {
		t.Fatalf("private repo outside viewer: %d %s", code, raw)
	}
	if code, raw := owner.request(t, http.MethodPost, "/api/v1/repos/"+created.ID+"/collaborators",
		map[string]string{"user_id": readerID, "role": "read"}); code != 201 {
		t.Fatalf("reader grant: %d %s", code, raw)
	}
	vRead := requireView(reader.request(t, http.MethodGet, query(pin), nil))
	if vRead.Locked || vRead.CanAcquire || vRead.CanRelease {
		t.Fatalf("read-only lock state %+v", vRead)
	}
	if code, raw := reader.request(t, http.MethodPost, path, act("acquire", pin)); code != 403 {
		t.Fatalf("reader acquire: %d %s", code, raw)
	}
	if v := requireView(owner.request(t, http.MethodGet, query(pin), nil)); v.Locked || !v.CanAcquire {
		t.Fatalf("initial lock state %+v", v)
	}
	v := requireView(owner.request(t, http.MethodPost, path, act("acquire", pin)))
	if !v.Locked || !v.HeldByYou || !v.CanRelease || v.Owner != "owner" {
		t.Fatalf("acquired state %+v", v)
	}
	native, err := runLoreCommand(loreCLI, writerClone, writerHome,
		"--json", "--remote", "lock", "query", "--branch="+branch, "--path=README.md")
	if err != nil || !strings.Contains(native, `"owner":"`+ownerID+`"`) {
		t.Fatalf("stock second user did not see owner lock: %v %s", err, native)
	}
	v = requireView(writer.request(t, http.MethodGet, query(pin), nil))
	if !v.Locked || v.HeldByYou || v.CanAcquire || v.CanRelease || v.Owner != "owner" {
		t.Fatalf("foreign state %+v", v)
	}
	for _, action := range []string{"acquire", "release"} {
		if status, raw := writer.request(t, http.MethodPost, path, act(action, pin)); status != 409 {
			t.Fatalf("non-owner %s: %d %s", action, status, raw)
		}
	}
	if raw, err := runLoreCommand(loreCLI, writerClone, writerHome, "--remote", "lock", "release", "--", "README.md"); err == nil ||
		!strings.Contains(raw, "locked by somebody else") {
		t.Fatalf("native non-owner release: %v %s", err, raw)
	}

	// Stock Lore 0.15 locks are advisory. A second writer can still
	// stage, commit and push an edit to the file while the lock exists.
	if err := os.WriteFile(filepath.Join(writerClone, "README.md"), []byte("writer test\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mustRunLore(t, loreCLI, writerClone, writerHome, "stage", "--", "README.md")
	mustRunLore(t, loreCLI, writerClone, writerHome, "commit", "writer while owner locked")
	mustRunLore(t, loreCLI, writerClone, writerHome, "push")
	_, newPin := tip()
	if newPin == pin {
		t.Fatal("native push did not advance the branch")
	}
	if code, raw := owner.request(t, http.MethodPost, path, act("release", pin)); code != 409 {
		t.Fatalf("historical pin %d %s", code, raw)
	}
	v = requireView(owner.request(t, http.MethodGet, query(newPin), nil))
	if !v.HeldByYou || !v.CanRelease {
		t.Fatalf("lock did not persist across native push: %+v", v)
	}
	if v = requireView(owner.request(t, http.MethodPost, path, act("release", newPin))); v.Locked || !v.CanAcquire {
		t.Fatalf("released state %+v", v)
	}
	// Changes started from native clients appear in the web panel too.
	mustRunLore(t, loreCLI, writerClone, writerHome, "--remote", "lock", "acquire", "--", "README.md")
	if v = requireView(owner.request(t, http.MethodGet, query(newPin), nil)); !v.Locked || v.HeldByYou || v.Owner != "writer" {
		t.Fatalf("native-acquired writer lock in VersionLab: %+v", v)
	}
	if v = requireView(writer.request(t, http.MethodPost, path, act("release", newPin))); v.Locked {
		t.Fatalf("web release of native-acquired lock %+v", v)
	}
	v = requireView(writer.request(t, http.MethodPost, path, act("acquire", newPin)))
	if !v.HeldByYou || v.Owner != "writer" {
		t.Fatalf("writer's acquired lock %+v", v)
	}
	if v = requireView(writer.request(t, http.MethodPost, path, act("release", newPin))); v.Locked {
		t.Fatalf("writer's release %+v", v)
	}
}
