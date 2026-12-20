package main

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestOfficialWikiHomePublishesExactNativeContent(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore tools are not configured")
	}
	d := startMirrorInstance(t, binary, server)
	parent := d.create(t, "wiki-first-page")
	const page = "# Wiki home\n\nProof of the initial Markdown bytes.\n"
	path := "/api/v1/repos/" + parent.ID + "/wiki"
	code, raw := d.owner.request(t, http.MethodPost, path, struct {
		Markdown string `json:"markdown"`
	}{page})
	var created struct {
		Path, Revision string
		LoreURL        string `json:"lore_url"`
	}
	if code != http.StatusCreated || json.Unmarshal(raw, &created) != nil || len(created.Revision) != 64 || created.Path != "Home.md" ||
		created.LoreURL != d.loreURL+"/"+parent.Native+".wiki" {
		t.Fatalf("create initial wiki page: %d %s", code, raw)
	}
	home := filepath.Join(t.TempDir(), "native-home")
	mirrorLogin(t, binary, t.TempDir(), home, d.ca, d.webURL, created.LoreURL, d.owner.createManagedToken(t, "wiki-home"))
	clone := filepath.Join(t.TempDir(), "wiki-clone")
	mirrorCLI(t, binary, t.TempDir(), home, d.ca, "clone", created.LoreURL, clone, "--revision", created.Revision)
	if data, err := os.ReadFile(filepath.Join(clone, "Home.md")); err != nil || string(data) != page {
		t.Fatal("native clone does not contain the exact published Markdown")
	}
	read := func(client *sessionClient, expectedStatus int, expectedContent, expectedRevision string) {
		t.Helper()
		status, raw := client.request(t, http.MethodGet, path, nil)
		var shown struct{ State, Markdown, Revision string }
		if status != expectedStatus || status == http.StatusOK && (json.Unmarshal(raw, &shown) != nil ||
			shown.State != "active" || shown.Markdown != expectedContent || len(shown.Revision) != 64 ||
			expectedRevision != "" && shown.Revision != expectedRevision) {
			t.Fatalf("wiki home HTTP %d: %s", status, raw)
		}
	}
	checkRevision := func(client *sessionClient, code int, wantState, pin string, canEdit bool) {
		t.Helper()
		status, raw := client.request(t, http.MethodGet, path+"?revision_only=1", nil)
		if status != code {
			t.Fatalf("wiki revision check HTTP %d, want %d: %s", status, code, raw)
		}
		if code != http.StatusOK {
			return
		}
		var view struct {
			State, Revision string
			CanEdit         bool `json:"can_edit"`
		}
		if json.Unmarshal(raw, &view) != nil || view.State != wantState || view.Revision != pin ||
			view.CanEdit != canEdit || strings.Contains(string(raw), `"markdown"`) || strings.Contains(string(raw), `"pages"`) {
			t.Fatalf("unexpected lightweight wiki result: %s", raw)
		}
	}
	checkRevision(d.owner, http.StatusOK, "active", created.Revision, true)
	read(d.owner, http.StatusOK, page, created.Revision)
	visitor := newSessionClient(t, d.webURL)
	read(visitor, http.StatusNotFound, "", "")
	const updated = "# Updated from stock Lore\n"
	mirrorWrite(t, filepath.Join(clone, "Home.md"), []byte(updated))
	mirrorWrite(t, filepath.Join(clone, "attachment.bin"), []byte("native attachment\x00\xff"))
	oversized := filepath.Join(clone, "oversized.bin")
	mirrorWrite(t, oversized, nil)
	if err := os.Truncate(oversized, (16<<20)+1); err != nil {
		t.Fatal(err)
	}
	const guide = "Guides/Set up.md"
	if err := os.Mkdir(filepath.Join(clone, "Guides"), 0o700); err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, filepath.Join(clone, filepath.FromSlash(guide)), []byte("# Setup guide from Lore\n"))
	mirrorCLI(t, binary, clone, home, d.ca, "stage", "Home.md", "attachment.bin", "oversized.bin", guide)
	mirrorCLI(t, binary, clone, home, d.ca, "commit", "Edit native wiki page")
	mirrorCLI(t, binary, clone, home, d.ca, "push")
	read(d.owner, http.StatusOK, updated, "")
	if status, _ := d.owner.request(t, http.MethodPut, path, map[string]string{"expected_revision": created.Revision, "markdown": "# Stale browser draft"}); status != http.StatusConflict {
		t.Fatalf("the old browser draft should not overwrite a native edit: HTTP %d", status)
	}
	nativeTip := mirrorField(t, mirrorCLI(t, binary, clone, home, d.ca, "--remote", "branch", "info", "main"), "branchInfo", "latestRemote")
	checkRevision(d.owner, http.StatusOK, "active", nativeTip, true)
	attachmentURL := func(file, revision string) string {
		return "/api/v1/repos/" + parent.ID + "/wiki-attachment?" + url.Values{"path": {file}, "revision": {revision}}.Encode()
	}
	const attachmentBytes = "native attachment\x00\xff"
	verifyDownload := func(client *sessionClient, method, file, revision string, want int) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, d.webURL+attachmentURL(file, revision), nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("wiki attachment %s %s: HTTP %d, want %d (%v)", method, file, res.StatusCode, want, err)
		}
		if want != http.StatusOK {
			if res.Header.Get("Content-Disposition") != "" || strings.Contains(string(data), attachmentBytes) {
				t.Fatal("denied response exposed attachment metadata or bytes")
			}
			return
		}
		disposition, fields, err := mime.ParseMediaType(res.Header.Get("Content-Disposition"))
		if err != nil || disposition != "attachment" || fields["filename"] != filepath.Base(file) ||
			res.Header.Get("Cache-Control") != "private, no-store" || res.Header.Get("Content-Type") != "application/octet-stream" ||
			res.Header.Get("X-Content-Type-Options") != "nosniff" || res.ContentLength != int64(len(attachmentBytes)) {
			t.Fatalf("attachment headers were not safe: %v (%v)", res.Header, err)
		}
		if method == http.MethodGet && string(data) != attachmentBytes || method == http.MethodHead && len(data) != 0 {
			t.Fatal("attachment body did not match native bytes or HEAD returned a body")
		}
	}
	verifyDownload(d.owner, http.MethodGet, "attachment.bin", nativeTip, http.StatusOK)
	verifyDownload(d.owner, http.MethodHead, "attachment.bin", nativeTip, http.StatusOK)
	verifyDownload(visitor, http.MethodGet, "attachment.bin", nativeTip, http.StatusNotFound)
	verifyDownload(d.owner, http.MethodGet, "attachment.bin", created.Revision, http.StatusConflict)
	verifyDownload(d.owner, http.MethodGet, "unknown.bin", nativeTip, http.StatusNotFound)
	verifyDownload(d.owner, http.MethodGet, "oversized.bin", nativeTip, http.StatusRequestEntityTooLarge)
	verifyDownload(d.owner, http.MethodGet, "Home.md", nativeTip, http.StatusUnprocessableEntity)
	verifyDownload(d.owner, http.MethodGet, "Guides/*.bin", nativeTip, http.StatusUnprocessableEntity)
	const edited = "# Edited on the web\n"
	written, body := d.owner.request(t, http.MethodPut, path, map[string]string{"expected_revision": nativeTip, "markdown": edited})
	var saved struct{ Revision string }
	if written != http.StatusOK || json.Unmarshal(body, &saved) != nil || len(saved.Revision) != 64 || saved.Revision == nativeTip {
		t.Fatalf("save a pinned wiki page: HTTP %d %s", written, body)
	}
	read(d.owner, http.StatusOK, edited, saved.Revision)
	guideURL := path + "?page=" + url.QueryEscape(guide)
	if code, data := d.owner.request(t, http.MethodGet, guideURL, nil); code != http.StatusOK ||
		!strings.Contains(string(data), "# Setup guide from Lore") || !strings.Contains(string(data), `"pages":["Guides/Set up.md"]`) ||
		strings.Contains(string(data), "attachment.bin") {
		t.Fatalf("native wiki page or index missing: HTTP %d %s", code, data)
	}
	if code, data := visitor.request(t, http.MethodGet, guideURL, nil); code != http.StatusNotFound {
		t.Fatalf("anonymous nested page leaked: HTTP %d %s", code, data)
	}
	for _, bad := range []string{"../Home.md", "Guides/*.md", "Guides/.hidden.md", "/Home.md", "attachment.bin"} {
		if code, _ := d.owner.request(t, http.MethodGet, path+"?page="+url.QueryEscape(bad), nil); code != http.StatusUnprocessableEntity {
			t.Fatalf("accepted invalid wiki page %q: HTTP %d", bad, code)
		}
	}
	const newGuide = "# Setup guide updated in the browser\n"
	code, data := d.owner.request(t, http.MethodPut, guideURL, map[string]string{"expected_revision": saved.Revision, "markdown": newGuide})
	if code != http.StatusOK || json.Unmarshal(data, &saved) != nil || len(saved.Revision) != 64 {
		t.Fatalf("cannot edit nested page: HTTP %d %s", code, data)
	}
	read(d.owner, http.StatusOK, edited, saved.Revision)
	const createdPage = "Guides/Build/Windows.md"
	const createdMarkdown = "# Build on Windows\n"
	newPageURL := path + "?page=" + url.QueryEscape(createdPage)
	createPage := func(client *sessionClient, url, pin string) (int, []byte) {
		return client.request(t, http.MethodPut, url,
			map[string]any{"expected_revision": pin, "markdown": createdMarkdown, "create_only": true})
	}
	for _, collision := range []string{guide, "guides/Different.md", "Guides/SET UP.md", "attachment.bin/Windows.md", "Guides.md/../Windows.md"} {
		expect := http.StatusConflict
		if strings.Contains(collision, "../") {
			expect = http.StatusUnprocessableEntity
		}
		if status, raw := createPage(d.owner, path+"?page="+url.QueryEscape(collision), saved.Revision); status != expect {
			t.Fatalf("creation accepted occupied or invalid path %q: HTTP %d %s", collision, status, raw)
		}
	}
	if status, raw := createPage(d.owner, newPageURL, created.Revision); status != http.StatusConflict {
		t.Fatalf("creation did not reject the stale native pin: HTTP %d %s", status, raw)
	}
	if status, raw := createPage(d.owner, newPageURL, saved.Revision); status != http.StatusCreated ||
		json.Unmarshal(raw, &saved) != nil || len(saved.Revision) != 64 {
		t.Fatalf("cannot create a nested native wiki page: HTTP %d %s", status, raw)
	}
	if status, raw := createPage(d.owner, newPageURL, saved.Revision); status != http.StatusConflict {
		t.Fatalf("creation was allowed to replace the newly published page: HTTP %d %s", status, raw)
	}
	if status, raw := d.owner.request(t, http.MethodGet, newPageURL, nil); status != http.StatusOK ||
		!strings.Contains(string(raw), "Build on Windows") {
		t.Fatalf("new native page is unavailable in the browser: HTTP %d %s", status, raw)
	}
	retained := filepath.Join(t.TempDir(), "wiki-after-edit")
	mirrorCLI(t, binary, t.TempDir(), home, d.ca, "clone", created.LoreURL, retained)
	if data, err := os.ReadFile(filepath.Join(retained, "attachment.bin")); err != nil || string(data) != "native attachment\x00\xff" {
		t.Fatal("web edit removed or changed the attachment outside its sparse view")
	}
	if data, err := os.ReadFile(filepath.Join(retained, filepath.FromSlash(guide))); err != nil || string(data) != newGuide {
		t.Fatalf("native clone does not have the exact edited guide: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(retained, "Home.md")); err != nil || string(data) != edited {
		t.Fatal("native clone does not have the exact edited Markdown")
	}
	if data, err := os.ReadFile(filepath.Join(retained, filepath.FromSlash(createdPage))); err != nil || string(data) != createdMarkdown {
		t.Fatalf("native clone does not contain the newly created page: %v", err)
	}
	if code, body := d.owner.request(t, http.MethodPut, path, map[string]string{"expected_revision": saved.Revision, "markdown": edited}); code != http.StatusOK || !strings.Contains(string(body), saved.Revision) {
		t.Fatalf("no-op edit made a new revision: HTTP %d %s", code, body)
	}
	reader := newSessionClient(t, d.webURL)
	readerID := reader.register(t, "wiki-reader", "wiki-reader@example.test", "disposable-strong-password")
	collaborators := "/api/v1/repos/" + parent.ID + "/collaborators"
	if code, body := d.owner.request(t, http.MethodPost, collaborators, map[string]string{"user_id": readerID, "role": "read"}); code != http.StatusCreated {
		t.Fatalf("grant read-only wiki fixture access: %d %s", code, body)
	}
	verifyDownload(reader, http.MethodGet, "attachment.bin", saved.Revision, http.StatusOK)
	if code, body := reader.request(t, http.MethodGet, path, nil); code != http.StatusOK || !strings.Contains(string(body), `"can_edit":false`) {
		t.Fatalf("reader edit capability: %d %s", code, body)
	}
	if code, body := reader.request(t, http.MethodPut, path, map[string]string{"expected_revision": saved.Revision, "markdown": "# Forbidden"}); code != http.StatusForbidden {
		t.Fatalf("reader edited the wiki: %d %s", code, body)
	}
	if code, body := reader.request(t, http.MethodPut, guideURL, map[string]string{"expected_revision": saved.Revision, "markdown": "# Forbidden"}); code != http.StatusForbidden {
		t.Fatalf("reader edited the nested wiki page: %d %s", code, body)
	}
	if status, raw := createPage(reader, path+"?page=Private.md", saved.Revision); status != http.StatusForbidden {
		t.Fatalf("read-only contributor could add a wiki page: HTTP %d %s", status, raw)
	}
	if code, body := d.owner.request(t, http.MethodPut, path+"?page=missing.md", map[string]string{"expected_revision": saved.Revision, "markdown": "# Not created implicitly"}); code != http.StatusNotFound {
		t.Fatalf("editing silently created a missing page: %d %s", code, body)
	}
	change := func(enabled bool) {
		t.Helper()
		if got, _ := d.owner.request(t, http.MethodPatch, path, map[string]bool{"enabled": enabled}); got != http.StatusNoContent {
			t.Fatalf("wiki enable=%v: HTTP %d", enabled, got)
		}
	}
	change(false)
	verifyDownload(d.owner, http.MethodGet, "attachment.bin", saved.Revision, http.StatusNotFound)
	if code, body := d.owner.request(t, http.MethodPut, path, map[string]string{"expected_revision": saved.Revision, "markdown": "# Disabled edit"}); code != http.StatusNotFound {
		t.Fatalf("disabled wiki accepted an edit: %d %s", code, body)
	}
	if code, body := d.owner.request(t, http.MethodGet, path, nil); code != http.StatusOK ||
		!strings.Contains(string(body), `"state":"disabled"`) || strings.Contains(string(body), "Edited on the web") {
		t.Fatalf("disabled wiki exposed content: %d %s", code, body)
	}
	if output, err := e2eLoreRunErr(binary, t.TempDir(), home, d.ca, "clone", created.LoreURL, filepath.Join(t.TempDir(), "disabled")); err == nil || !loreAuthorizationDenied(output) && !strings.Contains(strings.ToLower(output), "not found") {
		t.Fatal("disabled wiki allowed a native clone")
	}
	change(true)
	read(d.owner, http.StatusOK, edited, saved.Revision)
	if code, body := d.owner.request(t, http.MethodPatch, "/api/v1/repos/"+parent.ID, map[string]string{"visibility": "public"}); code != http.StatusOK {
		t.Fatalf("make parent public: HTTP %d %s", code, body)
	}
	verifyDownload(visitor, http.MethodGet, "attachment.bin", saved.Revision, http.StatusOK)
	if code, body := d.owner.request(t, http.MethodPatch, "/api/v1/repos/"+parent.ID, map[string]string{"visibility": "private"}); code != http.StatusOK {
		t.Fatalf("make parent private again: HTTP %d %s", code, body)
	}
	verifyDownload(visitor, http.MethodGet, "attachment.bin", saved.Revision, http.StatusNotFound)
	if code, body := d.owner.request(t, http.MethodDelete, collaborators+"/"+readerID, nil); code != http.StatusNoContent {
		t.Fatalf("revoke collaborator access: HTTP %d %s", code, body)
	}
	checkRevision(reader, http.StatusNotFound, "", "", false)
	verifyDownload(reader, http.MethodGet, "attachment.bin", saved.Revision, http.StatusNotFound)

	if got, _ := d.owner.request(t, http.MethodPost, path, map[string]string{"markdown": "# Must not overwrite"}); got != http.StatusConflict {
		t.Fatalf("reinitializing an existing wiki must be rejected: %d", got)
	}

	// Race different first pages against a new parent. A losing request
	// must not publish a second wiki or overwrite the first history.
	racing := d.create(t, "wiki-concurrent-first-page")
	racingPath := "/api/v1/repos/" + racing.ID + "/wiki"
	begin, results := make(chan struct{}), make(chan int, 2)
	for _, markdown := range []string{"# First choice", "# Second choice"} {
		go func(markdown string) {
			<-begin
			payload, _ := json.Marshal(map[string]string{"markdown": markdown})
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, d.webURL+racingPath, strings.NewReader(string(payload)))
			if err != nil {
				results <- 0
				return
			}
			req.Header.Set("Origin", d.webURL)
			req.Header.Set("X-CSRF-Token", d.owner.csrf)
			req.Header.Set("Content-Type", "application/json")
			res, err := d.owner.http.Do(req)
			if err != nil {
				results <- 0
				return
			}
			_ = res.Body.Close()
			results <- res.StatusCode
		}(markdown)
	}
	close(begin)
	first, second := <-results, <-results
	if first == http.StatusConflict {
		first, second = second, first
	}
	if first != http.StatusCreated || second != http.StatusConflict {
		t.Fatalf("concurrent wiki publication got %d and %d; want one created and one conflict", first, second)
	}
	if got, _ := d.owner.request(t, http.MethodPost, "/api/v1/projects/"+mirrorProjectID+"/repos", map[string]string{"slug": "a-regular.wiki"}); got != http.StatusUnprocessableEntity {
		t.Fatalf("a normal repository claimed the reserved wiki suffix: %d", got)
	}
	foreign := d.create(t, "wiki-name-collision")
	name, ok := repositorywiki.RemoteName(foreign.Native)
	if !ok {
		t.Fatal("could not derive collision fixture name")
	}
	foreignID := strings.ReplaceAll(uuid.NewString(), "-", "")
	mirrorCLI(t, binary, t.TempDir(), home, d.ca, "repository", "create", "--id", foreignID, d.loreURL+"/"+name)
	collision := "/api/v1/repos/" + foreign.ID + "/wiki"
	if got, _ := d.owner.request(t, http.MethodPost, collision, map[string]string{"markdown": page}); got == http.StatusCreated {
		t.Fatal("wiki adopted a different native ID at a preexisting path")
	}
	db, err := store.Open(t.Context(), "sqlite://"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var state, reserved string
	if err := db.QueryRowContext(t.Context(), "SELECT state,lore_id FROM repository_wikis WHERE repository_id=?", foreign.ID).Scan(&state, &reserved); err != nil ||
		state != repositorywiki.StatePreparing || reserved == foreignID {
		t.Fatal("failed wiki published an active binding or adopted foreign history")
	}
}
