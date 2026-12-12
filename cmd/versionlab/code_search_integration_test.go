package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/codesearch"
)

func TestOfficialLoreCodeSearchPinAndPrincipal(t *testing.T) {
	binary, daemon := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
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
	dependencyWork := workspaceFor(t, d.dbPath, d.workspaces, dependency.ID)
	if err := os.Mkdir(filepath.Join(dependencyWork, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	d.seed(t, dependency, "nested/private.txt", []byte("private-linked-value std::vector"))
	home := t.TempDir()
	remote := d.loreURL + "/" + repo.Native
	mirrorLogin(t, binary, d.root, home, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "linked-search-owner"))
	checkout := filepath.Join(d.root, "make-link")
	mirrorCLI(t, binary, d.root, home, d.ca, "clone", remote, checkout)
	mirrorCLI(t, binary, checkout, home, d.ca, "link", "add", "dependency", d.loreURL+"/"+dependency.Native, "/")
	mirrorWrite(t, filepath.Join(checkout, "local.txt"), []byte("plain tracked local note"))
	if err := os.Mkdir(filepath.Join(checkout, "src/nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, filepath.Join(checkout, "src/nested/scoped.txt"), []byte("scope-only-search-token"))
	mirrorCLI(t, binary, checkout, home, d.ca, "stage", "local.txt", "src/nested/scoped.txt")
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
	start := func(client *sessionClient, folder string) {
		t.Helper()
		input := map[string]string{"branch_id": branch, "revision": pin, "folder": folder}
		code, raw := client.request(t, http.MethodPost, api+"/code-search/build", input)
		for retry := 0; code == 429 && retry < 12; retry++ {
			time.Sleep(400 * time.Millisecond)
			code, raw = client.request(t, http.MethodPost, api+"/code-search/build", input)
		}
		if code != 202 {
			t.Fatalf("build: %d %s", code, raw)
		}
	}
	wait := func(client *sessionClient, statusPath, stage string) codesearch.Status {
		t.Helper()
		for until := time.Now().Add(12 * time.Second); time.Now().Before(until); {
			st := decodeStatus(read(client, statusPath, 200))
			if st.Stage == stage {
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
	start(d.owner, "")
	st := wait(d.owner, statusPath, "ready")
	if st.Revision != pin || st.Coverage.Indexed != 3 || st.Coverage.Limited != 1 || st.Coverage.Excluded != 2 {
		t.Fatalf("unexpected coverage: %+v", st)
	}
	var matches struct{ Items []codesearch.Match }
	if err := json.Unmarshal(read(d.owner, searchPath, 200), &matches); err != nil || len(matches.Items) != 1 ||
		matches.Items[0].Line != 2 || matches.Items[0].Path != "src/needle.txt" || !strings.Contains(matches.Items[0].Text, "std::vector") {
		t.Fatalf("unexpected exact search results: %+v %v", matches, err)
	}

	query.Del("q")
	query.Set("folder", "src/nested")
	scopedStatusPath := api + "/code-search?" + query.Encode()
	if st := decodeStatus(read(d.owner, scopedStatusPath, 200)); st.Stage != "missing" || st.Folder != "src/nested" {
		t.Fatalf("incorrect or borrowed folder index: %+v", st)
	}
	start(d.owner, "src/nested/")
	st = wait(d.owner, scopedStatusPath, "ready")
	if st.Revision != pin || st.Folder != "src/nested" || st.Coverage.Indexed != 1 || st.Coverage.Excluded != 0 {
		t.Fatalf("unexpected scoped coverage: %+v", st)
	}
	query.Set("q", "scope-only-search-token")
	if err := json.Unmarshal(read(d.owner, api+"/code-search?"+query.Encode(), 200), &matches); err != nil ||
		len(matches.Items) != 1 || matches.Items[0].Path != "src/nested/scoped.txt" {
		t.Fatalf("incorrect normalized scoped path: %+v %v", matches, err)
	}
	query.Set("q", "std::vector")
	if err := json.Unmarshal(read(d.owner, api+"/code-search?"+query.Encode(), 200), &matches); err != nil || len(matches.Items) != 0 {
		t.Fatalf("search hydrated a sibling outside the scoped folder: %+v %v", matches, err)
	}
	query.Del("q")
	query.Set("folder", "dependency/nested")
	start(d.owner, "dependency/nested")
	wait(d.owner, api+"/code-search?"+query.Encode(), "failed")
	query.Set("folder", "src/../dependency")
	read(d.owner, api+"/code-search?"+query.Encode(), 422)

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
	start(reader, "")
	wait(reader, statusPath, "ready")
	read(reader, searchPath, 200)
	code, body = d.owner.request(t, http.MethodDelete, api+"/collaborators/"+user, nil)
	if code != 204 {
		t.Fatalf("revoke reader: %d %s", code, body)
	}
	read(reader, searchPath, 404)
	bulk := filepath.Join(checkout, "bulk")
	if err := os.Mkdir(bulk, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range 8_001 {
		if err := os.WriteFile(filepath.Join(bulk, strconv.Itoa(i)+".txt"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mirrorCLI(t, binary, checkout, home, d.ca, "stage", "--scan", ".")
	mirrorCLI(t, binary, checkout, home, d.ca, "commit", "Advance the branch after indexing")
	mirrorCLI(t, binary, checkout, home, d.ca, "push")
	read(d.owner, searchPath, 409)
	pin = mirrorField(t, mirrorCLI(t, binary, checkout, home, d.ca, "--remote", "branch", "info", "main"), "branchInfo", "latestRemote")
	query.Set("revision", pin)
	query.Del("folder")
	start(d.owner, "")
	wait(d.owner, api+"/code-search?"+query.Encode(), "failed")
	query.Set("folder", "src/nested")
	start(d.owner, "src/nested")
	st = wait(d.owner, api+"/code-search?"+query.Encode(), "ready")
	if st.Coverage.Indexed != 1 || st.Folder != "src/nested" || st.Revision != pin {
		t.Fatalf("scoped index unavailable in the larger repository: %+v", st)
	}
	query.Set("q", "scope-only-search-token")
	if err := json.Unmarshal(read(d.owner, api+"/code-search?"+query.Encode(), 200), &matches); err != nil ||
		len(matches.Items) != 1 || matches.Items[0].Path != "src/nested/scoped.txt" {
		t.Fatalf("wrong large-repository scoped results: %+v %v", matches, err)
	}
}
