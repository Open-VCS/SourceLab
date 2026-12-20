package repoapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/lore"
)

type creationIntercept struct {
	LoreCLI
	intercept func(context.Context, string, bool, ...string) (string, error)
}

func (c creationIntercept) Run(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
	return c.intercept(ctx, dir, offline, args...)
}

func TestRepositoryCreationReservesNameWithoutPublishingInFlightRow(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	cli := &remoteCLI{}
	started := make(chan struct{})
	proceed := make(chan struct{})
	var calls atomic.Int32
	intercept := creationIntercept{LoreCLI: cli, intercept: func(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
		if strings.Contains(strings.Join(args, " "), "repository create") && calls.Add(1) == 1 {
			close(started)
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-proceed:
			}
		}
		return cli.Run(ctx, dir, offline, args...)
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, intercept, Options{Root: t.TempDir(), RemoteBaseURL: "lore://127.0.0.1:41337"})
	endpoint := "/api/v1/projects/" + seed.ProjectID + "/repos"
	body := map[string]string{"slug": "one-attempt", "visibility": "public"}
	result := make(chan int, 1)
	go func() { result <- request(t, mux, http.MethodPost, endpoint, seed.OwnerID, body).Code }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first request did not reach native provisioning")
	}
	defer func() {
		select {
		case <-proceed:
		default:
			close(proceed)
		}
	}()
	if got := request(t, mux, http.MethodGet, "/api/v1/repos/by-path/owner/one-attempt", "", nil); got.Code != http.StatusNotFound {
		t.Fatalf("in-flight repo = %d %s", got.Code, got.Body)
	}
	if got := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); got.Code != http.StatusOK || len(decode[[]repositoryResponse](t, got)) != 0 {
		t.Fatalf("in-flight project repo = %d %s", got.Code, got.Body)
	}
	if got := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, body); got.Code != http.StatusConflict {
		t.Fatalf("duplicate create = %d %s", got.Code, got.Body)
	}
	close(proceed)
	if status := <-result; status != http.StatusCreated || calls.Load() != 1 {
		t.Fatalf("first create = %d, native calls = %d", status, calls.Load())
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_creations").Scan(&count); err != nil || count != 0 {
		t.Fatalf("published creation retained %d receipt(s), %v", count, err)
	}
}

func TestRepositoryCreationRetainsBoundWorkspaceAfterSQLFailure(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	cli := &remoteCLI{}
	root := t.TempDir()
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: root, RemoteBaseURL: "lore://127.0.0.1:41337"})
	if _, err := db.Exec(`CREATE TRIGGER reject_repository_insert BEFORE INSERT ON repositories
		BEGIN SELECT RAISE(ABORT, 'simulated database failure'); END`); err != nil {
		t.Fatal(err)
	}
	endpoint := "/api/v1/projects/" + seed.ProjectID + "/repos"
	body := map[string]string{"slug": "try-again", "visibility": "private"}
	if got := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, body); got.Code != http.StatusInternalServerError {
		t.Fatalf("failed SQL = %d %s", got.Code, got.Body)
	}
	var repoID, nativeID, storageID string
	if err := db.QueryRow("SELECT repository_id, lore_id, storage_id FROM repository_creations").Scan(&repoID, &nativeID, &storageID); err != nil {
		t.Fatal(err)
	}
	if got := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID, seed.OwnerID, nil); got.Code != http.StatusNotFound {
		t.Fatalf("unpublished repository = %d %s", got.Code, got.Body)
	}
	if _, err := db.Exec("DROP TRIGGER reject_repository_insert"); err != nil {
		t.Fatal(err)
	}
	next := http.NewServeMux()
	RegisterWithOptions(next, db, testUserID, cli, Options{Root: root, RemoteBaseURL: "lore://127.0.0.1:41337"})
	got := request(t, next, http.MethodPost, endpoint, seed.OwnerID, body)
	if got.Code != http.StatusCreated || decode[repositoryResponse](t, got).ID != repoID ||
		argumentAfter(cli.createArgs, "--id") != nativeID {
		t.Fatalf("retry lost original identity: HTTP %d %s, latest native call %v", got.Code, got.Body, cli.createArgs)
	}
	var actualStorage string
	if err := db.QueryRow("SELECT storage_id FROM repositories WHERE id = ?", repoID).Scan(&actualStorage); err != nil || actualStorage != storageID {
		t.Fatalf("retry changed storage from %s to %s: %v", storageID, actualStorage, err)
	}
}

func TestOfficialRemoteAmbiguousRepositoryCreateRecoversSameNativeData(t *testing.T) {
	f := newNativeMergeTrial(t)
	db := newTestDB(t)
	seed := seedBase(t, db)
	if _, err := db.Exec("UPDATE teams SET default_repository_issues_enabled=FALSE WHERE id=?", seed.TeamNamespaceID); err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	nativeDeletes := 0
	var workspace string
	wrapped := creationIntercept{LoreCLI: cli, intercept: func(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
		cmd := strings.Join(args, " ")
		if strings.Contains(cmd, "repository delete") {
			nativeDeletes++
			return "", errors.New("unexpected native delete")
		}
		out, err := cli.Run(ctx, dir, offline, args...)
		if workspace == "" && err == nil && strings.Contains(cmd, "repository create") {
			workspace = dir
			return out, errors.New("simulated lost successful native response")
		}
		return out, err
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, wrapped, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	endpoint := "/api/v1/projects/" + seed.ProjectID + "/repos"
	body := map[string]string{"slug": "native-merge", "visibility": "private"}
	first := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, body)
	if first.Code != http.StatusInternalServerError || workspace == "" {
		t.Fatalf("failed first HTTP create = %d %s, workspace %q", first.Code, first.Body, workspace)
	}
	var id, native string
	if err := db.QueryRow("SELECT repository_id, lore_id FROM repository_creations").Scan(&id, &native); err != nil {
		t.Fatal(err)
	}
	if got := request(t, mux, http.MethodGet, "/api/v1/repos/"+id, seed.OwnerID, nil); got.Code != http.StatusNotFound {
		t.Fatalf("ambiguous create was visible: %d %s", got.Code, got.Body)
	}
	f.commit(workspace, "kept.txt", "native content")
	before := f.get(workspace, "main", true)
	if _, err := db.Exec("UPDATE teams SET default_repository_issues_enabled=TRUE WHERE id=?", seed.TeamNamespaceID); err != nil {
		t.Fatal(err)
	}
	retry := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, body)
	if retry.Code != http.StatusCreated {
		t.Fatalf("retry create = %d %s", retry.Code, retry.Body)
	}
	created := decode[repositoryResponse](t, retry)
	if created.ID != id || created.IssuesEnabled {
		t.Fatalf("retry returned id=%s and issues_enabled=%t, want id=%s and disabled issues", created.ID, created.IssuesEnabled, id)
	}
	fresh := f.clone("verified-retry", "main")
	after := f.get(fresh, "main", true)
	if nativeDeletes != 0 || after.Latest != before.Latest {
		t.Fatalf("native state changed: before=%s after=%s deletes=%d, original native ID=%s", before.Latest, after.Latest, nativeDeletes, native)
	}
}

func TestLegacyRepositoryIdentityMismatchDoesNotDeleteOrRebind(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertRepositoryWithSlug(t, db, seed, "historical", "public")
	originalID := strings.Repeat("a", 32)
	if _, err := db.Exec("UPDATE repositories SET provisioning_state = 'failed', lore_repository_id = ? WHERE id = ?", originalID, repoID); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	workspace := filepath.Join(root, storageID)
	if err := os.MkdirAll(filepath.Join(workspace, ".lore"), 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(workspace, "unpublished.txt")
	if err := os.WriteFile(sentinel, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	cli := &remoteCLI{createID: strings.Repeat("b", 32)}
	calls := 0
	wrapped := creationIntercept{LoreCLI: cli, intercept: func(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
		calls++
		return cli.Run(ctx, dir, offline, args...)
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, wrapped, Options{Root: root, RemoteBaseURL: "lore://127.0.0.1:41337"})
	repoURL := "/api/v1/repos/" + repoID
	if rec := request(t, mux, http.MethodGet, repoURL, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("legacy row visible: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "historical", "visibility": "private"}); rec.Code != http.StatusConflict {
		t.Fatalf("unsafe retry = %d %s", rec.Code, rec.Body)
	}
	if calls != 0 {
		t.Fatalf("unsafe retry made %d remote operations", calls)
	}
	stored, err := os.ReadFile(sentinel)
	if err != nil || string(stored) != "preserve" {
		t.Fatalf("workspace lost: %q %v", stored, err)
	}
	var state, loreID string
	if err := db.QueryRow("SELECT provisioning_state, lore_repository_id FROM repositories WHERE id = ?", repoID).Scan(&state, &loreID); err != nil ||
		state != "failed" || loreID != originalID {
		t.Fatalf("historical row changed: %q %q %v", state, loreID, err)
	}
}

func TestOfficialInitialCommitRecoversAfterLostLocalResponse(t *testing.T) {
	f := newNativeMergeTrial(t)
	db := newTestDB(t)
	seed := seedBase(t, db)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	var lost, omitCompletion bool
	wrapped := creationIntercept{LoreCLI: cli, intercept: func(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
		out, err := cli.Run(ctx, dir, offline, args...)
		if !lost && err == nil && strings.Contains(strings.Join(args, " "), "commit "+initialRepositoryCommit) {
			lost = true
			return "", errors.New("simulated lost local commit response")
		}
		if omitCompletion && err == nil && strings.Contains(strings.Join(args, " "), "repository dump --max-depth 1") {
			var lines []string
			for _, line := range strings.Split(out, "\n") {
				if !strings.Contains(line, `"complete"`) {
					lines = append(lines, line)
				}
			}
			return strings.Join(lines, "\n"), nil
		}
		return out, err
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, wrapped, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	endpoint := "/api/v1/projects/" + seed.ProjectID + "/repos"
	body := map[string]any{"slug": "bootstrapped", "description": "Existing detail.", "initialize_readme": true, "license": "MIT"}
	first := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, body)
	if first.Code != http.StatusBadGateway || !lost {
		t.Fatalf("first status = %d, body = %s, local response lost = %v", first.Code, first.Body, lost)
	}
	var reserved string
	if err := db.QueryRow("SELECT repository_id FROM repository_creations WHERE slug = 'bootstrapped'").Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if found := request(t, mux, http.MethodGet, "/api/v1/repos/"+reserved, seed.OwnerID, nil); found.Code != http.StatusNotFound {
		t.Fatalf("failed initial creation was visible: %d %s", found.Code, found.Body)
	}
	changed := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, map[string]any{"slug": "bootstrapped"})
	if changed.Code != http.StatusConflict {
		t.Fatalf("retry with changed options = %d %s", changed.Code, changed.Body)
	}
	omitCompletion = true
	incomplete := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, body)
	if incomplete.Code != http.StatusBadGateway {
		t.Fatalf("incomplete native proof was accepted: %d %s", incomplete.Code, incomplete.Body)
	}
	if found := request(t, mux, http.MethodGet, "/api/v1/repos/"+reserved, seed.OwnerID, nil); found.Code != http.StatusNotFound {
		t.Fatalf("unverified repository was visible: %d %s", found.Code, found.Body)
	}
	omitCompletion = false
	retry := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, body)
	if retry.Code != http.StatusCreated || decode[repositoryResponse](t, retry).ID != reserved {
		t.Fatalf("safe retry = %d %s", retry.Code, retry.Body)
	}

	history := request(t, mux, http.MethodGet, "/api/v1/repos/"+reserved+"/history", seed.OwnerID, nil)
	if history.Code != http.StatusOK {
		t.Fatalf("initial history = %d %s", history.Code, history.Body)
	}
	got := decode[historyResponse](t, history)
	if len(got.Entries) != 1 || got.Entries[0].Summary != initialRepositoryCommit {
		t.Fatalf("initial history = %+v", got)
	}
	readme := request(t, mux, http.MethodGet, "/api/v1/repos/"+reserved+"/raw?path=README.md", seed.OwnerID, nil)
	if readme.Code != http.StatusOK || readme.Body.String() != "# bootstrapped\n\nExisting detail.\n" {
		t.Fatalf("initial README = %d %q", readme.Code, readme.Body.String())
	}
}

func TestInvalidRepositoryInitializationDoesNotReserveOrProvision(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, &remoteCLI{}, Options{Root: t.TempDir(), RemoteBaseURL: "lore://127.0.0.1:41337"})
	endpoint := "/api/v1/projects/" + seed.ProjectID + "/repos"
	res := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, map[string]any{"slug": "bad-license", "license": "../not-a-license"})
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid license = %d %s", res.Code, res.Body)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_creations").Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid options reserved %d names: %v", count, err)
	}
}
