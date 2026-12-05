package repoapi

import (
	"context"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
)

// These tests require the official v0.15.0 binaries, for example:
//
//	SOURCELAB_TEST_LORESERVER=/tmp/loreserver-v0.15.0/loreserver \
//	SOURCELAB_TEST_LORE=/tmp/lore-v0.15.0/lore \
//	go test ./internal/repoapi -run TestOfficialRemote -v
func officialLoreBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("SOURCELAB_TEST_LORE")
	if binary == "" {
		t.Skip("set SOURCELAB_TEST_LORE to the official Lore CLI")
	}
	return binary
}

func officialLoreServerBinary(t *testing.T) string {
	t.Helper()
	binary := os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER to the official loreserver")
	}
	return binary
}

func repoFreeTCPPort(t *testing.T) uint16 {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return uint16(listener.Addr().(*net.TCPAddr).Port)
}

func runOfficialLore(t *testing.T, binary, home, dir string, args ...string) {
	t.Helper()
	command := exec.Command(binary, args...)
	command.Dir = dir
	command.Env = append(os.Environ(),
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("lore %s: %v\n%s", strings.Join(args, " "), err, output)
	}
}

// TestOfficialRemoteProvisioningSharesContentWithNativeClients proves the
// release-gate contract: a repository created through the HTTP surface is the
// same native repository a stock client clones, a web commit is visible to a
// fresh native clone, and a native push is visible to the web reader.
func TestOfficialRemoteProvisioningSharesContentWithNativeClients(t *testing.T) {
	loreServer := officialLoreServerBinary(t)
	loreCLI := officialLoreBinary(t)

	supervisor, err := loreserver.New(loreserver.Config{
		Binary:       loreServer,
		DataRoot:     t.TempDir(),
		BindHost:     "127.0.0.1",
		PublicPort:   repoFreeTCPPort(t),
		HealthPort:   repoFreeTCPPort(t),
		LogWriter:    io.Discard,
		StartTimeout: 45 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := supervisor.Start(ctx); err != nil {
		t.Fatalf("start loreserver: %v\n%s", err, strings.Join(supervisor.Logs(40), "\n"))
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), supervisor.ShutdownTimeout())
		defer stopCancel()
		_ = supervisor.Stop(stopCtx)
	})

	cli, err := lore.Open(loreCLI)
	if err != nil {
		t.Fatal(err)
	}
	db := newTestDB(t)
	seed := seedBase(t, db)
	root := t.TempDir()
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root:          root,
		RemoteBaseURL: "lore://" + supervisor.GRPCAddress(),
	})

	rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "shared-repo", "visibility": "private"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, body = %s", rec.Code, rec.Body)
	}
	created := decode[repositoryResponse](t, rec)
	if created.ProvisioningState != "active" {
		t.Fatalf("created = %+v", created)
	}

	var storageID, loreID string
	if err := db.QueryRow(`SELECT storage_id, lore_repository_id FROM repositories WHERE id = ?`, created.ID).
		Scan(&storageID, &loreID); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(root, storageID)
	configData, err := os.ReadFile(filepath.Join(workspace, ".lore", "config.toml"))
	if err != nil {
		t.Fatalf("read workspace config: %v", err)
	}
	// Stock Lore records only the base endpoint in remote_url; the repository
	// is identified by .lore/id, which must be the identity SourceLab persisted
	// before the call so retries and the authorization callback agree.
	if !strings.Contains(string(configData), `remote_url = "lore://`+supervisor.GRPCAddress()+`"`) {
		t.Fatalf("workspace is not bound to the native remote endpoint:\n%s", configData)
	}
	instanceID, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatalf("read workspace Lore id: %v", err)
	}
	if got := hex.EncodeToString(instanceID); got != loreID {
		t.Fatalf("workspace Lore id = %q, want persisted %q", got, loreID)
	}

	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("from web\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec = request(t, mux, http.MethodPost, "/api/v1/repos/"+created.ID+"/commit", seed.OwnerID,
		map[string]any{"message": "web change", "files": []string{"README.md"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("web commit = %d, body = %s", rec.Code, rec.Body)
	}

	home := t.TempDir()
	cloneDir := filepath.Join(root, "native-clone")
	remoteURL := "lore://" + supervisor.GRPCAddress() + "/owner/shared-repo"
	runOfficialLore(t, loreCLI, home, root, "repository", "clone", remoteURL, cloneDir)
	cloned, err := os.ReadFile(filepath.Join(cloneDir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(cloned) != "from web\n" {
		t.Fatalf("native clone content = %q, want web commit", cloned)
	}

	if err := os.WriteFile(filepath.Join(cloneDir, "README.md"), []byte("from native\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runOfficialLore(t, loreCLI, home, cloneDir, "--repository", cloneDir, "stage", "README.md")
	runOfficialLore(t, loreCLI, home, cloneDir, "--repository", cloneDir, "commit", "native change")
	runOfficialLore(t, loreCLI, home, cloneDir, "--repository", cloneDir, "push")

	rec = request(t, mux, http.MethodGet, "/api/v1/repos/"+created.ID+"/readme", seed.OwnerID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("web readme after native push = %d, body = %s", rec.Code, rec.Body)
	}
	readme := decode[readmeResponse](t, rec)
	if readme.Content != "from native\n" {
		t.Fatalf("web readme after native push = %q, want native content", readme.Content)
	}
}
