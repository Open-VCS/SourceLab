package repoapi

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
)

func languageNode(name string, bytes int) string {
	return fmt.Sprintf(`{"name":%q,"typeData":"addr content","size":%d}`, name, bytes)
}

func TestSummarizeLanguages(t *testing.T) {
	events := parseLoreEvents(usageDump(usageRevision,
		languageNode("backend/cmd.GO", 180),
		languageNode("frontend/main.ts", 40),
		languageNode("frontend/demo.tsx", 60),
		languageNode("frontend/Widget.svelte", 40),
		languageNode("script.js", 20),
		languageNode("index.html", 20),
		languageNode("style.css", 10),
		languageNode("Dockerfile", 5),
		languageNode("util.cmake", 1),
		languageNode("readme.md", 10_000),
		languageNode("model.uasset", 10_000),
		languageNode("empty.lua", 0),
		`{"name":"linked.py","typeData":"addr content","size":10000,"flags":2}`,
		`{"name":"symlink.java","typeData":"addr content","size":10000,"mode":40960}`,
	))
	got, err := summarizeLanguages(events, usageRevision)
	if err != nil || got.Bytes != 376 || len(got.Groups) != 7 ||
		got.Groups[0] != (languageBytes{"Go", 180}) ||
		got.Groups[1] != (languageBytes{"TypeScript", 100}) ||
		got.Groups[3] != (languageBytes{"HTML", 20}) ||
		got.Groups[6] != (languageBytes{"Other", 6}) {
		t.Fatalf("got %+v, error %v", got, err)
	}
	if _, err := summarizeLanguages(events[:len(events)-1], usageRevision); err == nil {
		t.Fatal("accepted a truncated tree")
	}
	if _, err := summarizeLanguages(events, strings.Repeat("a", 64)); err == nil {
		t.Fatal("accepted a mismatched revision")
	}
	empty, err := summarizeLanguages(parseLoreEvents(usageDump(usageRevision, languageNode("README.md", 3))), usageRevision)
	if err != nil || empty.Bytes != 0 || empty.Groups == nil || len(empty.Groups) != 0 {
		t.Fatalf("unexpected empty summary: %+v, %v", empty, err)
	}
}

func TestRepositoryLanguagesCacheIsScopedAndAfterReadPermission(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	privateID, _ := insertRepositoryWithSlug(t, db, seed, "lang-private", "private")
	publicID, _ := insertRepositoryWithSlug(t, db, seed, "lang-public", "public")
	root := t.TempDir()
	scans := 0
	cli := &remoteCLI{runHook: func(_ string, args []string) (string, bool) {
		if len(args) < 5 || strings.Join(args[1:4], " ") != "repository dump --revision" {
			t.Errorf("unexpected Lore operation %v", args)
			return "", true
		}
		scans++
		return usageDump(args[4], languageNode("main.go", scans)), true
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: root})
	read := func(id, user, revision string, code int) repositoryLanguages {
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+id+"/languages?revision="+revision, user, nil)
		if rec.Code != code || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("HTTP status = %d, want %d, body = %s", rec.Code, code, rec.Body)
		}
		if code == http.StatusOK {
			return decode[repositoryLanguages](t, rec)
		}
		return repositoryLanguages{}
	}
	read(privateID, seed.OwnerID, "HEAD", http.StatusUnprocessableEntity)
	read(privateID, seed.OutsiderID, usageRevision, http.StatusNotFound)
	if first := read(privateID, seed.OwnerID, usageRevision, http.StatusOK); first.Bytes != 1 {
		t.Fatalf("first = %+v", first)
	}
	read(privateID, seed.OutsiderID, usageRevision, http.StatusNotFound)
	if again := read(privateID, seed.OwnerID, strings.ToUpper(usageRevision), http.StatusOK); again.Bytes != 1 {
		t.Fatalf("again = %+v", again)
	}
	if other := read(publicID, "", usageRevision, http.StatusOK); other.Bytes != 2 {
		t.Fatalf("other repository = %+v", other)
	}
	ref := strings.Repeat("1", 64)
	if second := read(privateID, seed.OwnerID, ref, http.StatusOK); second.Bytes != 3 {
		t.Fatalf("other revision = %+v", second)
	}
	if scans != 3 {
		t.Fatalf("scans = %d", scans)
	}
}

func TestLanguageCacheBound(t *testing.T) {
	cache := &languageCache{}
	oldest := languageCacheKey{"repo", "0"}
	for i := range languageCacheCapacity {
		cache.put(languageCacheKey{"repo", fmt.Sprint(i)}, repositoryLanguages{})
	}
	if _, ok := cache.get(oldest); !ok {
		t.Fatal("oldest result missing before eviction")
	}
	cache.put(languageCacheKey{"repo", "extra"}, repositoryLanguages{})
	if _, ok := cache.get(oldest); !ok {
		t.Fatal("recently accessed result evicted instead of LRU")
	}
	if len(cache.items) != languageCacheCapacity || cache.order.Len() != languageCacheCapacity {
		t.Fatal("cache grew past its capacity")
	}
	if _, ok := cache.get(languageCacheKey{"repo", "1"}); ok {
		t.Fatal("least recently used result was not evicted")
	}
}

func TestOfficialRemoteRepositoryLanguagesUsesSelectedTree(t *testing.T) {
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	db := newTestDB(t)
	seed := seedBase(t, db)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	create := func(slug, visibility string) repositoryResponse {
		rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
			map[string]string{"slug": slug, "visibility": visibility})
		if rec.Code != http.StatusCreated {
			t.Fatalf("create = %d: %s", rec.Code, rec.Body)
		}
		return decode[repositoryResponse](t, rec)
	}
	repo := create("native-merge", "private")
	var storageID string
	if err := db.QueryRow("SELECT storage_id FROM repositories WHERE id = ?", repo.ID).Scan(&storageID); err != nil {
		t.Fatal(err)
	}
	f.commit(filepath.Join(f.root, storageID), "main.go", strings.Repeat("x", 200))
	baseURL := "/api/v1/repos/" + repo.ID
	readTree := func(query string) treeResponse {
		rec := request(t, mux, http.MethodGet, baseURL+"/tree"+query, seed.OwnerID, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("tree = %d: %s", rec.Code, rec.Body)
		}
		tree := decode[treeResponse](t, rec)
		if !fullMergeHash(tree.VerifiedRevision, 64) {
			t.Fatalf("tree returned no immutable revision: %+v", tree)
		}
		return tree
	}
	readLanguages := func(revision string) repositoryLanguages {
		rec := request(t, mux, http.MethodGet, baseURL+"/languages?revision="+revision, seed.OwnerID, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("languages = %d: %s", rec.Code, rec.Body)
		}
		return decode[repositoryLanguages](t, rec)
	}
	main := readTree("").VerifiedRevision
	client := filepath.Join(f.root, "lang-client")
	f.run(f.root, "clone", f.remoteURL, client)
	f.run(client, "branch", "create", "frontend", "--scope", "default")
	f.run(client, "branch", "switch", "frontend")
	f.commit(client, "Card.svelte", strings.Repeat("y", 100))
	selected := f.get(client, "frontend", false).Latest
	if selected == main || readTree("?revision="+selected).VerifiedRevision != selected {
		t.Fatalf("native frontend revision %q not distinct from main %q", selected, main)
	}
	if got := readLanguages(selected); got.Bytes != 300 || len(got.Groups) != 2 || got.Groups[1] != (languageBytes{"Svelte", 100}) {
		t.Fatalf("feature language results = %+v", got)
	}
	if got := readLanguages(main); got.Bytes != 200 || len(got.Groups) != 1 || got.Groups[0] != (languageBytes{"Go", 200}) {
		t.Fatalf("main language results = %+v", got)
	}
	other := create("other-native-repo", "public")
	rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+other.ID+"/languages?revision="+main, seed.OutsiderID, nil)
	if rec.Code == http.StatusOK {
		t.Fatalf("accepted revision from another repository: %s", rec.Body)
	}
}
