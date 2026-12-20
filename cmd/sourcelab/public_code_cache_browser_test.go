package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Use an actual SourceLab server, managed stock Lore, independent native
// writers and real browsers. Trace only completed server-side read commands
// (never arguments, environment, paths, secrets or stock Lore output).
func TestOfficialLoreSharedPublicCodeCache(t *testing.T) {
	cli, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	web, script := os.Getenv("SOURCELAB_TEST_CODE_LIVE_WEB"), os.Getenv("SOURCELAB_TEST_PUBLIC_CODE_BROWSER")
	if runtime.GOOS != "linux" || cli == "" || daemon == "" || web == "" || script == "" {
		t.Skip("requires managed Linux, stock Lore, compiled web assets and public Code Chromium fixture")
	}
	requirePinnedLoreTools(t, cli, daemon)
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	tool, trace := publicCodeTraceCLI(t, cli)
	t.Cleanup(func() {
		if t.Failed() {
			lines := strings.Split(strings.TrimSpace(trace()), "\n")
			t.Logf("Last 40 server CLI read records (verbs and validated pins only):\n%s", strings.Join(lines[max(0, len(lines)-40):], "\n"))
		}
	})
	d := startMirrorInstanceWithAuthAndWeb(t, tool, daemon, false, web)
	t.Cleanup(d.stop)
	repo := d.create(t, "public-code-cache")
	base := "/api/v1/repos/" + repo.ID
	setVisibility := func(repoAPI, v string) {
		t.Helper()
		if status, body := d.owner.request(t, http.MethodPatch, repoAPI, map[string]string{"visibility": v}); status != 200 {
			t.Fatalf("set visibility %q: HTTP %d (%s)", v, status, body)
		}
	}
	old := d.seed(t, repo, "README.md", []byte("# Initial version\n"))
	setVisibility(base, "public")

	// Prepare a separate stock CLI checkout. The only authenticated SourceLab
	// requests so far have been administration/token/seed, never Code reads.
	root := t.TempDir()
	dir, home, native := filepath.Join(root, "checkout"), filepath.Join(root, "identity"), d.loreURL+"/"+repo.Native
	mirrorLogin(t, cli, root, home, d.ca, d.webURL, native, d.owner.createManagedToken(t, "public-code-fixture-writer"))
	mirrorCLI(t, cli, root, home, d.ca, "clone", native, dir)
	branch := mirrorField(t, mirrorCLI(t, cli, dir, home, d.ca, "--remote", "branch", "info", "main"), "branchInfo", "id")
	if len(branch) != 32 {
		t.Fatal("fixture not bound to a native branch ID")
	}
	push := func(branch, path, body, message string) string {
		t.Helper()
		mirrorWrite(t, filepath.Join(dir, path), []byte(body))
		mirrorCLI(t, cli, dir, home, d.ca, "stage", path)
		mirrorCLI(t, cli, dir, home, d.ca, "commit", message)
		mirrorCLI(t, cli, dir, home, d.ca, "push")
		return mirrorField(t, mirrorCLI(t, cli, dir, home, d.ca, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	}
	next := push(branch, "after-b.txt", "Authoritative native revision B\n", "Mirror git snapshot\n\nSourceLab-Mirror-Source: git:1111111111111111111111111111111111111111")
	if next == old || len(next) != 64 {
		t.Fatalf("stock Lore did not confirm a new revision: %q", next)
	}
	waitPublicCode(t, 12*time.Second, "pinned root read before the first Code request", func() bool {
		return strings.Contains(trace(), "ok repository-dump "+next+"\n")
	})
	t.Log("stock push B warmed an exact, pinned root before any browser or API Code read")

	// Stock Lore uses the same default branch identifier in independent
	// repositories. Push an additional branch to exercise a truly foreign ID.
	mirrorCLI(t, cli, dir, home, d.ca, "branch", "create", "fixture-source-only", "--scope", "default")
	mirrorCLI(t, cli, dir, home, d.ca, "branch", "switch", "fixture-source-only")
	foreign := mirrorField(t, mirrorCLI(t, cli, dir, home, d.ca, "branch", "info"), "branchInfo", "id")
	if len(foreign) != 32 || foreign == branch {
		t.Fatal("fixture failed to create a distinct native branch")
	}
	sourceHead := push(foreign, "source-only.txt", "Should stay in the source repository\n", "Foreign public Code branch fixture")
	mirrorCLI(t, cli, dir, home, d.ca, "branch", "switch", branch)

	// This PR compares a branch pushed from a separate official CLI. The first
	// reader must not depend on an owner having opened Changes beforehand.
	var pull struct{ ID string }
	drillJSON(t, d.owner, http.MethodPost, base+"/pulls", map[string]string{
		"title": "Browse a public pull", "description": "Read **published details**.", "source": foreign, "target": branch,
	}, &pull, http.StatusCreated)
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/user/work/pulls/"+pull.ID+"/discussion", map[string]string{
		"kind": "comment", "verdict": "comment", "body": "Read **published discussion**.",
	}, nil, http.StatusCreated)

	runBrowser := func(mode string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 55*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "node", script, d.webURL, repo.Native, repo.ID, branch, next, foreign, mode, pull.ID, sourceHead)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("real public Code and Branches navigation (%s) failed: %v\n%s", mode, err, out)
		} else {
			t.Log(string(out))
		}
	}
	runBrowser("cold-commit")
	// Reproduce a cold, externally pushed mirror snapshot without first opening
	// Changes as an owner or warming it through a PR comparison.
	guestCommit := newSessionClient(t, d.webURL)
	getCommit := func(c *sessionClient, rev string) []byte {
		t.Helper()
		status, body := c.request(t, http.MethodGet, base+"/commit-details?revision="+rev, nil)
		if status != 200 || !strings.Contains(string(body), "Authoritative native revision B") || !strings.Contains(string(body), old) {
			t.Fatalf("expected pinned mirror commit and added line: HTTP %d: %s", status, body)
		}
		return body
	}
	guestDetail := getCommit(guestCommit, next)
	if string(getCommit(d.owner, next)) != string(guestDetail) {
		t.Fatal("owner and guest got different public commit changes")
	}
	runBrowser("public-pull")
	// Seed the published and pending reviews only after verifying the cold diff.
	// An anonymous browser must read the first two without a way to see the third.
	var thread struct{ ID string }
	threadRoot := "/api/v1/user/work/pulls/" + pull.ID + "/review-threads"
	input := map[string]any{
		"base_revision": next, "head_revision": sourceHead,
		"anchor": map[string]any{"path": "source-only.txt", "side": "head", "start_line": 1, "end_line": 1},
		"body":   "A **published inline review**.",
	}
	drillJSON(t, d.owner, http.MethodPost, threadRoot, input, &thread, http.StatusCreated)
	drillJSON(t, d.owner, http.MethodPost, threadRoot+"/"+thread.ID+"/replies", map[string]string{"body": "A **published reply**."}, nil, http.StatusCreated)
	input["body"] = "Never publish this pending comment."
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/user/work/pulls/"+pull.ID+"/review-drafts", input, nil, http.StatusCreated)
	runBrowser("public")

	guest := newSessionClient(t, d.webURL)
	outsider := newSessionClient(t, d.webURL)
	outsider.register(t, "publicreader", "publicreader@example.test", "disposable-member-password")
	expect := func(c *sessionClient, path string, wanted int, markers ...string) []byte {
		t.Helper()
		status, body := c.request(t, http.MethodGet, path, nil)
		if status != wanted {
			t.Fatalf("GET %s: %d (%s), want %d", path, status, body, wanted)
		}
		for _, marker := range markers {
			if !strings.Contains(string(body), marker) {
				t.Fatalf("GET %s missing %q from %s", path, marker, body)
			}
		}
		return body
	}
	assertPermissions := func(c *sessionClient, write bool) {
		t.Helper()
		body := expect(c, base+"/permissions", 200)
		var p struct {
			View  bool `json:"can_view"`
			Write bool `json:"can_write"`
			Admin bool `json:"can_admin"`
		}
		if err := json.Unmarshal(body, &p); err != nil || !p.View || p.Write != write || p.Admin != write {
			t.Fatalf("repository metadata crossed roles: %s (%v)", body, err)
		}
	}
	assertPermissions(guest, false)
	assertPermissions(outsider, false)
	assertPermissions(d.owner, true)

	code := "?code_branch=default"
	tip := base + "/tree" + code
	// Start a 24-reader burst after no request launches native commands for
	// that burst. A per-viewer implementation causes 24 pinned tree reads.
	countRootReads := func() int { return strings.Count(trace(), "ok repository-dump "+next+"\n") }
	before, traceBefore := countRootReads(), len(trace())
	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		c := []*sessionClient{guest, outsider, d.owner}[i%3]
		wg.Go(func() {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, d.webURL+tip, nil)
			if err != nil {
				t.Error(err)
				return
			}
			res, err := c.http.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != 200 || !strings.Contains(string(body), "after-b.txt") || !strings.Contains(string(body), next) {
				t.Errorf("shared browser/API burst returned %d (%s), err=%v", res.StatusCode, body, err)
			}
		})
	}
	wg.Wait()
	eventTrace := trace()[traceBefore:]
	headReads := strings.Count(eventTrace, "ok branch-info ") + strings.Count(eventTrace, "failed branch-info ")
	if got := countRootReads() - before; got > 1 || headReads > 2 {
		t.Fatalf("24 readers triggered %d native tree reads and %d branch-info calls (trace %q)", got, headReads, eventTrace)
	} else {
		t.Logf("24 mixed-role Code readers triggered %d pinned native tree reads and %d branch-info calls", got, headReads)
	}

	expect(guest, base+"/history"+code+"&limit=5&revision="+next, 200, next, "Mirror git snapshot")
	expect(guest, base+"/readme"+code+"&revision="+next, 200, "Initial version")
	expect(guest, base+"/file"+code+"&path=after-b.txt&revision="+next, 200, "Authoritative native revision B")
	expect(guest, base+"/raw"+code+"&path=after-b.txt&revision="+next, 200, "Authoritative native revision B")
	expect(guest, tip+"&revision="+old, 409)
	// Explicit immutable reads without opt-in retain their existing pin.
	oldTree := expect(d.owner, base+"/tree?revision="+old, 200, old, "README.md")
	if strings.Contains(string(oldTree), "after-b.txt") {
		t.Fatal("explicit old revision silently followed the current branch")
	}

	other := d.create(t, "another-public-code-cache")
	otherAPI := "/api/v1/repos/" + other.ID
	setVisibility(otherAPI, "public")
	otherRevision := d.seed(t, other, "README.md", []byte("# Another repository\n"))
	// Establish a healthy, separately scoped repository before checking the
	// foreign branch. Its own seed push can overlap the first catalog read,
	// which correctly refuses to complete stale in-flight requests.
	waitPublicCode(t, 10*time.Second, "independent repository's own branch", func() bool {
		status, body := guest.request(t, http.MethodGet, otherAPI+"/tree"+code, nil)
		if status == 200 {
			if !strings.Contains(string(body), otherRevision) || strings.Contains(string(body), "after-b.txt") {
				t.Fatalf("independent repository received the wrong public tree: %s", body)
			}
			return true
		}
		if (status != 409 && status != 503) || strings.Contains(string(body), next) || strings.Contains(string(body), "after-b.txt") {
			t.Fatalf("unexpected warming response from independent repository: %d %s", status, body)
		}
		return false
	})
	var otherCatalog struct {
		DefaultID string `json:"default_id"`
	}
	if err := json.Unmarshal(expect(guest, otherAPI+"/branch-catalog"+code, 200), &otherCatalog); err != nil || otherCatalog.DefaultID == "" {
		t.Fatalf("missing other repository's verified branch identity: %v", err)
	}
	if otherCatalog.DefaultID == branch {
		body := expect(guest, otherAPI+"/tree?code_branch="+branch, 200, otherRevision, "README.md")
		if strings.Contains(string(body), next) || strings.Contains(string(body), "after-b.txt") {
			t.Fatalf("identical native branch IDs shared data across repositories: %s", body)
		}
	}
	expect(guest, otherAPI+"/tree?code_branch="+foreign, 404)
	expect(guest, otherAPI+"/commit-details?revision="+next, 404)
	expect(guest, otherAPI+"/commit-details?revision="+sourceHead+"&branch="+foreign, 404)
	expect(guest, base+"/commit-details?revision="+next+"&parent=2", 422)
	// Old bookmarks can name a branch that's no longer in the public catalog.
	// The initial commit is still present in the owner's native repository.
	obsolete := base + "/commit-details?revision=" + old + "&branch=" + strings.Repeat("f", 32)
	expect(guest, obsolete, 404)
	expect(d.owner, obsolete, 200, old, "README.md")
	scopedPull := func(repository string) string {
		return "/api/v1/public/repositories/" + repository + "/pulls/" + pull.ID
	}
	publicPullReads := []string{"", "/discussion", "/compare", "/review-threads", "/review-threads/" + thread.ID + "/replies"}
	for _, suffix := range publicPullReads {
		expect(guest, scopedPull(other.ID)+suffix, 404)
	}
	if status, body := d.owner.request(t, http.MethodPatch, otherAPI, map[string]bool{"archived": true}); status != 200 {
		t.Fatalf("archive separate public fixture: HTTP %d (%s)", status, body)
	}
	expect(guest, otherAPI+"/branch-catalog"+code, 200, otherCatalog.DefaultID)
	// A late native push notification can fence the first read in the new
	// archive scope. Retry only that expected 409, never missing or foreign data.
	waitPublicCode(t, 10*time.Second, "archive's exact public root", func() bool {
		status, body := guest.request(t, http.MethodGet, otherAPI+"/tree"+code, nil)
		if strings.Contains(string(body), next) || strings.Contains(string(body), "after-b.txt") {
			t.Fatalf("archived repository received another repository's tree: %s", body)
		}
		if status == http.StatusConflict {
			var conflict struct{ Error string }
			if json.Unmarshal(body, &conflict) == nil && conflict.Error == "the public branch changed while loading; refresh the repository" {
				t.Log("archived root read was fenced by in-flight invalidation; retrying")
				return false
			}
		}
		var tree struct {
			VerifiedRevision string `json:"verified_revision"`
		}
		if status != http.StatusOK || json.Unmarshal(body, &tree) != nil || tree.VerifiedRevision != otherRevision || !strings.Contains(string(body), "README.md") {
			t.Fatalf("wrong archived public root: HTTP %d: %s", status, body)
		}
		return true
	})

	// Break only this disposable helper's FIFO. No restart or write to database
	// clocks is allowed: the public reader must recover by its ordinary TTL.
	fifo := isolatedNativePushFIFO(t, d.root)
	if err := os.Chmod(fifo, 0400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(fifo, 0600) })
	last := push(branch, "after-c.txt", "Bytes after notification loss\n", "Public Code fixture lost-hook C")
	if last == next || len(last) != 64 {
		t.Fatal("native write did not finish while the hook was unavailable")
	}
	if strings.Contains(trace(), "ok repository-dump "+last+"\n") {
		t.Fatal("lost-hook fixture was prewarmed; did not exercise TTL recovery")
	}
	waitPublicCode(t, 10*time.Second, "authoritative root after hook loss", func() bool {
		if status, body := guest.request(t, http.MethodGet, tip, nil); status == 200 {
			return strings.Contains(string(body), last) && strings.Contains(string(body), "after-c.txt")
		}
		return false
	})
	t.Log("anonymous guest reached revision C by normal expiration after losing the native hint")

	// A just-warmed entry must not survive an audience change, including signed
	// in but unrelated members. The owner retains the normal private route.
	setVisibility(base, "private")
	expect(guest, base+"/commit-details?revision="+next, 404)
	expect(outsider, base+"/commit-details?revision="+next, 404)
	for _, suffix := range publicPullReads {
		expect(guest, scopedPull(repo.ID)+suffix, 404)
	}
	for _, c := range []*sessionClient{guest, outsider} {
		for _, path := range []string{tip, base + "/branch-catalog" + code, base + "/file" + code + "&path=after-c.txt&revision=" + last, base + "/raw?path=after-c.txt&revision=" + last, base + "/permissions"} {
			got := expect(c, path, 404)
			if strings.Contains(string(got), last) || strings.Contains(string(got), "after-c.txt") || strings.Contains(string(got), "Bytes after notification loss") {
				t.Fatalf("warm private cache leaked data or its revision through %s", path)
			}
		}
	}
	expect(d.owner, base+"/permissions", 200, `"can_admin":true`)
	runBrowser("private")
}

func waitPublicCode(t *testing.T, duration time.Duration, description string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(duration)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func publicCodeTraceCLI(t *testing.T, cli string) (string, func() string) {
	t.Helper()
	dir := t.TempDir()
	trace, wrapper := filepath.Join(dir, "read-trace"), filepath.Join(dir, "lore")
	shellQuote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	program := fmt.Sprintf(`#!/bin/sh
prev=
kind=
pin=-
for arg do
  case "$prev $arg" in
    "repository info"|"repository dump"|"branch list"|"branch info") kind="${prev}-${arg}";;
  esac
  if [ "$prev" = '--revision' ]; then
    revision="${arg##*@}"
    if [ "${#revision}" -eq 64 ]; then
      case "$revision" in *[!0-9a-f]*) :;; *) pin="$revision";; esac
    fi
  fi
  prev="$arg"
done
%s "$@"
result="$?"
if [ -n "$kind" ]; then
  state=failed
  if [ "$result" -eq 0 ]; then state=ok; fi
  printf '%%s %%s %%s\n' "$state" "$kind" "$pin" >> %s
fi
exit "$result"
`, shellQuote(cli), shellQuote(trace))
	if err := os.WriteFile(wrapper, []byte(program), 0700); err != nil {
		t.Fatal(err)
	}
	return wrapper, func() string {
		t.Helper()
		raw, err := os.ReadFile(trace)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(raw)
	}
}
