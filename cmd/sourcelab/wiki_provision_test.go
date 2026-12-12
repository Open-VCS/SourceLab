package main

import (
	"encoding/json"
	"net/http"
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
	read(d.owner, http.StatusOK, page, created.Revision)
	visitor := newSessionClient(t, d.webURL)
	read(visitor, http.StatusNotFound, "", "")
	const updated = "# Updated from stock Lore\n"
	mirrorWrite(t, filepath.Join(clone, "Home.md"), []byte(updated))
	mirrorCLI(t, binary, clone, home, d.ca, "stage", "Home.md")
	mirrorCLI(t, binary, clone, home, d.ca, "commit", "Edit native wiki page")
	mirrorCLI(t, binary, clone, home, d.ca, "push")
	read(d.owner, http.StatusOK, updated, "")
	change := func(enabled bool) {
		t.Helper()
		if got, _ := d.owner.request(t, http.MethodPatch, path, map[string]bool{"enabled": enabled}); got != http.StatusNoContent {
			t.Fatalf("wiki enable=%v: HTTP %d", enabled, got)
		}
	}
	change(false)
	if code, body := d.owner.request(t, http.MethodGet, path, nil); code != http.StatusOK ||
		!strings.Contains(string(body), `"state":"disabled"`) || strings.Contains(string(body), "Updated from stock Lore") {
		t.Fatalf("disabled wiki exposed content: %d %s", code, body)
	}
	if output, err := e2eLoreRunErr(binary, t.TempDir(), home, d.ca, "clone", created.LoreURL, filepath.Join(t.TempDir(), "disabled")); err == nil || !loreAuthorizationDenied(output) && !strings.Contains(strings.ToLower(output), "not found") {
		t.Fatal("disabled wiki allowed a native clone")
	}
	change(true)
	read(d.owner, http.StatusOK, updated, "")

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
