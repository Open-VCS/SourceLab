package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
)

const nativeCommandHookFixturePath = "/fixture-command-hook"
const nativeCommandHookRefusal = "Fixture hook refused notification"

type nativeCommandHookEvent struct {
	Point, Phase, Repository, Branch, User, Name, ServiceAccount, Revision, Number, Literal string
}

type nativeCommandHookObservation struct {
	event  nativeCommandHookEvent
	status int
}

// Invoked only by the official daemon in TestOfficialLoreCommandHooks. The
// same test binary keeps the fixture free of an interpreter dependency.
func TestNativeCommandHookFixtureProcess(t *testing.T) {
	at := -1
	for i, arg := range os.Args {
		if arg == "--" {
			at = i
			break
		}
	}
	if at == -1 || len(os.Args) <= at+1 || os.Args[at+1] != "stock-lore-command-hook-fixture" {
		t.Skip("disposable hook subprocess entry")
	}
	var stdin [1]byte
	if n, err := os.Stdin.Read(stdin[:]); n != 0 || err != io.EOF {
		t.Fatal("stock hook stdin was not empty")
	}
	args := os.Args[at+2:]
	keys := []string{"endpoint", "phase", "point", "repository", "branch", "user", "name", "service", "revision", "number", "literal"}
	if len(args) != len(keys) {
		t.Fatal("command hook argument count changed")
	}
	values := make(map[string]string, len(keys))
	for i, arg := range args {
		key, value, ok := strings.Cut(arg, "=")
		if !ok || key != keys[i] {
			t.Fatal("command hook split or reordered a fixture argument")
		}
		values[key] = value
	}
	endpoint, err := url.Parse(values["endpoint"])
	if err != nil || endpoint.Scheme != "http" || endpoint.Hostname() != "127.0.0.1" || endpoint.Port() == "" ||
		endpoint.Path != nativeCommandHookFixturePath || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		t.Fatal("command hook fixture accepts only its owned loopback sink")
	}
	event := nativeCommandHookEvent{
		Point: values["point"], Phase: values["phase"], Repository: values["repository"], Branch: values["branch"],
		User: values["user"], Name: values["name"], ServiceAccount: values["service"], Revision: values["revision"],
		Number: values["number"], Literal: values["literal"],
	}
	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{
		Transport: &http.Transport{}, Timeout: 1500 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Post(endpoint.String(), "application/json", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal("loopback fixture notification failed")
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		// Pre forwards stdout to the client; post discards it. Do not
		// include branch names, identities, credentials, or other input.
		fmt.Fprintln(os.Stdout, nativeCommandHookRefusal)
		os.Exit(1)
	}
}

// The managed supervisor intentionally rejects operator overlay files. This
// test-only shim appends our hook table to its private generated fixture
// config, then execs the unchanged stock daemon with all original arguments.
func nativeCommandHookDaemon(t *testing.T, daemon, endpoint string) string {
	t.Helper()
	dir := t.TempDir()
	real, err := filepath.Abs(daemon)
	if err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, filepath.Join(dir, "stock-daemon"), []byte(real+"\n"))
	var config strings.Builder
	config.WriteString("\n[hooks.command]\nenabled = true\nmax_concurrent = 4\n")
	for _, phase := range []string{"pre", "post"} {
		points := `["BranchPush"]`
		if phase == "post" {
			points = `["BranchPush", "BranchCreate", "BranchDelete"]`
		}
		fmt.Fprintf(&config, "\n[[hooks.command.run]]\nhook_points = %s\nhandler = %q\nprogram = %q\ntimeout_ms = 4000\n",
			points, phase, self)
		args := []string{
			"-test.run=^TestNativeCommandHookFixtureProcess$", "--", "stock-lore-command-hook-fixture", "endpoint=" + endpoint,
			"phase=" + phase, "point={hook_point}", "repository={repository}", "branch={branch}", "user={user}",
			"name={metadata:branch_name}", "service={metadata:is_service_account}", "revision={revision}",
			"number={revision_number}", "literal={{fixture}}",
		}
		for i := range args {
			args[i] = strconv.Quote(args[i])
		}
		fmt.Fprintf(&config, "args = [%s]\n", strings.Join(args, ", "))
	}
	mirrorWrite(t, filepath.Join(dir, "command-hook-overlay.toml"), []byte(config.String()))
	shim := filepath.Join(dir, "fixture-loreserver")
	if err := os.WriteFile(shim, []byte(`#!/bin/sh
set -eu
root=${0%/*}
IFS= read -r stock < "$root/stock-daemon"
if [ "$#" -eq 1 ] && [ "$1" = "--version" ]; then
    exec "$stock" "$@"
fi
[ "$#" -eq 4 ] && [ "$1" = "--config" ] && [ "$3" = "--env" ] && [ "$4" = "sourcelab" ]
data=$(pwd -P)
dir=$(cd "$2" && pwd -P)
case "$dir" in "$data"/config/run-*) ;; *) exit 64 ;; esac
config="$dir/$4.toml"
[ -f "$config" ]
# Stock permits only one post handler per hook point. For this contract
# fixture replace the final, fixed production table with the instrumented
# pre/post entries. A separate test exercises the unmodified generated hook.
sed '/^\[hooks.command\]$/,$d' "$config" > "$dir/fixture-base.tmp"
cat "$dir/fixture-base.tmp" "$root/command-hook-overlay.toml" > "$config"
exec "$stock" "$@"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	return shim
}

func TestOfficialLoreCommandHooks(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official stock Lore binaries not supplied")
	}
	if runtime.GOOS == "windows" {
		t.Skip("this disposable supervisor fixture requires a Unix exec shim")
	}
	requirePinnedLoreTools(t, binary, server)
	for _, name := range []string{"LORE_TOKEN", "LORE_ACCESS_TOKEN", "LORE_IDENTITY_TOKEN", "LORE_TLS_INSECURE", "LORE_INSECURE", "SOURCELAB_LORE_TLS_INSECURE"} {
		t.Setenv(name, "")
	}

	const feature = "feature/native-hook-fixture"
	var refusePre, refusePost atomic.Bool
	var mu sync.Mutex
	var events []nativeCommandHookObservation
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var event nativeCommandHookEvent
		if r.Method != http.MethodPost || r.URL.Path != nativeCommandHookFixturePath ||
			json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&event) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		status := http.StatusNoContent
		if event.Name == feature && event.Point == "BranchPush" {
			if event.Phase == "pre" && refusePre.Load() {
				status = http.StatusConflict
			}
			if event.Phase == "post" && refusePost.Load() {
				status = http.StatusServiceUnavailable
			}
		}
		mu.Lock()
		if len(events) >= 48 {
			mu.Unlock()
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		events = append(events, nativeCommandHookObservation{event, status})
		mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(receiver.Close)
	shim := nativeCommandHookDaemon(t, server, receiver.URL+nativeCommandHookFixturePath)
	d := startMirrorInstance(t, binary, shim)
	repo := d.create(t, "stock-command-hooks")
	_ = d.seed(t, repo, "seed.txt", []byte("initial stock hook fixture\n"))

	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var repositoryID, actor string
	err = db.QueryRowContext(t.Context(), "SELECT lore_repository_id, owner_id FROM repositories WHERE id=?", repo.ID).Scan(&repositoryID, &actor)
	if err != nil {
		t.Fatal(err)
	}
	remote := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "lore")
	mirrorLogin(t, binary, t.TempDir(), home, d.ca, d.authURL, remote, d.owner.createManagedToken(t, "stock-hook-writer"))
	// Keep the CLI's raw response available for exact structured assertions,
	// but never print it on failure. Only process status/operation is reported.
	runNative := func(workspace, credentialHome string, args ...string) (string, error) {
		t.Helper()
		native := e2eLoreCommand(binary, workspace, credentialHome, d.ca,
			append([]string{"--json", "--non-interactive"}, args...)...)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, native.Path, native.Args[1:]...)
		cmd.Dir, cmd.Env = native.Dir, native.Env
		raw, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("stock native %s did not resolve within its budget: %v", args[0], ctx.Err())
		}
		return string(raw), err
	}
	requireNative := func(workspace, credentialHome string, args ...string) string {
		t.Helper()
		out, err := runNative(workspace, credentialHome, args...)
		if err != nil {
			t.Fatalf("stock native %s failed: %v", args[0], err)
		}
		return out
	}
	dir := filepath.Join(t.TempDir(), "writer-native")
	requireNative(t.TempDir(), home, "clone", remote, dir)
	requireNative(dir, home, "branch", "create", feature)
	branch := mirrorField(t, requireNative(dir, home, "branch", "info", feature), "branchInfo", "id")
	commitLocal := func(workspace, credentialHome, contents string) {
		t.Helper()
		mirrorWrite(t, filepath.Join(workspace, "native.txt"), []byte(contents))
		requireNative(workspace, credentialHome, "stage", "native.txt")
		requireNative(workspace, credentialHome, "commit", "Advance the ordinary stock native hook fixture")
	}
	head := func(workspace, credentialHome string) string {
		t.Helper()
		return mirrorField(t, requireNative(workspace, credentialHome, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	}
	cursor := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(events)
	}
	find := func(start int, point, phase string) (nativeCommandHookObservation, bool) {
		mu.Lock()
		defer mu.Unlock()
		for _, event := range events[start:] {
			if event.event.Branch == branch && event.event.Point == point && event.event.Phase == phase {
				return event, true
			}
		}
		return nativeCommandHookObservation{}, false
	}
	await := func(start int, point, phase string, status int) nativeCommandHookEvent {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for time.Now().Before(until) {
			if event, ok := find(start, point, phase); ok {
				got := event.event
				if event.status != status || got.Repository != repositoryID || got.User != actor ||
					got.Name != feature || got.ServiceAccount != "false" || got.Literal != "{fixture}" {
					t.Fatalf("bad stock hook context/status: %+v; expected HTTP %d with exact fixture metadata", event, status)
				}
				return got
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("no stock hook delivered %s %s for the exact branch", phase, point)
		return nativeCommandHookEvent{}
	}
	noPost := func(start int) {
		t.Helper()
		until := time.Now().Add(600 * time.Millisecond)
		for time.Now().Before(until) {
			if got, ok := find(start, "BranchPush", "post"); ok {
				t.Fatalf("denied push produced a success-phase notification: %+v", got)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	commitLocal(dir, home, "first authenticated push\n")
	start := cursor()
	requireNative(dir, home, "push")
	pin := head(dir, home)
	pre := await(start, "BranchPush", "pre", http.StatusNoContent)
	published := await(start, "BranchPush", "post", http.StatusNoContent)
	created := await(start, "BranchCreate", "post", http.StatusNoContent)
	number, err := strconv.ParseUint(published.Number, 10, 64)
	if err != nil || number == 0 || pre.Revision != pin || published.Revision != pin || pre.Number != "" ||
		created.Revision != "" || created.Number != "" {
		t.Fatalf("stock hook emitted incorrect requested pin or phase-specific committed ordinal: pre=%+v post=%+v create=%+v", pre, published, created)
	}

	reader := newSessionClient(t, d.webURL)
	readerID := reader.register(t, "hookreader", "hookreader@fixture.test", "disposable-hook-reader-password")
	drillJSON(t, d.owner, "POST", "/api/v1/repos/"+repo.ID+"/collaborators", map[string]string{"user_id": readerID, "role": "read"}, nil, http.StatusCreated)
	// A Lore checkout remembers its own native identity. Changing HOME on
	// the writer checkout cannot select the reader's stored credential.
	readHome := filepath.Join(t.TempDir(), "read-lore")
	mirrorLogin(t, binary, t.TempDir(), readHome, d.ca, d.authURL, remote, reader.createManagedToken(t, "stock-hook-reader"))
	readDir := filepath.Join(t.TempDir(), "reader-native")
	requireNative(t.TempDir(), readHome, "clone", "--branch", feature, remote, readDir)
	readBranch := mirrorField(t, requireNative(readDir, readHome, "branch", "info"), "branchInfo", "id")
	if readBranch != branch || head(readDir, readHome) != pin {
		t.Fatal("authenticated read-only fixture cannot read the exact pinned branch")
	}
	commitLocal(readDir, readHome, "reader's unpushed local work\n")
	start = cursor()
	raw, err := runNative(readDir, readHome, "push")
	denial := strings.ToLower(raw)
	permissionDenied := strings.Contains(denial, "not authorized") || strings.Contains(denial, "permission denied") ||
		strings.Contains(denial, "permissiondenied") || strings.Contains(denial, "permission_denied")
	if err == nil || !permissionDenied {
		t.Fatal("reader push did not fail for repository permissions")
	}
	if head(dir, home) != pin {
		t.Fatal("reader rejection changed the stock branch")
	}
	noPost(start)

	// A normal owner push must still commit if the loopback receiver rejects
	// its post notification. This is a best-effort signal, not an outbox.
	commitLocal(dir, home, "owner work despite a failed notification\n")
	refusePost.Store(true)
	start = cursor()
	out, err := runNative(dir, home, "push")
	if err != nil || strings.Contains(out, nativeCommandHookRefusal) {
		t.Fatal("post notification failure changed the authenticated push result")
	}
	updated := head(dir, home)
	failed := await(start, "BranchPush", "post", http.StatusServiceUnavailable)
	if updated == pin || failed.Revision != updated {
		t.Fatal("failed notification did not correspond to the committed stock head")
	}
	refusePost.Store(false)

	// A pre veto is different: it refuses the push, leaves the head at its
	// prior pin, and never runs the post entry for this attempted operation.
	commitLocal(dir, home, "held by intentional pre veto\n")
	refusePre.Store(true)
	start = cursor()
	out, err = runNative(dir, home, "push")
	if err == nil || !strings.Contains(out, nativeCommandHookRefusal) || head(dir, home) != updated {
		t.Fatal("the explicit pre veto did not preserve the prior branch head")
	}
	_ = await(start, "BranchPush", "pre", http.StatusConflict)
	noPost(start)
	refusePre.Store(false)

	requireNative(dir, home, "branch", "switch", "main")
	start = cursor()
	requireNative(dir, home, "--remote", "branch", "archive", branch)
	archived := await(start, "BranchDelete", "post", http.StatusNoContent)
	if archived.Revision != "" || archived.Number != "" {
		t.Fatal("stock BranchDelete should not furnish a revision")
	}
	t.Log("verified signed native push/create/archive, scoped denial, pre veto, and isolated post-notification failure")
}
