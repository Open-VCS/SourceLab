package repoapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/previewplugins"
)

func TestPublicCodeDirectoryProof(t *testing.T) {
	begin := loreEvent{"repositoryDumpBegin", json.RawMessage(`{"repository":"native","revision":"revision"}`)}
	end := loreEvent{"repositoryDumpEnd", json.RawMessage(`{}`)}
	done := loreEvent{"complete", json.RawMessage(`{"status":0}`)}
	node := func(name, typ string, flags int) loreEvent {
		return loreEvent{"repositoryStateDumpNode", json.RawMessage(fmt.Sprintf(`{"name":%q,"typeData":%q,"flags":%d,"mode":420,"size":5}`, name, typ, flags))}
	}
	dir := node("docs/", "child a", 0)
	file := node("docs/Guide", "addr b", 0)
	link := node("docs/else/", "link private", 2)
	for _, tc := range []struct {
		name   string
		events []loreEvent
		ok     bool
	}{
		{"own directory with opaque linked label", []loreEvent{begin, dir, file, link, end, done}, true},
		{"leaf instead of directory", []loreEvent{begin, file, end, done}, false},
		{"repeated child", []loreEvent{begin, dir, file, file, end, done}, false},
		{"nested link traversal", []loreEvent{begin, dir, link, node("docs/else/secret", "addr c", 0), end, done}, false},
		{"partial native stream", []loreEvent{begin, dir, file, end}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := publicDirectoryNodes(tc.events, "native", "revision", "docs")
			if tc.ok != (err == nil) {
				t.Fatalf("rows=%+v err=%v", rows, err)
			}
			if tc.ok && (len(rows) != 2 || !rows[0].Regular || rows[1].Regular || rows[1].Kind == "dir") {
				t.Fatalf("untrusted row %+v", rows)
			}
		})
	}
}

func TestPublicCodeSelectorDoesNotAcceptAmbiguousInput(t *testing.T) {
	for _, q := range []string{"code_branch=", "code_branch=default&code_branch=default", "code_branch=" + strings.Repeat("A", 32), "code_branch=default&revision=deadbeef", "code_branch=default&revision=" + strings.Repeat("a", 64) + "&revision=" + strings.Repeat("a", 64)} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/?"+q, nil)
		if v, ok := (&Server{}).publicCodeHTTP(rec, req, "", &repository{}); ok || v != nil || rec.Code != 422 {
			t.Fatalf("%s: %d", q, rec.Code)
		}
	}
}

func TestOfficialPublicCodeHTTPSharedProjection(t *testing.T) {
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	mux := http.NewServeMux()
	probe := &usageNativeProbe{CLI: cli}
	tokens := &usageProbeTokens{actor: seed.OwnerID}
	server := RegisterWithOptions(mux, db, testUserID, probe, Options{Root: f.root, Configuration: testPreviewManager(t, previewplugins.Raster), Tokens: tokens, ServiceContext: t.Context(), ManagedPublicCode: true, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	created := request(t, mux, "POST", "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, map[string]string{"slug": "native-merge", "visibility": "public"})
	if created.Code != 201 {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	repo := decode[repositoryResponse](t, created)
	var storage, native string
	if err := db.QueryRow("SELECT storage_id,lore_repository_id FROM repositories WHERE id=?", repo.ID).Scan(&storage, &native); err != nil {
		t.Fatal(err)
	}
	tokens.repository, tokens.native = repo.ID, native
	root := "/api/v1/repos/" + repo.ID + "/"
	for _, tc := range []struct{ suffix, want string }{
		{"branch-catalog?code_branch=default", `"unborn":true`}, {"tree?code_branch=default", `"entries":[]`},
		{"history?code_branch=default", `"entries":[]`},
	} {
		rec := request(t, mux, "GET", root+tc.suffix, "", nil)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("unborn %s: %d %s", tc.suffix, rec.Code, rec.Body)
		}
	}
	workspace := filepath.Join(f.root, storage)
	// Lore's branch list is appropriate for discovering branch IDs, not for
	// certifying a push: a remote list can still show a previously unborn tip.
	// Pin the native default before writing and check that every push really
	// publishes the distinct revision made in this checkout.
	branch := verifiedArchiveDefault(parseLoreEvents(f.run(workspace, "--remote", "repository", "info")), native)
	if !fullMergeHash(branch, 32) {
		t.Fatal("fixture has no verified native default branch")
	}
	var revision string
	commit := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(workspace, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		f.run(workspace, "--offline", "stage", "--", name)
		result := f.run(workspace, "--offline", "commit", "--", "change "+name)
		local := f.get(workspace, "main", false)
		if local.ID != branch || local.Latest == revision {
			t.Fatalf("%s did not create a distinct local commit on %s: %+v; %s", name, branch, local, result)
		}
		pushed := f.run(workspace, "push", branch)
		raw := f.run(workspace, "--remote", "branch", "info", branch)
		tip, err := confirmedBranchTip(parseLoreEvents(raw), branch)
		if err != nil || tip.Revision != local.Latest {
			t.Fatalf("%s push did not publish local commit %s: %v\n%s\n%s", name, local.Latest, err, pushed, raw)
		}
		revision = tip.Revision
	}
	commit("README.md", "root contents")
	if err := os.MkdirAll(filepath.Join(workspace, "docs", "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	commit("docs/nested/README.md", "folder contents")

	var picture bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.NoCompression}
	if err := encoder.Encode(&picture, image.NewNRGBA(image.Rect(0, 0, 1024, 1024))); err != nil {
		t.Fatal(err)
	}
	if picture.Len() <= publicCodeMaxItemBytes || picture.Len() > maxRasterPreviewBytes {
		t.Fatal("fixture is not above normal cache item size")
	}
	commit("diagram.png", picture.String())
	server.publicCode.invalidate(branchUpdateKey{native: native, branch: branch})
	for _, tc := range []struct{ suffix, want string }{
		{"branch-catalog?code_branch=default", `"default_id":"` + branch + `"`},
		{"tree?code_branch=default", `"verified_revision":"` + revision + `"`},
		{"tree?code_branch=default&path=docs/nested", "docs/nested/README.md"},
		{"readme?code_branch=default", "root contents"}, {"readme?code_branch=default&path=docs/nested", "folder contents"},
		{"file?code_branch=default&path=docs/nested/README.md", "folder contents"},
		{"raw?code_branch=default&path=docs/nested/README.md", "folder contents"}, {"history?code_branch=default&limit=1", "diagram.png"},
	} {
		t.Run(strings.Split(tc.suffix, "?")[0], func(t *testing.T) {
			first := request(t, mux, "GET", root+tc.suffix, "", nil)
			if first.Code != 200 || !strings.Contains(first.Body.String(), tc.want) {
				t.Fatalf("guest %s: %d %s", tc.suffix, first.Code, first.Body)
			}
			second := request(t, mux, "GET", root+tc.suffix, seed.OwnerID, nil)
			if second.Code != 200 || first.Body.String() != second.Body.String() {
				t.Fatalf("guest != owner: %d %s %s", second.Code, first.Body, second.Body)
			}
			if first.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("public data was not marked private/no-store")
			}
		})
	}
	previewPath := root + "raw?code_branch=default&preview=markdown&path=diagram.png&revision=" + revision
	for _, user := range []string{"", seed.OwnerID} {
		rec := request(t, mux, "GET", previewPath, user, nil)
		if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), picture.Bytes()) {
			t.Fatalf("large inline image: %d (%d bytes)", rec.Code, rec.Body.Len())
		}
	}
	stages := 0
	for _, call := range probe.calls {
		if strings.Contains(call, "file write --path=diagram.png") {
			stages++
		}
	}
	if stages != 1 {
		t.Fatalf("native large image stages=%d, expected a single fill", stages)
	}
	for _, tc := range []struct {
		suffix string
		code   int
	}{
		{"readme?code_branch=default&path=docs", 404}, {"tree?code_branch=default&revision=" + strings.Repeat("c", 64), 409},
	} {
		rec := request(t, mux, "GET", root+tc.suffix, "", nil)
		if rec.Code != tc.code {
			t.Fatalf("%s => %d %s", tc.suffix, rec.Code, rec.Body)
		}
	}
	if _, err := db.Exec("UPDATE repositories SET visibility='private' WHERE id=?", repo.ID); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"", seed.OwnerID} {
		rec := request(t, mux, "GET", root+"raw?code_branch=default&path=README.md", user, nil)
		if rec.Code != 404 {
			t.Fatalf("cached private route => %d %s", rec.Code, rec.Body)
		}
	}
}

func TestPublicCodeRefusesOversizedAutomaticMaterialization(t *testing.T) {
	_, err := (&Server{}).publicCodePrefix(t.Context(), nil, publicCodeNode{Path: "README.md", Regular: true, Size: maxRasterPreviewBytes + 1})
	if e := normalizeError(err); e.status != 413 {
		t.Fatalf("oversize result: %v", err)
	}
}
