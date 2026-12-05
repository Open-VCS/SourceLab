package repoapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const completeEvent = `{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`

// remoteCLI records native arguments and can fail the first create to model a
// crash after the remote accepted the id but before the workspace was bound.
type remoteCLI struct {
	mu         sync.Mutex
	attempts   int
	failFirst  bool
	createID   string
	createArgs []string
	pushArgs   []string
	syncArgs   []string
	runHook    func(dir string, args []string) (string, bool)
}

func (c *remoteCLI) Create(_ context.Context, _ string, _ string) (string, error) {
	return "", errors.New("remote provisioning must not use the local create path")
}

func (c *remoteCLI) ID(_ context.Context, _ string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.createID == "" {
		return "", errors.New("no local instance")
	}
	return c.createID, nil
}

func (c *remoteCLI) Run(_ context.Context, dir string, _ bool, args ...string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	joined := strings.Join(args, " ")
	switch {
	case strings.Contains(joined, "repository create"):
		c.attempts++
		c.createArgs = append([]string(nil), args...)
		id := argumentAfter(args, "--id")
		if c.failFirst && c.attempts == 1 {
			return "", errors.New("simulated create interruption")
		}
		if err := os.MkdirAll(filepath.Join(dir, ".lore"), 0o755); err != nil {
			return "", err
		}
		c.createID = id
		return `{"tagName":"repositoryCreate","data":{"id":"` + id + `"}}` + "\n" + completeEvent, nil
	case strings.Contains(joined, "push"):
		c.pushArgs = append([]string(nil), args...)
		return completeEvent, nil
	case strings.Contains(joined, "sync"):
		c.syncArgs = append([]string(nil), args...)
		return completeEvent, nil
	default:
		if c.runHook != nil {
			if output, handled := c.runHook(dir, args); handled {
				return output, nil
			}
		}
		return completeEvent, nil
	}
}

func argumentAfter(args []string, flag string) string {
	for i, arg := range args {
		if arg == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func containsArg(args []string, flag, value string) bool {
	for i, arg := range args {
		if arg == flag && i+1 < len(args) && args[i+1] == value {
			return true
		}
	}
	return false
}

func TestRemoteProvisioningFailureLeavesNoRepositoryRow(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	root := t.TempDir()
	cli := &remoteCLI{failFirst: true}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root:          root,
		RemoteBaseURL: "lore://127.0.0.1:41337/",
		Tokens: TokenProviderFunc(func(_ context.Context, userID string) (string, error) {
			if userID != seed.OwnerID {
				return "", errors.New("unexpected user")
			}
			return "native-token", nil
		}),
	})

	body := map[string]string{"slug": "remote-repo", "visibility": "private"}
	rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, body)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("first create status = %d, body = %s", rec.Code, rec.Body)
	}

	// A failed provision leaves no row and no workspace to browse or clean up.
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM repositories WHERE project_id = ? AND slug = ?`,
		seed.ProjectID, "remote-repo").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed create left %d repository rows", count)
	}
	if entries, err := os.ReadDir(root); err != nil {
		t.Fatal(err)
	} else if len(entries) != 0 {
		t.Fatalf("failed create left workspaces: %v", entries)
	}

	// Repeating the create is a fresh attempt, not a retry of a persisted row.
	rec = request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("retry create status = %d, body = %s", rec.Code, rec.Body)
	}
	created := decode[repositoryResponse](t, rec)
	if created.ProvisioningState != "active" {
		t.Fatalf("provisioning state = %q", created.ProvisioningState)
	}
	if cli.attempts != 2 {
		t.Fatalf("create attempts = %d, want 2", cli.attempts)
	}
	if got := argumentAfter(cli.createArgs, "--id"); !validLoreRepositoryID(got) {
		t.Fatalf("create id = %q, want 32 lowercase hex", got)
	}
	if !containsArg(cli.createArgs, "--access-token", "native-token") {
		t.Fatalf("create args missing caller credential: %v", cli.createArgs)
	}
	if !strings.Contains(strings.Join(cli.createArgs, " "), "lore://127.0.0.1:41337/owner/remote-repo") {
		t.Fatalf("create args missing remote URL: %v", cli.createArgs)
	}

	var ownerID string
	if err := db.QueryRow(`SELECT owner_id FROM repositories WHERE id = ?`, created.ID).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if ownerID != seed.OwnerID {
		t.Fatalf("owner_id = %q, want %q", ownerID, seed.OwnerID)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+created.ID, seed.OutsiderID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("outsider private get = %d, want 404", rec.Code)
	}
}

func TestRemoteCommitPushesAndReadSyncs(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	root := t.TempDir()
	repoID, storageID := insertActiveRepository(t, db, seed, "public")
	if err := os.MkdirAll(filepath.Join(root, storageID, ".lore"), 0o755); err != nil {
		t.Fatal(err)
	}

	content := "shared content\n"
	cli := &remoteCLI{}
	cli.runHook = func(dir string, args []string) (string, bool) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "file write"):
			output := argumentAfter(args, "--output")
			if output == "" {
				return "", false
			}
			if err := os.WriteFile(output, []byte(content), 0o600); err != nil {
				return "", false
			}
			return completeEvent, true
		case strings.Contains(joined, "stage"):
			return `{"tagName":"fileStageEnd","data":{"count":{"totalCount":1}}}` + "\n" + completeEvent, true
		case strings.Contains(joined, "commit"):
			return `{"tagName":"revisionCommitRevision","data":{"revision":"web-revision"}}` + "\n" + completeEvent, true
		}
		return "", false
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root:          root,
		RemoteBaseURL: "lore://127.0.0.1:41337",
		Tokens: TokenProviderFunc(func(context.Context, string) (string, error) {
			return "native-token", nil
		}),
	})

	rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/commit", seed.OwnerID,
		map[string]any{"message": "web change", "files": []string{"README.md"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("commit = %d, body = %s", rec.Code, rec.Body)
	}
	if !containsArg(cli.pushArgs, "--access-token", "native-token") {
		t.Fatalf("push args missing credential: %v", cli.pushArgs)
	}
	if !strings.Contains(strings.Join(cli.pushArgs, " "), "push") {
		t.Fatalf("push args = %v", cli.pushArgs)
	}

	readme := decode[readmeResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/readme", seed.OwnerID, nil))
	if readme.Content != content {
		t.Fatalf("readme = %+v", readme)
	}
	if !containsArg(cli.syncArgs, "--access-token", "native-token") {
		t.Fatalf("sync args missing credential: %v", cli.syncArgs)
	}
}

func TestRepositoryResponseLoreRemoteURLUsesPublicEndpoint(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	cli := &remoteCLI{}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root:                t.TempDir(),
		RemoteBaseURL:       "lore://127.0.0.1:41337",
		PublicRemoteBaseURL: "lore://lore.example.com:41337",
	})

	rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "public-url-repo", "visibility": "public"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, body = %s", rec.Code, rec.Body)
	}
	created := decode[repositoryResponse](t, rec)
	if created.LoreRemoteURL == nil || *created.LoreRemoteURL != "lore://lore.example.com:41337/owner/public-url-repo" {
		t.Fatalf("lore_remote_url = %v, want configured public endpoint", created.LoreRemoteURL)
	}

	// Pending repositories keep the old null contract.
	if _, err := db.Exec(`UPDATE repositories SET provisioning_state = 'provisioning' WHERE id = ?`, created.ID); err != nil {
		t.Fatal(err)
	}
	pending := decode[repositoryResponse](t, request(t, mux, http.MethodGet,
		"/api/v1/repos/"+created.ID, seed.OwnerID, nil))
	if pending.LoreRemoteURL != nil {
		t.Fatalf("pending lore_remote_url = %v, want nil", pending.LoreRemoteURL)
	}

	// Repository creation without a native remote also keeps the old contract.
	local := &fakeCLI{createID: "local-lore-id"}
	localMux := http.NewServeMux()
	RegisterWithOptions(localMux, db, testUserID, local, Options{
		Root:                t.TempDir(),
		PublicRemoteBaseURL: "lore://lore.example.com:41337",
	})
	rec = request(t, localMux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "local-repo", "visibility": "public"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("local create = %d, body = %s", rec.Code, rec.Body)
	}
	localRepo := decode[repositoryResponse](t, rec)
	if localRepo.LoreRemoteURL != nil {
		t.Fatalf("local-only lore_remote_url = %v, want nil", localRepo.LoreRemoteURL)
	}
}

func TestRemoteProvisioningRejectsUnsafeRemoteName(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	cli := &remoteCLI{}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root:          t.TempDir(),
		RemoteBaseURL: "lore://127.0.0.1:41337",
	})

	rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "bad/../name", "visibility": "public"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unsafe slug = %d, body = %s", rec.Code, rec.Body)
	}
	if cli.attempts != 0 {
		t.Fatalf("unsafe name reached Lore: %v", cli.createArgs)
	}
}
