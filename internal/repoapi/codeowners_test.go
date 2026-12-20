package repoapi

import (
	"context"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/workqueue"
	"github.com/google/uuid"
)

func TestCodeOwnersLastMatchAndUnsupportedOwners(t *testing.T) {
	paths := []string{"Engine/Native/main.go", "Docs/readme.md", "ROOT.txt"}
	names, err := matchedCodeOwnerUsernames([]byte("* @General\n/Engine/ @engine @backup\n*.md @docs\n"), paths)
	if err != nil || !slices.Equal(names, []string{"backup", "docs", "engine", "general"}) {
		t.Fatalf("names %v, error %v", names, err)
	}
	for _, bad := range []string{"* @team/reviewers\n", "* owner@example.test\n", "* invalid utf\xff", strings.Repeat("a", maxCodeOwnersBytes+1)} {
		if names, err := matchedCodeOwnerUsernames([]byte(bad), paths); err == nil || len(names) != 0 {
			t.Fatalf("unsupported policy produced candidates %v, error %v", names, err)
		}
	}
}

func TestCodeOwnerChangesRequireCompleteNativeComparison(t *testing.T) {
	events := parseLoreEvents("{\"tagName\":\"revisionDiffFile\",\"data\":{\"path\":\"doc-new.txt\",\"fromPath\":\"dir/doc-old.txt\",\"action\":\"move\",\"oldIsFile\":1,\"newIsFile\":1}}\n{\"tagName\":\"revisionDiffFile\",\"data\":{\"path\":\"keep.txt\",\"action\":\"keep\",\"oldIsFile\":1,\"newIsFile\":1}}\n{\"tagName\":\"complete\",\"data\":{\"status\":0}}")
	if paths, err := codeOwnerChangedPaths(events); err != nil || !slices.Equal(paths, []string{"dir/doc-old.txt", "doc-new.txt", "keep.txt"}) {
		t.Fatalf("paths %v, error %v", paths, err)
	}
	if _, err := codeOwnerChangedPaths(events[:len(events)-1]); err == nil {
		t.Fatal("incomplete diff accepted")
	}
}

func TestOfficialRemoteCodeOwnerSuggestionsUsePinnedTarget(t *testing.T) {
	f := newNativeMergeTrial(t)
	db := newPullSettingsDB(t)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	seed := seedBase(t, db)
	mux := http.NewServeMux()
	server := RegisterWithOptions(mux, db, testUserID, cli, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	workqueue.RegisterManaged(mux, db, testUserID, true)
	workqueue.RegisterCodeOwnerSuggestions(mux, db, testUserID, server.CodeOwnerUsernames, nil)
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
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(repoIdentity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'read',?)`,
		uuid.NewString(), repoID, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	docsReviewer := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, 'docs-reviewer', 'docs-reviewer@example.test', '', ?)", docsReviewer, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'read',?)`,
		uuid.NewString(), repoID, docsReviewer, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	f.commit(workspace, "src.txt", "target content")
	withoutRules := f.get(workspace, "main", false)
	f.commit(workspace, "CODEOWNERS", "/src.txt @outsider\n/docs.txt @docs-reviewer\n")
	target := f.get(workspace, "main", false)
	f.run(workspace, "branch", "create", "feature", "--scope", "default")
	f.run(workspace, "branch", "switch", "feature")
	f.commit(workspace, "CODEOWNERS", "/src.txt @owner\n/docs.txt @owner\n")
	f.commit(workspace, "src.txt", "source content")
	f.commit(workspace, "docs.txt", "documentation changes")
	source := f.get(workspace, "feature", false)
	id := seedChecklistPull(t, db, seed.OwnerID, repoID, target.Latest, source.Latest, source.ID, target.ID)
	endpoint := "/api/v1/user/work/pulls/" + id + "/people/code-owner-suggestions"
	q := func(base string) string {
		return endpoint + "?" + url.Values{"base_revision": {base}, "head_revision": {source.Latest}}.Encode()
	}
	type suggestionResponse struct {
		Configured bool
		Users      []struct{ ID, Username string }
	}
	res := request(t, mux, http.MethodGet, q(target.Latest), seed.OwnerID, nil)
	if res.Code != 200 {
		t.Fatalf("native response: %d %s", res.Code, res.Body)
	}
	got := decode[suggestionResponse](t, res)
	if !got.Configured || len(got.Users) != 2 || got.Users[0].ID != docsReviewer ||
		got.Users[0].Username != "docs-reviewer" || got.Users[1].ID != seed.OutsiderID || got.Users[1].Username != "outsider" {
		t.Fatalf("did not use the base policy and eligible reviewer: %+v", got)
	}
	var assignments int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pull_request_people WHERE pull_request_id=?`, id).Scan(&assignments); err != nil || assignments != 0 {
		t.Fatalf("suggestions changed assignments: %d %v", assignments, err)
	}
	if res := request(t, mux, http.MethodGet, q(target.Latest), seed.OutsiderID, nil); res.Code != 403 {
		t.Fatalf("reader looked up reviewers: %d %s", res.Code, res.Body)
	}
	if res := request(t, mux, http.MethodGet, q(withoutRules.Latest), seed.OwnerID, nil); res.Code != 409 {
		t.Fatalf("stale revision was accepted: %d %s", res.Code, res.Body)
	}
	if checkCodeOwnersBrowser(t, mux, seed.OwnerID, id) {
		var audits int
		if err := db.QueryRow(`SELECT COUNT(*) FROM repository_audit_events WHERE repository_id=? AND actor_id=? AND action='request_code_owner_review'`,
			repoID, seed.OwnerID).Scan(&audits); err != nil || audits != 4 {
			t.Fatalf("2 audit entries per viewport, with no duplicate requests: %d %v", audits, err)
		}
	}
	if _, err := db.Exec("UPDATE pull_requests SET base_revision=? WHERE id=?", withoutRules.Latest, id); err != nil {
		t.Fatal(err)
	}
	reviewer := "/api/v1/user/work/pulls/" + id + "/people/reviewer/" + seed.OutsiderID
	if res := request(t, mux, http.MethodPut, reviewer+"?base_revision="+target.Latest, seed.OwnerID, nil); res.Code != http.StatusBadRequest {
		t.Fatalf("partial selection accepted: %d %s", res.Code, res.Body)
	}
	stale := url.Values{"base_revision": {target.Latest}, "head_revision": {source.Latest}}.Encode()
	if res := request(t, mux, http.MethodPut, reviewer+"?"+stale, seed.OwnerID, nil); res.Code != http.StatusConflict {
		t.Fatalf("stale selection accepted: %d %s", res.Code, res.Body)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM pull_request_people WHERE pull_request_id=?", id).Scan(&assignments); err != nil || assignments != 0 {
		t.Fatalf("stale suggestion changed assignments: %d %v", assignments, err)
	}
	current := url.Values{"base_revision": {withoutRules.Latest}, "head_revision": {source.Latest}}.Encode()
	if res := request(t, mux, http.MethodPut, reviewer+"?"+current, seed.OwnerID, nil); res.Code != http.StatusNoContent {
		t.Fatalf("current explicit reviewer rejected: %d %s", res.Code, res.Body)
	}
	res = request(t, mux, http.MethodGet, q(withoutRules.Latest), seed.OwnerID, nil)
	if res.Code != 200 || decode[suggestionResponse](t, res).Configured {
		t.Fatalf("missing root rules not distinguished from unavailable: %d %s", res.Code, res.Body)
	}
}

func TestCodeOwnersSuggestionsRejectStaleOrUnavailableResults(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	pull := seedChecklistPull(t, db, seed.OwnerID, repo, base, head, strings.Repeat("c", 32), strings.Repeat("d", 32))
	path := "/api/v1/user/work/pulls/" + pull + "/people/code-owner-suggestions?" + url.Values{"base_revision": {base}, "head_revision": {head}}.Encode()
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusConflict} {
		mux := http.NewServeMux()
		workqueue.RegisterCodeOwnerSuggestions(mux, db, testUserID, func(_ context.Context, user, id, target, source string) ([]string, bool, error) {
			if user != seed.OwnerID || id != repo || target != base || source != head {
				t.Fatalf("policy verifier received mismatched context: %s %s %s %s", user, id, target, source)
			}
			if status == http.StatusServiceUnavailable {
				return nil, false, errCodeOwnersUnavailable
			}
			if _, err := db.Exec("UPDATE pull_requests SET head_revision=? WHERE id=?", strings.Repeat("e", 64), pull); err != nil {
				t.Fatal(err)
			}
			return []string{"outsider"}, true, nil
		}, nil)
		res := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
		if res.Code != status || strings.Contains(res.Body.String(), "outsider") {
			t.Fatalf("unavailable or stale hints returned: got %d, want %d, %s", res.Code, status, res.Body)
		}
	}
}

func checkCodeOwnersBrowser(t *testing.T, mux *http.ServeMux, actor, pull string) bool {
	t.Helper()
	return runOwnerBrowser(t, mux, actor, "owner", pull, os.Getenv("SOURCELAB_TEST_CODEOWNERS_BROWSER"))
}

func runOwnerBrowser(t *testing.T, mux *http.ServeMux, actor, username, pull, script string, args ...string) bool {
	t.Helper()
	root := os.Getenv("SOURCELAB_TEST_CODEOWNERS_WEB_ROOT")
	if script == "" || root == "" {
		return false
	}
	t.Run("DesktopAndMobileBrowser", func(t *testing.T) {
		shell := http.NewServeMux()
		shell.Handle("GET /_app/", http.FileServer(http.Dir(root)))
		shell.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"user": map[string]string{
				"id": actor, "username": username, "email": "owner@example.test",
			}})
		})
		shell.HandleFunc("GET /api/v1/instance", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]any{"name": "SourceLab", "default_repository_visibility": "private"})
		})
		shell.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
		})
		app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("X-Test-User", actor)
			if _, pattern := mux.Handler(r); pattern != "" {
				mux.ServeHTTP(w, r)
			} else {
				shell.ServeHTTP(w, r)
			}
		}))
		defer app.Close()
		cmd := exec.CommandContext(t.Context(), "node", append([]string{script, app.URL, pull}, args...)...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
	})
	return true
}

func TestMatchedCodeOwnerGroupsKeepIndependentOwnershipCoverage(t *testing.T) {
	rules := []byte("*.go @general\n/engine/ @alice @bob\n/docs/ @carol\n/tools/ @BOB @ALICE @bob\n")
	paths := []string{"engine/core.go", "engine/renderer.go", "docs/start.md", "tools/build", "misc/file.bin"}
	got, err := matchedCodeOwnerGroups(rules, paths)
	want := [][]string{{"alice", "bob"}, {"carol"}}
	if err != nil || len(got) != len(want) || !slices.Equal(got[0], want[0]) || !slices.Equal(got[1], want[1]) {
		t.Fatalf("owner coverage groups: %#v; want %#v: %v", got, want, err)
	}
	union, err := matchedCodeOwnerUsernames(rules, paths)
	if err != nil || !slices.Equal(union, []string{"alice", "bob", "carol"}) {
		t.Fatalf("existing advisory union changed: %#v: %v", union, err)
	}
}

// The prepared-owner display may wait for a read lock, but must not turn
// publication and other merge actions into blocking operations.
func TestPreparedOwnerReadDoesNotChangeMergeLockPolicy(t *testing.T) {
	fake := &fakeCLI{}
	s := &Server{lore: fake}
	for _, row := range []struct {
		name string
		read mergeRemoteReader
		fast bool
	}{{"prepared-owner read", s.readMergeLore, false}, {"merge action", s.mergeLore, true}} {
		if _, err := row.read(t.Context(), t.TempDir(), "fixture-token", false, "--remote", "branch", "info", "branch-id"); err != nil {
			t.Fatal(err)
		}
		got := strings.Fields(fake.calls[len(fake.calls)-1])
		if slices.Contains(got, "--no-block") != row.fast || !slices.Contains(got, "fixture-token") || strings.Join(got[len(got)-4:], " ") != "--remote branch info branch-id" {
			t.Fatalf("%s did not preserve expected native read semantics", row.name)
		}
	}
}
