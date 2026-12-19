package repoapi

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
)

func TestPublicCodePathIndexTraversesOnlyOwnedDirectories(t *testing.T) {
	dirs := map[string][]publicCodeNode{
		"":    {{Path: "vendor", Kind: "file"}, {Path: "src", Kind: "dir"}, {Path: "README.md", Kind: "file", Regular: true, Size: 20}},
		"src": {{Path: "src/demo.go", Kind: "file", Regular: true, Size: 5}, {Path: "src/symlink.go", Kind: "file"}},
	}
	got, err := indexPublicCode(t.Context(), "rev", func(_ context.Context, dir string) ([]publicCodeNode, error) {
		v, ok := dirs[dir]
		if !ok {
			t.Fatalf("entered a non-directory: %q", dir)
		}
		return v, nil
	})
	if err != nil || !slices.Equal(got.Files, []string{"README.md", "src/demo.go", "src/symlink.go", "vendor"}) ||
		!slices.Equal(got.Languages.Groups, []languageBytes{{"Go", 5}}) || got.Languages.Bytes != 5 {
		t.Fatalf("%+v %v", got, err)
	}
	_, err = indexPublicCode(t.Context(), "rev", func(context.Context, string) ([]publicCodeNode, error) {
		return make([]publicCodeNode, publicCodeIndexNodes+1), nil
	})
	if !errors.Is(err, errPublicCodeIndexLimit) {
		t.Fatalf("oversized tree returned %v", err)
	}
}

func TestOfficialSharedPublicCodeAdjuncts(t *testing.T) {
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
	server := RegisterWithOptions(mux, db, testUserID, probe, Options{Root: f.root, Tokens: tokens, ServiceContext: t.Context(), ManagedPublicCode: true, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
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
	dir := filepath.Join(f.root, storage)
	if err := os.Mkdir(filepath.Join(dir, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	f.commit(dir, "src/demo.go", "package demo")
	initial := f.get(dir, "main", false).Latest
	f.commit(dir, "README.md", "non-code prose")
	pin := f.get(dir, "main", false)
	base := "/api/v1/repos/" + repo.ID + "/"
	for _, tc := range []struct{ url, want string }{
		{"languages?code_branch=default&revision=" + pin.Latest, `"name":"Go"`},
		{"find-files?code_branch=" + pin.ID + "&q=DEMO", "src/demo.go"},
		{"last-changes?code_branch=default&path=src", initial},
	} {
		t.Run(strings.Split(tc.url, "?")[0], func(t *testing.T) {
			a := request(t, mux, "GET", base+tc.url, "", nil)
			if a.Code != 200 || !strings.Contains(a.Body.String(), tc.want) {
				t.Fatalf("anonymous=%d %s want %q", a.Code, a.Body, tc.want)
			}
			n := len(probe.calls)
			b := request(t, mux, "GET", base+tc.url, seed.OwnerID, nil)
			if b.Code != 200 || a.Body.String() != b.Body.String() || b.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("member=%d %s; guest=%s", b.Code, b.Body, a.Body)
			}
			for _, cmd := range probe.calls[n:] {
				if strings.Contains(cmd, "repository dump") || strings.Contains(cmd, "history") || strings.Contains(cmd, "revision diff") {
					t.Fatalf("cache hit reloaded native contents: %q", cmd)
				}
			}
		})
	}
	t.Run("replay a continuation from either viewer", func(t *testing.T) {
		for i := 0; i < lastChangeBatch+1; i++ {
			f.commit(dir, "README.md", "new prose "+strconv.Itoa(i))
		}
		head := f.get(dir, "main", false)
		server.publicCode.invalidate(branchUpdateKey{native: native, branch: head.ID})
		route := base + "last-changes?code_branch=default&revision=" + head.Latest + "&path=src"
		if stale := request(t, mux, "GET", base+"last-changes?code_branch=default&revision="+pin.Latest, "", nil); stale.Code != 409 {
			t.Fatalf("stale pin returned %d %s", stale.Code, stale.Body)
		}
		sawPage := false
		path := route
		for i := 0; i < 10; i++ {
			a := request(t, mux, "GET", path, "", nil)
			b := request(t, mux, "GET", path, seed.OwnerID, nil)
			if a.Code != 200 || b.Code != 200 || a.Body.String() != b.Body.String() {
				t.Fatalf("page %d: guest %d %s, owner %d %s", i, a.Code, a.Body, b.Code, b.Body)
			}
			result := decode[lastChanges](t, a)
			if result.Complete {
				if !sawPage || len(result.Changes) != 1 || result.Changes[0].Revision != initial {
					t.Fatalf("unexpected final page: %+v", result)
				}
				return
			}
			if result.Cursor == "" || len(result.Changes) != 0 {
				t.Fatalf("unexpected intermediate page: %+v", result)
			}
			sawPage = true
			path = route + "&cursor=" + result.Cursor + "&offset=0"
		}
		t.Fatal("scan never reached the original change")
	})
	if _, err := db.Exec("UPDATE repositories SET visibility='private' WHERE id=?", repo.ID); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"languages?code_branch=default", "find-files?code_branch=default&q=demo", "last-changes?code_branch=default&path=src"} {
		for _, actor := range []string{"", seed.OwnerID} {
			if rec := request(t, mux, "GET", base+path, actor, nil); rec.Code != 404 {
				t.Fatalf("withdrawn public route %s returned %d", path, rec.Code)
			}
		}
	}
}
