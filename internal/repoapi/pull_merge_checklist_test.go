package repoapi

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func readChecklist(t *testing.T, mux *http.ServeMux, actor, path string, expected int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Test-User", actor)
	req.Header.Set("X-VersionLab-Merge-Checklist", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != expected || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("checklist GET got %d %s (%v), want %d", w.Code, w.Body, w.Header(), expected)
	}
	return w
}

func checklistStatus(t *testing.T, response *httptest.ResponseRecorder, want map[string]string) pullMergeResponse {
	t.Helper()
	got := decode[pullMergeResponse](t, response)
	if len(got.Checks) != 8 {
		t.Fatalf("incomplete checklist: %+v", got)
	}
	for key, itemStatus := range want {
		found := false
		for _, item := range got.Checks {
			if item.Key == key {
				found = item.Status == itemStatus && item.Detail != ""
			}
		}
		if !found {
			t.Fatalf("check %s did not report %s: %+v", key, itemStatus, got.Checks)
		}
	}
	return got
}

func seedChecklistPull(t *testing.T, db *sql.DB, owner, repoID, base, head, source, target string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_requests
		(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,
		 source_branch_id,target_branch_id,base_revision,head_revision)
		VALUES (?,?,?,'Checklist','','open','feature','main',?,?,?,?,?,?)`,
		id, repoID, owner, nowTimestamp(), nowTimestamp(), source, target, base, head); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMergeChecklistKeepsLocalFactsWhenNativeServiceUnavailable(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "checklist.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	id := seedChecklistPull(t, db, seed.OwnerID, repoID, strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 32), strings.Repeat("d", 32))
	fake := &fakeCLI{run: func(context.Context, string, bool, []string) (string, error) {
		return "", errors.New("private fixture endpoint details")
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, fake, Options{Root: t.TempDir(), RemoteBaseURL: "lores://example.test:41337"})
	path := "/api/v1/repos/" + repoID + "/pulls/" + id + "/merge"
	readChecklist(t, mux, "", path, http.StatusUnauthorized)
	readChecklist(t, mux, seed.OutsiderID, path, http.StatusNotFound)
	legacy := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	if legacy.Code != 503 {
		t.Fatalf("legacy retry status changed: %d %s", legacy.Code, legacy.Body)
	}
	rec := readChecklist(t, mux, seed.OwnerID, path, 200)
	got := checklistStatus(t, rec, map[string]string{"pull_state": checkPassed, "source_revision": checkUnavailable,
		"target_revision": checkUnavailable, "approvals": checkPassed, "change_requests": checkPassed,
		"required_revision_checks": checkPassed, "previous_attempt": checkPassed, "native_conflicts": checkNotChecked})
	if got.State != "blocked" || strings.Contains(rec.Body.String(), "private fixture") {
		t.Fatalf("unsafe unavailable response: %s", rec.Body)
	}
	// Synthetic old/new deployment boundary: only #70 has the additive draft
	// column. This GET works before it exists and honours it after it exists.
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	if !orm.Migrator().HasColumn("pull_requests", "draft") {
		if _, err := db.Exec("ALTER TABLE pull_requests ADD COLUMN draft BOOLEAN NOT NULL DEFAULT FALSE"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("UPDATE pull_requests SET draft=TRUE WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	checklistStatus(t, readChecklist(t, mux, seed.OwnerID, path, 200), map[string]string{"pull_state": checkFailed, "approvals": checkPassed})
}

func TestOfficialLoreMergeChecklistShowsIndependentPinAndReviewFailures(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "native-checklist.db"))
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
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	repoID, storageID := uuid.NewString(), uuid.NewString()
	workspace := filepath.Join(f.root, storageID)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	nativeID, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at,minimum_pull_approvals) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?,1)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(nativeID), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	f.commit(workspace, "base.txt", "base")
	target := f.get(workspace, "main", false)
	f.run(workspace, "branch", "create", "feature", "--scope", "default")
	f.run(workspace, "branch", "switch", "feature")
	f.commit(workspace, "head.txt", "feature")
	source := f.get(workspace, "feature", false)
	id := seedChecklistPull(t, db, seed.OwnerID, repoID, target.Latest, source.Latest, source.ID, target.ID)
	path := "/api/v1/repos/" + repoID + "/pulls/" + id + "/merge"
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES (?,?,?,'read',?)`, uuid.NewString(), repoID, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	readChecklist(t, mux, seed.OutsiderID, path, 403)
	decision := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_request_discussion (id,pull_request_id,author_id,body,kind,verdict,occurred_at,head_revision)
		VALUES (?,?,?,'Change the result','review','request_changes',?,?)`, decision, id, seed.OutsiderID, nowTimestamp(), source.Latest); err != nil {
		t.Fatal(err)
	}
	checklistStatus(t, readChecklist(t, mux, seed.OwnerID, path, 200), map[string]string{"pull_state": checkPassed,
		"target_revision": checkPassed, "source_revision": checkPassed, "approvals": checkFailed,
		"change_requests": checkFailed, "native_conflicts": checkNotChecked})
	if _, err := db.Exec("UPDATE pull_request_discussion SET verdict='approve' WHERE id=?", decision); err != nil {
		t.Fatal(err)
	}
	got := checklistStatus(t, readChecklist(t, mux, seed.OwnerID, path, 200), map[string]string{
		"target_revision": checkPassed, "source_revision": checkPassed, "approvals": checkPassed,
		"change_requests": checkPassed, "required_revision_checks": checkPassed, "previous_attempt": checkPassed, "native_conflicts": checkNotChecked})
	if got.State != "ready" {
		t.Fatalf("independent approval did not clear readiness: %+v", got)
	}
	f.commit(workspace, "second.txt", "new source content")
	f.run(workspace, "branch", "switch", "main")
	f.commit(workspace, "third.txt", "new target content")
	got = checklistStatus(t, readChecklist(t, mux, seed.OwnerID, path, 200), map[string]string{
		"target_revision": checkFailed, "source_revision": checkFailed, "approvals": checkPassed, "native_conflicts": checkNotChecked})
	if got.State != "blocked" {
		t.Fatalf("advanced branches were not blocked: %+v", got)
	}
	newTarget := f.get(workspace, "main", false).Latest
	if _, err := db.Exec("UPDATE pull_requests SET merge_revision=? WHERE id=?", newTarget, id); err != nil {
		t.Fatal(err)
	}
	got = checklistStatus(t, readChecklist(t, mux, seed.OwnerID, path, 200), map[string]string{
		"target_revision": checkFailed, "source_revision": checkFailed, "previous_attempt": checkPending, "native_conflicts": checkNotChecked})
	if got.State != "pending" || got.Revision != newTarget {
		t.Fatalf("recorded recovery attempt was not identified: %+v", got)
	}
	var state string
	if err := db.QueryRow("SELECT state FROM pull_requests WHERE id=?", id).Scan(&state); err != nil || state != "open" {
		t.Fatalf("read-only GET changed the pull state: %q %v", state, err)
	}
}
