package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBranchUpdatesScopeWakeAndAdmission(t *testing.T) {
	now := time.Now()
	key := branchUpdateKey{strings.Repeat("a", 32), strings.Repeat("b", 32)}
	wrong := branchUpdateKey{key.native, strings.Repeat("c", 32)}
	updates := newBranchUpdates()
	updates.note(wrong, now)
	sample, release, ok := updates.subscribe(key, "actor", now)
	if !ok {
		t.Fatal("could not subscribe")
	}
	defer release()
	before, wake := sample("")
	if before != "" {
		t.Fatal("another branch woke this subscription")
	}
	updates.note(key, now)
	select {
	case <-wake:
	default:
		t.Fatal("matching wake was lost")
	}
	cursor, _ := sample("")
	if again, _ := sample(cursor); !isUUID(cursor) || again != "" {
		t.Fatalf("cursor/replay = %q / %q", cursor, again)
	}
	for range maxBranchUpdatePerUser - 1 {
		_, release, ok := updates.subscribe(key, "actor", now)
		if !ok {
			t.Fatal("limit rejected an available slot")
		}
		defer release()
	}
	if _, _, ok := updates.subscribe(key, "actor", now); ok {
		t.Fatal("same actor exceeded watcher budget")
	}
	_, other, ok := updates.subscribe(key, "other", now)
	if !ok {
		t.Fatal("saturated actor stalled another actor")
	}
	other()
	updates.note(key, now.Add(-branchUpdateLifetime*2))
	if stale, _ := sample(""); stale != "" {
		t.Fatal("expired hint not discarded")
	}
}

func TestBranchUpdatesAuthenticatesAndVerifiesNativeBranch(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, storage := insertActiveRepository(t, db, seed, "private")
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, storage), 0o700); err != nil {
		t.Fatal(err)
	}
	native, branch, old, newest := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64), strings.Repeat("d", 64)
	if _, err := db.Exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", native, id); err != nil {
		t.Fatal(err)
	}
	visible := true
	calls := 0
	cli := &fakeCLI{run: func(_ context.Context, _ string, offline bool, args []string) (string, error) {
		calls++
		if offline || !strings.Contains(strings.Join(args, " "), "--access-token delegated-"+seed.OwnerID+" --remote") {
			return "", errors.New("wrong native credential or transport")
		}
		switch args[len(args)-1] {
		case "list":
			if !visible {
				return "", nil
			}
			return fmt.Sprintf("{\"tagName\":\"branchListEntry\",\"data\":{\"id\":%q,\"name\":\"main\",\"latest\":%q}}\n", branch, old), nil
		case branch:
			return fmt.Sprintf("{\"tagName\":\"branchInfo\",\"data\":{\"id\":%q,\"name\":\"main\",\"latestRemote\":%q}}\n", branch, newest), nil
		default:
			return "", errors.New("unexpected native operation")
		}
	}}
	mux := http.NewServeMux()
	var note func(context.Context, string, string)
	server := RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root: root, RemoteBaseURL: "lore://127.0.0.1:41337",
		Tokens:               TokenProviderFunc(func(_ context.Context, user string) (string, error) { return "delegated-" + user, nil }),
		SetNativePushHandler: func(fn func(context.Context, string, string)) { note = fn },
	})
	if note == nil {
		t.Fatal("did not register enabled native wake")
	}
	note(t.Context(), native, branch)
	path := "/api/v1/repos/" + id + "/branches/" + branch + "/updates"
	for _, subject := range []struct {
		user   string
		status int
	}{{"", 401}, {seed.OutsiderID, 404}} {
		res := request(t, mux, "GET", path, subject.user, nil)
		if res.Code != subject.status || res.Header().Get("Cache-Control") != "private, no-store" || calls != 0 {
			t.Fatalf("untrusted response = %d %s, native reads=%d", res.Code, res.Body, calls)
		}
	}
	res := request(t, mux, "GET", path, seed.OwnerID, nil)
	var update struct {
		Cursor string
		Branch workbenchBranch
	}
	if res.Code != 200 || res.Header().Get("Cache-Control") != "private, no-store" ||
		json.Unmarshal(res.Body.Bytes(), &update) != nil || !isUUID(update.Cursor) ||
		update.Branch.ID != branch || update.Branch.Revision != newest || calls != 2 {
		t.Fatalf("update = %d %s, native reads=%d", res.Code, res.Body, calls)
	}
	req := httptest.NewRequest("GET", path, nil)
	req.SetPathValue("repo_id", id)
	req.Header.Set("X-Test-User", seed.OwnerID)
	visible = false
	if _, ok := server.verifyNativeBranchUpdate(t.Context(), req, seed.OwnerID, branchUpdateKey{native, branch}); ok || calls != 3 {
		t.Fatalf("exact lookup bypassed the branch visibility list, reads=%d", calls)
	}
	if _, err := db.Exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", strings.Repeat("e", 32), id); err != nil {
		t.Fatal(err)
	}
	if _, ok := server.verifyNativeBranchUpdate(t.Context(), req, seed.OwnerID, branchUpdateKey{native, branch}); ok || calls != 3 {
		t.Fatalf("old native identity reached reads after repo remap, reads=%d", calls)
	}
}
