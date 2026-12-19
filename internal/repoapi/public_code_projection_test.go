package repoapi

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type publicCodeTestTokens struct {
	owner, repo, native string
	reads               atomic.Int32
	releases            atomic.Int32
}

func (p *publicCodeTestTokens) LoreAccessToken(context.Context, string) (string, error) {
	return "", errors.New("normal user credentials must never warm public Code")
}
func (p *publicCodeTestTokens) LoreBranchReadToken(_ context.Context, owner, repo, native string) (string, func(), error) {
	if owner != p.owner || repo != p.repo || native != p.native {
		return "", nil, errors.New("non-exact lease")
	}
	p.reads.Add(1)
	return "fixture-read-only", func() { p.releases.Add(1) }, nil
}

type publicCodeTestCLI struct {
	*fakeCLI
	runScoped func([]string) (string, error)
}

func (c *publicCodeTestCLI) RunLimitedWithAccessToken(_ context.Context, _ string, token string, _ int, args ...string) (string, error) {
	if token != "fixture-read-only" {
		return "", errors.New("not a scoped credential")
	}
	return c.runScoped(args)
}
func TestPublicCodeScopedVisibilityAndExactIdentity(t *testing.T) {
	db := newTestDB(t)
	seeds := seedBase(t, db)
	repo, storage := insertActiveRepository(t, db, seeds, "public")
	native, branch, revision := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 64)
	if _, err := db.Exec("UPDATE repositories SET lore_repository_id=?,lore_remote_name=? WHERE id=?", native, "owner/public", repo); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, storage, ".lore")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	id, _ := hex.DecodeString(native)
	if err := os.WriteFile(filepath.Join(dir, "id"), id, 0600); err != nil {
		t.Fatal(err)
	}
	tokens := &publicCodeTestTokens{owner: seeds.OwnerID, repo: repo, native: native}
	cli := &publicCodeTestCLI{fakeCLI: &fakeCLI{}}
	listed, live := strings.Repeat("1", 64), revision
	cli.runScoped = func(args []string) (string, error) {
		var rows string
		switch {
		case strings.HasSuffix(strings.Join(args, " "), "repository info"):
			rows = fmt.Sprintf("{\"tagName\":\"repositoryData\",\"data\":{\"id\":%q,\"defaultBranch\":%q}}\n", native, branch)
		case strings.HasSuffix(strings.Join(args, " "), "branch list"):
			rows = fmt.Sprintf("{\"tagName\":\"branchListBegin\",\"data\":{\"location\":\"remote\"}}\n{\"tagName\":\"branchListEntry\",\"data\":{\"location\":\"remote\",\"id\":%q,\"name\":\"main\",\"latest\":%q}}\n{\"tagName\":\"branchListEnd\",\"data\":{\"location\":\"remote\",\"count\":1}}\n", branch, listed)
		case strings.HasSuffix(strings.Join(args, " "), "branch info "+branch):
			rows = fmt.Sprintf("{\"tagName\":\"branchInfo\",\"data\":{\"id\":%q,\"name\":\"main\",\"latestRemote\":%q}}\n", branch, live)
		default:
			return "", fmt.Errorf("unexpected operation %v", args)
		}
		return rows + "{\"tagName\":\"complete\",\"data\":{\"status\":0}}\n", nil
	}
	s := RegisterWithOptions(http.NewServeMux(), db, testUserID, cli, Options{ServiceContext: t.Context(), ManagedPublicCode: true, Root: root, RemoteBaseURL: "lore://localhost", Tokens: tokens})
	fixed := time.Now()
	s.publicCode.now = func() time.Time { return fixed }
	scope, ok, err := s.publicCodeScope(t.Context(), repo, "")
	if err != nil || !ok {
		t.Fatalf("scope: %v %v", ok, err)
	}
	member, ok, err := s.publicCodeScope(t.Context(), repo, seeds.OutsiderID)
	if err != nil || !ok || scope != member {
		t.Fatalf("divergent cache identity: %v %v", ok, err)
	}
	pin, err := s.publicCodeBranch(t.Context(), scope, "default")
	if err != nil || pin.Revision != revision {
		t.Fatalf("unverified branch head: %+v %v", pin, err)
	}
	// Signed-in push observers are authenticated as previously, but do not
	// fork the public Code snapshot or launch another native process.
	req := httptest.NewRequest("GET", "/", nil)
	req.SetPathValue("repo_id", repo)
	req.Header.Set("X-Test-User", seeds.OutsiderID)
	before := tokens.reads.Load()

	type watch struct {
		head  workbenchBranch
		valid bool
	}
	ready := make(chan watch, 16)
	for range cap(ready) {
		go func() {
			h, ok := s.verifyNativeBranchUpdate(t.Context(), req.Clone(t.Context()), seeds.OutsiderID, branchUpdateKey{native, branch})
			ready <- watch{h, ok}
		}()
	}
	for range cap(ready) {
		x := <-ready
		if !x.valid || x.head.Revision != pin.Revision {
			t.Fatalf("unshared watcher: %+v", x)
		}
	}
	if tokens.reads.Load() != before {
		t.Fatalf("16 watches launched %d extra native reads", tokens.reads.Load()-before)
	}

	n := 0
	read := func(ctx context.Context, r publicCodeReader) ([]byte, error) { n++; return []byte("public"), nil }
	if _, err := s.publicCodeBytes(t.Context(), scope, pin, "tree", "", read); err != nil {
		t.Fatal(err)
	}
	if _, err := s.publicCodeBytes(t.Context(), member, pin, "tree", "", read); err != nil || n != 1 {
		t.Fatalf("personal read bypass %d %v", n, err)
	}
	if _, err := s.publicCodeBranch(t.Context(), scope, strings.Repeat("f", 32)); !errors.Is(err, errPublicCodeGone) {
		t.Fatalf("missing branch: %v", err)
	}
	old := pin
	old.Revision = strings.Repeat("d", 64)
	if _, err := s.publicCodeBytes(t.Context(), scope, old, "tree", "", read); !errors.Is(err, errPublicCodeChanged) {
		t.Fatalf("divergent pin: %v", err)
	}
	for _, change := range []struct{ disable, restore string }{
		{"UPDATE repositories SET visibility='private' WHERE id=?", "UPDATE repositories SET visibility='public' WHERE id=?"},
		{"UPDATE repositories SET archived=TRUE WHERE id=?", "UPDATE repositories SET archived=FALSE WHERE id=?"},
		{"UPDATE repositories SET provisioning_state='failed' WHERE id=?", "UPDATE repositories SET provisioning_state='active' WHERE id=?"},
		{"UPDATE repositories SET lore_repository_id='dddddddddddddddddddddddddddddddd' WHERE id=?", "UPDATE repositories SET lore_repository_id='" + native + "' WHERE id=?"},
	} {
		if _, err = db.Exec(change.disable, repo); err != nil {
			t.Fatal(err)
		}
		if data, e := s.publicCodeBytes(t.Context(), scope, pin, "tree", "", read); e == nil || len(data) > 0 {
			t.Fatalf("data after %s: %q %v", change.disable, data, e)
		}
		if _, err = db.Exec(change.restore, repo); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec("UPDATE repositories SET archived=TRUE WHERE id=?", repo); err != nil {
		t.Fatal(err)
	}
	archived, found, err := s.publicCodeScope(t.Context(), repo, "")
	if err != nil || !found || !archived.Archived || archived == scope {
		t.Fatalf("archive was not a distinct public read projection: %+v, %v", archived, err)
	}
	archivedPin, err := s.publicCodeBranch(t.Context(), archived, "default")
	if err != nil || archivedPin.Revision != pin.Revision {
		t.Fatalf("archive read: %+v %v", archivedPin, err)
	}
	if _, err = db.Exec("UPDATE repositories SET archived=FALSE WHERE id=?", repo); err != nil {
		t.Fatal(err)
	}
	if err = s.currentPublicCode(t.Context(), archived); err == nil {
		t.Fatal("archived response survived unarchive")
	}
	if _, err = db.Exec("UPDATE users SET suspended=TRUE WHERE id=?", seeds.OwnerID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.publicCodeBytes(t.Context(), scope, pin, "tree", "", read); err == nil {
		t.Fatal("suspended owner still read via old lease")
	}
	if _, err = db.Exec("UPDATE users SET suspended=FALSE WHERE id=?", seeds.OwnerID); err != nil {
		t.Fatal(err)
	}
	// No FIFO or subscriber was installed. A completed stock inventory and
	// branchInfo in which latestRemote is the zero hash are *positive* proof
	// of an unborn branch. Neither absence nor a failed native command is.
	listed, live = strings.Repeat("0", 64), strings.Repeat("0", 64)
	s.publicCode.invalidate(branchUpdateKey{native, branch})
	empty, err := s.publicCodeBranch(t.Context(), scope, "default")
	if err != nil || empty.ID != branch || empty.Revision != "" {
		t.Fatalf("unborn: %+v %v", empty, err)
	}
	// A stale zero list entry cannot mask a committed exact branch tip.
	live = revision
	s.publicCode.invalidate(branchUpdateKey{native, branch})
	restored, err := s.publicCodeBranch(t.Context(), scope, "default")
	if err != nil || restored.Revision != revision {
		t.Fatalf("new first commit: %+v %v", restored, err)
	}
	if tokens.reads.Load() != tokens.releases.Load() {
		t.Fatal("lease left active")
	}
}
