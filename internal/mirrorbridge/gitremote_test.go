package mirrorbridge

import (
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type gitHTTPFixture struct {
	server            *httptest.Server
	bare              string
	remote            GitHTTPSRemote
	beforeReceive     atomic.Pointer[func()]
	publicReads       atomic.Bool
	authCalls         atomic.Int32
	refused           atomic.Int32
	hideAdvertisement atomic.Bool
}

func newGitHTTPFixture(t *testing.T) *gitHTTPFixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	parent := t.TempDir()
	f := &gitHTTPFixture{bare: filepath.Join(parent, "mirror.git")}
	if err := os.Mkdir(f.bare, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := InitGitWorkspace(context.Background(), f.bare); err != nil {
		t.Fatal(err)
	}
	localGit(t, f.bare, "config", "http.receivepack", "true")
	execPath := localGit(t, f.bare, "--exec-path")
	backend := filepath.Join(execPath, "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skip("git-http-backend not installed")
	}
	const name = "mirror"
	const pass = "disposable-token"
	delegate := &cgi.Handler{Path: backend, Root: "/", Dir: parent, Env: []string{"GIT_PROJECT_ROOT=" + parent, "GIT_HTTP_EXPORT_ALL=1"}}
	f.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/mirror.git/") {
			http.NotFound(w, r)
			return
		}
		anonymousRead := f.publicReads.Load() && r.Header.Get("Authorization") == "" &&
			(r.URL.Query().Get("service") == "git-upload-pack" || r.URL.Path == "/mirror.git/git-upload-pack")
		if !anonymousRead {
			u, p, ok := r.BasicAuth()
			if !ok || u != name || p != pass {
				f.refused.Add(1)
				w.Header().Set("WWW-Authenticate", `Basic realm="fixture"`)
				http.Error(w, "fixture authentication required", http.StatusUnauthorized)
				return
			}
			f.authCalls.Add(1)
		}
		if strings.HasSuffix(r.URL.Path, "/info/refs") && f.hideAdvertisement.Load() {
			http.Error(w, "verification unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/mirror.git/git-receive-pack" {
			if hook := f.beforeReceive.Swap(nil); hook != nil {
				(*hook)()
			}
		}
		delegate.ServeHTTP(w, r)
	}))
	t.Cleanup(f.server.Close)
	ca := filepath.Join(parent, "tls.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.server.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	f.remote = GitHTTPSRemote{URL: f.server.URL + "/mirror.git", AllowedOrigin: f.server.URL, Branch: "main", Username: name, Password: pass, CAFile: ca}
	return f
}

func localGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(context.Background(), dir, "", maxMetadata, nil, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}
func mirrorGitWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := InitGitWorkspace(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	return dir
}
func remoteTestCandidate(t *testing.T, dir, parent, text string) Result {
	t.Helper()
	source := Snapshot{VCS: "lore", Revision: strings.Repeat("b", 64), Files: []File{{Path: "file.bin", Data: []byte(text)}}}
	got, err := GitCandidate(context.Background(), dir, parent, source)
	if err != nil || !got.Changed {
		t.Fatalf("candidate: %+v %v", got, err)
	}
	return got
}

func TestGitHTTPSRemoteAuthenticatedRoundTripAndOneBranch(t *testing.T) {
	ctx := context.Background()
	f := newGitHTTPFixture(t)
	workspace := mirrorGitWorkspace(t)
	if _, err := f.remote.Read(ctx, workspace); !errors.Is(err, ErrGitBranchMissing) {
		t.Fatalf("missing branch %v", err)
	}
	base := remoteTestCandidate(t, workspace, "", "first\x00\xff")
	if err := f.remote.Publish(ctx, workspace, "", base.Revision); err != nil {
		t.Fatal(err)
	}
	if tip, err := f.remote.Tip(ctx, workspace); err != nil || tip != base.Revision {
		t.Fatalf("tip=%q err=%v", tip, err)
	}
	localGit(t, f.bare, "update-ref", "refs/heads/unrelated", base.Revision)
	localGit(t, f.bare, "update-ref", "refs/tags/unrelated", base.Revision)
	read := mirrorGitWorkspace(t)
	before, err := f.remote.Read(ctx, read)
	if err != nil || before.Revision != base.Revision || string(before.Files[0].Data) != "first\x00\xff" {
		t.Fatalf("read=%+v %v", before, err)
	}
	if got := localGit(t, read, "for-each-ref", "--format=%(refname)"); got != "refs/versionlab/mirror-read" {
		t.Fatalf("unexpected fetched refs: %q", got)
	}
	next := remoteTestCandidate(t, read, base.Revision, "next")
	hooks := filepath.Join(read, "hooks")
	if err := os.MkdirAll(hooks, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(read, "hook-ran")
	if err := os.WriteFile(filepath.Join(hooks, "pre-push"), []byte("#!/bin/sh\nprintf 'unexpected' > '"+marker+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := f.remote.Publish(ctx, read, base.Revision, next.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("the upload ran a local hook: %v", err)
	}
	second := mirrorGitWorkspace(t)
	if snap, err := f.remote.Read(ctx, second); err != nil || snap.Revision != next.Revision {
		t.Fatalf("second fetch: %+v %v", snap, err)
	}
	if count := localGit(t, second, "rev-list", "--count", next.Revision); count != "1" {
		t.Fatalf("history was not shallow: %s", count)
	}
	if tip := localGit(t, f.bare, "rev-parse", "refs/heads/main"); tip != next.Revision {
		t.Fatal("main did not advance")
	}
	if tip := localGit(t, f.bare, "rev-parse", "refs/heads/unrelated"); tip != base.Revision {
		t.Fatal("unrelated branch moved")
	}
	if p := localGit(t, f.bare, "rev-parse", "refs/heads/main^"); p != base.Revision {
		t.Fatal("destination history was rewritten")
	}
	if err := f.remote.Publish(ctx, read, next.Revision, base.Revision); !errors.Is(err, ErrGitRemoteConflict) {
		t.Fatalf("rewind accepted: %v", err)
	}
	bad := f.remote
	bad.Password = "wrong-secret"
	if _, err := bad.Tip(ctx, read); !errors.Is(err, ErrGitHTTPRejected) || strings.Contains(err.Error(), bad.Password) {
		t.Fatalf("failed credential error: %v", err)
	}
	if f.authCalls.Load() == 0 || f.refused.Load() == 0 {
		t.Fatal("fixture didn't exercise authenticated and denied requests")
	}
}

func TestGitHTTPSRemoteRejectsAConcurrentCommitAfterPreflight(t *testing.T) {
	ctx := context.Background()
	f := newGitHTTPFixture(t)
	dir := mirrorGitWorkspace(t)
	base := remoteTestCandidate(t, dir, "", "before")
	if err := f.remote.Publish(ctx, dir, "", base.Revision); err != nil {
		t.Fatal(err)
	}
	ours := remoteTestCandidate(t, dir, base.Revision, "our change")
	theirs := remoteTestCandidate(t, f.bare, base.Revision, "concurrent change")
	raced := make(chan error, 1)
	advance := func() {
		_, err := git(ctx, f.bare, "", 128, nil, "update-ref", "refs/heads/main", theirs.Revision, base.Revision)
		raced <- err
	}
	f.beforeReceive.Store(&advance)
	err := f.remote.Publish(ctx, dir, base.Revision, ours.Revision)
	if !errors.Is(err, ErrGitRemoteConflict) {
		t.Fatalf("race: %v", err)
	}
	select {
	case err := <-raced:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("receive-pack was not reached")
	}
	if current := localGit(t, f.bare, "rev-parse", "refs/heads/main"); current != theirs.Revision {
		t.Fatalf("race lost peer commit: %s", current)
	}
}

func TestGitHTTPSRemoteRejectsRedirectAndUnapprovedOrigin(t *testing.T) {
	var forwarded, initial atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { forwarded.Add(1) }))
	defer other.Close()
	first := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		initial.Add(1)
		http.Redirect(w, r, other.URL+"/moved.git/info/refs", http.StatusTemporaryRedirect)
	}))
	defer first.Close()
	ca := filepath.Join(t.TempDir(), "tls.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: first.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := mirrorGitWorkspace(t)
	remote := GitHTTPSRemote{URL: first.URL + "/config.git", AllowedOrigin: first.URL, Branch: "main", Username: "mirror", Password: "test-secret", CAFile: ca}
	if _, err := remote.Tip(context.Background(), dir); !errors.Is(err, ErrGitRemoteTransfer) {
		t.Fatalf("redirect %v", err)
	}
	if initial.Load() != 1 || forwarded.Load() != 0 {
		t.Fatal("redirect was followed or source was not contacted")
	}
	for _, alternative := range []string{other.URL + "/config.git", first.URL + "/../config.git", first.URL + "/%2e%2e/config.git", first.URL + "/repo.git?x", strings.Replace(first.URL, "https", "http", 1) + "/repo.git"} {
		remote.URL = alternative
		if _, err := remote.Tip(context.Background(), dir); !errors.Is(err, ErrGitRemoteConfig) {
			t.Fatalf("unsafe configured remote accepted: %v", err)
		}
	}
	if initial.Load() != 1 || forwarded.Load() != 0 {
		t.Fatal("invalid origin caused requests")
	}
	remote.URL = first.URL + "/config.git"
	remote.Branch = "*"
	if _, err := remote.Tip(context.Background(), dir); !errors.Is(err, ErrGitRemoteConfig) {
		t.Fatalf("pattern branch accepted: %v", err)
	}
}

func TestGitHTTPSRemoteDoesNotClaimUnverifiedPublication(t *testing.T) {
	ctx := context.Background()
	f := newGitHTTPFixture(t)
	dir := mirrorGitWorkspace(t)
	candidate := remoteTestCandidate(t, dir, "", "initial")
	withhold := func() { f.hideAdvertisement.Store(true) }
	f.beforeReceive.Store(&withhold)
	if err := f.remote.Publish(ctx, dir, "", candidate.Revision); !errors.Is(err, ErrGitPublishUnverified) {
		t.Fatalf("claimed an unverified push: %v", err)
	}
	if actual := localGit(t, f.bare, "rev-parse", "refs/heads/main"); actual != candidate.Revision {
		t.Fatal("fixture did not accept the candidate")
	}
	f.hideAdvertisement.Store(false)
	if actual, err := f.remote.Tip(ctx, dir); err != nil || actual != candidate.Revision {
		t.Fatalf("could not later reconcile: %q %v", actual, err)
	}
}

func TestGitHTTPSRemotePublicPullNeedsNoToken(t *testing.T) {
	ctx := t.Context()
	f := newGitHTTPFixture(t)
	workspace := mirrorGitWorkspace(t)
	candidate := remoteTestCandidate(t, workspace, "", "anonymous source")
	if err := f.remote.Publish(ctx, workspace, "", candidate.Revision); err != nil {
		t.Fatal(err)
	}
	f.publicReads.Store(true)
	authenticated := f.authCalls.Load()
	remote := f.remote
	remote.Username, remote.Password = "", ""
	got, err := remote.Read(ctx, mirrorGitWorkspace(t))
	if err != nil || got.Revision != candidate.Revision || len(got.Files) != 1 || string(got.Files[0].Data) != "anonymous source" {
		t.Fatalf("anonymous pull failed: %v", err)
	}
	if f.authCalls.Load() != authenticated || f.refused.Load() != 0 {
		t.Fatal("public pull sent or required credentials")
	}
}
