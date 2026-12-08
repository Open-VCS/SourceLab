package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/codesearch"
)

func TestOfficialLoreCodeSearchPinAndPrincipal(t *testing.T) {
	binary, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || daemon == "" {
		t.Skip("stock Lore fixtures not supplied")
	}
	d := startMirrorInstance(t, binary, daemon)
	repo := d.create(t, "text-search")
	work := workspaceFor(t, d.dbPath, d.workspaces, repo.ID)
	if err := os.Mkdir(filepath.Join(work, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	d.seed(t, repo, "src/needle.txt", []byte("first row\nconst std::vector<int> needle\n"))
	d.seed(t, repo, "oversize.txt", []byte(strings.Repeat("x", codesearch.MaxFileBytes+1)))
	d.seed(t, repo, "binary.dat", []byte("binary\x00needle"))
	dependency := d.create(t, "linked-search")
	d.seed(t, dependency, "private.txt", []byte("private-linked-value std::vector"))
	home := t.TempDir()
	remote := d.loreURL + "/" + repo.Native
	mirrorLogin(t, binary, d.root, home, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "linked-search-owner"))
	checkout := filepath.Join(d.root, "make-link")
	mirrorCLI(t, binary, d.root, home, d.ca, "clone", remote, checkout)
	mirrorCLI(t, binary, checkout, home, d.ca, "link", "add", "dependency", d.loreURL+"/"+dependency.Native, "/")
	mirrorWrite(t, filepath.Join(checkout, "local.txt"), []byte("plain tracked local note"))
	mirrorCLI(t, binary, checkout, home, d.ca, "stage", "local.txt")
	mirrorCLI(t, binary, checkout, home, d.ca, "commit", "Add private dependency alongside ordinary text")
	mirrorCLI(t, binary, checkout, home, d.ca, "push")
	pin := mirrorField(t, mirrorCLI(t, binary, checkout, home, d.ca, "--remote", "branch", "info", "main"), "branchInfo", "latestRemote")
	api := "/api/v1/repos/" + repo.ID
	var catalog struct {
		Branches []struct{ ID, Revision string }
	}
	code, body := d.owner.request(t, http.MethodGet, api+"/branches", nil)
	if code != 200 || json.Unmarshal(body, &catalog) != nil || len(catalog.Branches) == 0 {
		t.Fatalf("branch catalog: %d %s", code, body)
	}
	branch := catalog.Branches[0].ID
	query := url.Values{"branch_id": {branch}, "revision": {pin}}
	statusPath := api + "/code-search?" + query.Encode()
	query.Set("q", "std::vector")
	searchPath := api + "/code-search?" + query.Encode()
	read := func(client *sessionClient, path string, want int) []byte {
		t.Helper()
		code, raw := client.request(t, http.MethodGet, path, nil)
		for retry := 0; code == 429 && retry < 12; retry++ {
			time.Sleep(400 * time.Millisecond)
			code, raw = client.request(t, http.MethodGet, path, nil)
		}
		if code != want {
			t.Fatalf("read %d vs %d: %s", code, want, raw)
		}
		return raw
	}
	decodeStatus := func(raw []byte) codesearch.Status {
		t.Helper()
		var st codesearch.Status
		if err := json.Unmarshal(raw, &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	start := func(client *sessionClient) {
		t.Helper()
		code, raw := client.request(t, http.MethodPost, api+"/code-search/build", map[string]string{"branch_id": branch, "revision": pin})
		for retry := 0; code == 429 && retry < 12; retry++ {
			time.Sleep(400 * time.Millisecond)
			code, raw = client.request(t, http.MethodPost, api+"/code-search/build", map[string]string{"branch_id": branch, "revision": pin})
		}
		if code != 202 {
			t.Fatalf("build: %d %s", code, raw)
		}
	}
	wait := func(client *sessionClient) codesearch.Status {
		t.Helper()
		for until := time.Now().Add(12 * time.Second); time.Now().Before(until); {
			st := decodeStatus(read(client, statusPath, 200))
			if st.Stage == "ready" {
				return st
			}
			if st.Stage == "failed" {
				t.Fatalf("published code search build failed: %+v", st)
			}
			time.Sleep(150 * time.Millisecond)
		}
		t.Fatal("index did not become ready")
		return codesearch.Status{}
	}
	if st := decodeStatus(read(d.owner, statusPath, 200)); st.Stage != "missing" {
		t.Fatalf("read queued a build: %+v", st)
	}
	read(d.owner, searchPath, 409)
	start(d.owner)
	st := wait(d.owner)
	if st.Revision != pin || st.Coverage.Indexed != 2 || st.Coverage.Limited != 1 || st.Coverage.Excluded != 2 {
		t.Fatalf("unexpected coverage: %+v", st)
	}
	var matches struct{ Items []codesearch.Match }
	if err := json.Unmarshal(read(d.owner, searchPath, 200), &matches); err != nil || len(matches.Items) != 1 ||
		matches.Items[0].Line != 2 || matches.Items[0].Path != "src/needle.txt" || !strings.Contains(matches.Items[0].Text, "std::vector") {
		t.Fatalf("unexpected exact search results: %+v %v", matches, err)
	}

	reader := newSessionClient(t, d.webURL)
	user := reader.register(t, "searchreader", "searchreader@example.test", "disposable-strong-password")
	read(reader, statusPath, 404)
	code, body = d.owner.request(t, http.MethodPost, api+"/collaborators", map[string]string{"user_id": user, "role": "read"})
	var grant struct{ ID string }
	if code != 201 || json.Unmarshal(body, &grant) != nil || grant.ID == "" {
		t.Fatalf("add reader: %d %s", code, body)
	}
	if st := decodeStatus(read(reader, statusPath, 200)); st.Stage != "missing" {
		t.Fatalf("borrowed another principal's index: %+v", st)
	}
	start(reader)
	wait(reader)
	read(reader, searchPath, 200)
	code, body = d.owner.request(t, http.MethodDelete, api+"/collaborators/"+user, nil)
	if code != 204 {
		t.Fatalf("revoke reader: %d %s", code, body)
	}
	read(reader, searchPath, 404)
	mirrorWrite(t, filepath.Join(checkout, "new.txt"), []byte("tip moved"))
	mirrorCLI(t, binary, checkout, home, d.ca, "stage", "new.txt")
	mirrorCLI(t, binary, checkout, home, d.ca, "commit", "Advance the branch after indexing")
	mirrorCLI(t, binary, checkout, home, d.ca, "push")
	read(d.owner, searchPath, 409)
}
