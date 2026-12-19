package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/pullversion"
	"github.com/Open-VCS/SourceLab/internal/store"
)

// Use actual web sessions and native authorisation. Only the mirror-source
// association is seeded: review creation, branches, conflicts, resolution,
// refresh and the observations below travel through the public protocols.
func TestOfficialBrowserMirrorConflictResolution(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if bin == "" || daemon == "" {
		t.Skip("set SOURCELAB_TEST_LORE and SOURCELAB_TEST_LORESERVER to the official binaries")
	}
	requirePinnedLoreTools(t, bin, daemon)
	web, browser := os.Getenv("SOURCELAB_TEST_MIRROR_RESOLUTION_WEB"), os.Getenv("SOURCELAB_TEST_MIRROR_RESOLUTION_BROWSER")
	if (web == "") != (browser == "") {
		t.Fatal("supply both the built UI and the browser script")
	}
	d := startMirrorInstanceWithAuthAndWeb(t, bin, daemon, false, web)
	outsider := newSessionClient(t, d.webURL)
	outsider.register(t, "notamember", "notamember@example.test", "disposable-outsider-password")
	repo := d.create(t, "browser-conflicts")
	writer := newSessionClient(t, d.webURL)
	writerID := writer.register(t, "conflictwriter", "conflictwriter@example.test", "disposable-writer-password")
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/repos/"+repo.ID+"/collaborators", map[string]string{"user_id": writerID, "role": "write"}, nil, 201)
	// Separated overlaps at 10 and 24, plus independent edits at 2 and 33.
	// The latter must survive every mixed per-hunk choice.
	fixture := func(edits map[int]string) string {
		var b strings.Builder
		for i := 1; i <= 34; i++ {
			if text, ok := edits[i]; ok {
				fmt.Fprintf(&b, "const line%d = %q\n", i, text)
			} else {
				fmt.Fprintf(&b, "const line%d = %q\n", i, "base")
			}
		}
		return b.String()
	}
	sourceText := fixture(map[int]string{2: "src2", 10: "src10", 24: "src24"})
	targetText := fixture(map[int]string{10: "tgt10", 24: "tgt24", 33: "tgt33"})
	mixed := fixture(map[int]string{2: "src2", 10: "src10", 24: "tgt24", 33: "tgt33"})
	d.seed(t, repo, "conflict.go", []byte(fixture(nil)))
	local := t.TempDir()
	home := filepath.Join(local, "home")
	remote := d.loreURL + "/" + repo.Native
	mirrorLogin(t, bin, local, home, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "fixture-owner"))
	cli := func(dir string, args ...string) string {
		t.Helper()
		return mirrorCLI(t, bin, dir, home, d.ca, args...)
	}
	work := filepath.Join(local, "work")
	cli(local, "clone", remote, work)
	info := func(branch, field string) string {
		t.Helper()
		return mirrorField(t, cli(work, "--remote", "branch", "info", branch), "branchInfo", field)
	}
	target := info("main", "id")
	change := func(msg string, files map[string]string) {
		t.Helper()
		for file, body := range files {
			mirrorWrite(t, filepath.Join(work, file), []byte(body))
		}
		cli(work, "stage", "--scan", ".")
		cli(work, "commit", msg)
		cli(work, "push")
	}
	type branch struct{ name, id, head string }
	makeBranch := func(name string) branch {
		t.Helper()
		cli(work, "branch", "create", name, "--scope", "default")
		cli(work, "branch", "switch", name)
		change("incoming source work", map[string]string{"conflict.go": sourceText, "source-only.txt": "source addition\n"})
		b := branch{name, info(name, "id"), info(name, "latestRemote")}
		cli(work, "branch", "switch", "main")
		return b
	}
	src := makeBranch("mirror-sync-0a0b0c0d0e0f")
	movedSource := makeBranch("mirror-sync-0a0b0c0d0e10")
	movedTarget := makeBranch("mirror-sync-0a0b0c0d0e11")
	var desktop, mobile branch
	if browser != "" {
		desktop = makeBranch("mirror-sync-0a0b0c0d0e12")
		mobile = makeBranch("mirror-sync-0a0b0c0d0e13")
	}
	change("target work", map[string]string{"conflict.go": targetText, "target-only.txt": "target addition\n"})
	base := info(target, "latestRemote")
	db, err := store.OpenGORM(t.Context(), "sqlite://"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	sql, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sql.Close() })
	newReview := func(b branch) string {
		t.Helper()
		var result struct{ ID string }
		drillJSON(t, d.owner, http.MethodPost, "/api/v1/repos/"+repo.ID+"/pulls", map[string]string{"title": "Resolve a mirror conflict", "source": b.id, "target": target}, &result, http.StatusCreated)
		if result.ID == "" {
			t.Fatal("no pull ID")
		}
		if err := db.Create(&mirrorjob.ResolutionRecord{PullID: result.ID, PeerRevision: strings.Repeat("a", 40)}).Error; err != nil {
			t.Fatal(err)
		}
		return result.ID
	}
	newPath := func(id string) string { return "/api/v1/repos/" + repo.ID + "/pulls/" + id + "/resolve-conflicts" }
	pull := newReview(src)
	path := newPath(pull)
	sourcePull, targetPull := newReview(movedSource), newReview(movedTarget)
	type segment struct{ Kind, Text, Source, Target string }
	type file struct {
		Path, Source, Target string
		Segments             []segment
	}
	var view struct {
		Base  string `json:"base_revision"`
		Head  string `json:"head_revision"`
		Files []file `json:"files"`
	}
	requestEditor := func(client *sessionClient, method, path string, body, out any, want int) {
		t.Helper()
		code, raw := client.request(t, method, path, body)
		if code != want {
			t.Fatalf("%s editor: got %d, want %d: %.600s", method, code, want, raw)
		}
		if out != nil {
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatal(err)
			}
		}
	}
	requestEditor(writer, http.MethodGet, path, nil, &view, 200)
	if view.Head != src.head || view.Base != base || len(view.Files) != 1 || view.Files[0].Path != "conflict.go" || view.Files[0].Source != sourceText || view.Files[0].Target != targetText {
		t.Fatalf("editor pins or exact sides incorrect: %+v", view)
	}
	var assembled strings.Builder
	var alternatives []segment
	for _, seg := range view.Files[0].Segments {
		switch seg.Kind {
		case "clean":
			assembled.WriteString(seg.Text)
		case "conflict":
			alternatives = append(alternatives, seg)
			if len(alternatives) == 1 {
				assembled.WriteString(seg.Source)
			} else {
				assembled.WriteString(seg.Target)
			}
		default:
			t.Fatalf("unexpected kind %q", seg.Kind)
		}
	}
	if !slices.Equal(alternatives, []segment{{Kind: "conflict", Source: "const line10 = \"src10\"\n", Target: "const line10 = \"tgt10\"\n"}, {Kind: "conflict", Source: "const line24 = \"src24\"\n", Target: "const line24 = \"tgt24\"\n"}}) || assembled.String() != mixed {
		t.Fatalf("incorrect native hunk or clean context: %+v", view.Files[0].Segments)
	}
	if info(target, "latestRemote") != base || info(src.id, "latestRemote") != src.head {
		t.Fatal("reading the native preview published an update")
	}
	edited := assembled.String()
	payload := func(base, head string) map[string]any {
		return map[string]any{"head_revision": head, "base_revision": base, "resolutions": []map[string]string{{"path": "conflict.go", "content": edited}}}
	}
	// A different signed-in user should not be able to see or change a private review.
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		var body any
		if method == http.MethodPost {
			body = payload(base, src.head)
		}
		status, reply := outsider.request(t, method, path, body)
		if (status != 403 && status != 404) || strings.Contains(string(reply), "src10") {
			t.Fatalf("outsider received %d: %s", status, reply)
		}
	}
	drillJSON(t, d.owner, http.MethodPost, path, payload(base, strings.Repeat("0", 64)), nil, 409)
	drillJSON(t, d.owner, http.MethodPost, path, payload(strings.Repeat("0", 64), src.head), nil, 409)

	// Restart the same data in read-only mode, do not simulate the middleware.
	config := filepath.Join(d.root, "sourcelab.toml")
	restart := func(from, to string) {
		t.Helper()
		d.stop()
		data, err := os.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		changed := strings.Replace(string(data), from, to, 1)
		if changed == string(data) {
			t.Fatalf("cannot locate %s in test configuration", from)
		}
		mirrorWrite(t, config, []byte(changed))
		d.stop = startMirrorProcess(t, d.root, d.webURL, config)
	}
	restart("read_only = false", "read_only = true")
	drillJSON(t, d.owner, http.MethodPost, path, payload(base, src.head), nil, 403)
	restart("read_only = true", "read_only = false")
	if info(target, "latestRemote") != base || info(src.id, "latestRemote") != src.head {
		t.Fatal("denied or stale writes changed a branch")
	}

	var result struct {
		Head string `json:"head_revision"`
	}
	cli(work, "--remote", "branch", "protect", src.id)
	drillJSON(t, writer, http.MethodPost, path, payload(base, src.head), nil, 409)
	if info(src.id, "latestRemote") != src.head || info(target, "latestRemote") != base {
		t.Fatal("protected branch changed")
	}
	cli(work, "--remote", "branch", "unprotect", src.id)
	requestEditor(writer, http.MethodPost, path, payload(base, src.head), &result, 200)
	if result.Head == "" || result.Head == src.head || info(src.id, "latestRemote") != result.Head || info(target, "latestRemote") != base {
		t.Fatalf("expected only source to advance to HTTP response pin %q", result.Head)
	}
	fresh := filepath.Join(local, "verified")
	cli(local, "clone", "--revision", src.id+"@"+result.Head, remote, fresh)
	for name, want := range map[string]string{"conflict.go": edited, "source-only.txt": "source addition\n", "target-only.txt": "target addition\n"} {
		got, err := os.ReadFile(filepath.Join(fresh, name))
		if err != nil || string(got) != want {
			t.Fatalf("fresh native checkout %s = %q, %v; want %q", name, got, err, want)
		}
	}
	history := cli(fresh, "--offline", "history", "--revision", src.id+"@"+result.Head, "--only-branch", "1")
	var parents []string
	for _, line := range strings.Split(history, "\n") {
		var e struct {
			Tag  string `json:"tagName"`
			Data struct {
				Revision string
				Parent   []string
			}
		}
		if json.Unmarshal([]byte(line), &e) == nil && e.Tag == "revisionHistoryEntry" && e.Data.Revision == result.Head {
			parents = e.Data.Parent
		}
	}
	if !slices.Equal(parents, []string{src.head, base}) {
		t.Fatalf("wrong ordered merge parents: %v", parents)
	}
	var versions struct{ Versions []pullversion.Version }
	drillJSON(t, d.owner, http.MethodGet, "/api/v1/user/work/pulls/"+pull+"/comparison-versions", nil, &versions, 200)
	if len(versions.Versions) != 2 || versions.Versions[0].Reason != pullversion.MirrorUpdated || versions.Versions[0].Head != result.Head || versions.Versions[1].Head != src.head {
		t.Fatalf("same review was not refreshed: %+v", versions)
	}

	var conflicts struct {
		State string
		Count int
	}
	drillJSON(t, writer, http.MethodGet, strings.TrimSuffix(path, "/resolve-conflicts")+"/conflicts", nil, &conflicts, 200)
	if conflicts.State != "clean" || conflicts.Count != 0 {
		t.Fatalf("refreshed pull still reports a conflict: %+v", conflicts)
	}
	t.Run("chromium", func(t *testing.T) {
		if browser == "" {
			t.Skip("set SOURCELAB_TEST_MIRROR_RESOLUTION_WEB and SOURCELAB_TEST_MIRROR_RESOLUTION_BROWSER")
		}
		desktopID, mobileID := newReview(desktop), newReview(mobile)
		cmd := exec.CommandContext(t.Context(), "node", browser, d.webURL, repo.Native, desktopID, mobileID)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("Chromium: %v\n%s", err, output)
		}
		t.Log(string(output))
		for _, tc := range []struct {
			b    branch
			want string
		}{{desktop, mixed}, {mobile, "package result\n\nconst resolution = \"mobile\"\n"}} {
			latest := info(tc.b.id, "latestRemote")
			if latest == tc.b.head || info(target, "latestRemote") != base {
				t.Fatal("browser save must advance only its review branch")
			}
			dir := filepath.Join(local, "verified-"+tc.b.name)
			cli(local, "clone", "--revision", tc.b.id+"@"+latest, remote, dir)
			for name, want := range map[string]string{"conflict.go": tc.want, "source-only.txt": "source addition\n", "target-only.txt": "target addition\n"} {
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(got) != want {
					t.Fatalf("browser-written native file %s = %q, %v; want %q", name, got, err, want)
				}
			}
		}
	})
	// The browser may have genuinely stale pins, not just a forged request pin.
	cli(work, "branch", "switch", movedSource.name)
	change("independent newer source", map[string]string{"later-source.txt": "later source"})
	concurrent := info(movedSource.id, "latestRemote")
	requestEditor(writer, http.MethodGet, newPath(sourcePull), nil, nil, 409)
	drillJSON(t, d.owner, http.MethodPost, newPath(sourcePull), payload(base, movedSource.head), nil, 409)
	if info(movedSource.id, "latestRemote") != concurrent || info(target, "latestRemote") != base {
		t.Fatal("handling stale source changed a native ref")
	}
	cli(work, "branch", "switch", "main")
	change("independent newer target", map[string]string{"later-target.txt": "later target"})
	concurrent = info(target, "latestRemote")
	requestEditor(writer, http.MethodGet, newPath(targetPull), nil, nil, 409)
	drillJSON(t, d.owner, http.MethodPost, newPath(targetPull), payload(base, movedTarget.head), nil, 409)
	if info(target, "latestRemote") != concurrent || info(movedTarget.id, "latestRemote") != movedTarget.head {
		t.Fatal("handling stale target changed a native ref")
	}
}
