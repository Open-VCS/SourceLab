package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/listpage"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/google/uuid"
)

func TestWorkbenchBranchesUsesNativeReadableBranchRows(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storage := insertActiveRepository(t, db, seed, "private")
	path := "/api/v1/repos/" + repoID + "/branches"
	root := t.TempDir()
	sha := strings.Repeat("a", 64)
	branchEvent := func(id, name, category, revision string, archived, current bool) string {
		return fmt.Sprintf(`{"tagName":"branchListEntry","data":{"location":"local","id":%q,"name":%q,"category":%q,"latest":%q,"archived":%t,"isCurrent":%t}}`, id, name, category, revision, archived, current)
	}
	failLore := false
	cli := &fakeCLI{run: func(_ context.Context, dir string, offline bool, args []string) (string, error) {
		if dir != filepath.Join(root, storage) || !offline || strings.Join(args, " ") != "--json branch list" {
			t.Fatalf("unexpected branch list invocation: %q %t %v", dir, offline, args)
		}
		if failLore {
			return "", errors.New("private daemon diagnostic")
		}
		return strings.Join([]string{
			`{"tagName":"branchListBegin","data":{"location":"local"}}`,
			branchEvent(strings.Repeat("b", 32), "alpha", "topic", sha, false, false),
			branchEvent(strings.Repeat("c", 32), "main", "", sha, false, true),
			branchEvent(strings.Repeat("d", 32), "aardvark", "", sha, false, false),
			branchEvent(strings.Repeat("e", 32), "old", "", sha, true, false),
			branchEvent(strings.Repeat("f", 32), "uncommitted", "", strings.Repeat("0", 64), false, false),
			branchEvent("", "missing-id", "", sha, false, false),
			branchEvent(strings.Repeat("1", 32), "bad-revision", "", "-flag", false, false),
			`{"tagName":"branchListEnd","data":{"location":"local","count":7}}`,
			`{"tagName":"complete","data":{"status":0}}`,
		}, "\n"), nil
	}}
	mux := newTestMux(t, db, cli, root)
	for _, who := range []string{"", seed.OutsiderID} {
		rec := request(t, mux, http.MethodGet, path, who, nil)
		if rec.Code != http.StatusNotFound || len(cli.calls) != 0 {
			t.Fatalf("private branches reached Lore: %d %s, calls=%v", rec.Code, rec.Body, cli.calls)
		}
	}
	rec := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("branches response: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	got := decode[struct {
		Branches []workbenchBranch `json:"branches"`
	}](t, rec).Branches
	if len(got) != 3 || got[0] != (workbenchBranch{ID: strings.Repeat("c", 32), Name: "main", Revision: sha, Current: true}) ||
		got[1].Name != "aardvark" || got[2].Name != "alpha" || got[2].Category != "topic" {
		t.Fatalf("wrong branch results: %+v", got)
	}
	failLore = true
	rec = request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "private daemon") {
		t.Fatalf("unhealthy Lore response: %d %s", rec.Code, rec.Body)
	}
}

type workbenchCappedCLI struct {
	*fakeCLI
	limit int
}

func (f *workbenchCappedCLI) RunLimited(ctx context.Context, dir string, offline bool, limit int, args ...string) (string, error) {
	f.limit = limit
	return f.Run(ctx, dir, offline, args...)
}

func TestWorkbenchFindFilesMatchesLiteralPathsAndCapsResults(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storage := insertActiveRepository(t, db, seed, "private")
	root := t.TempDir()
	path := "/api/v1/repos/" + repoID + "/find-files"
	revision := strings.Repeat("b", 64)
	var events []string
	add := func(name, data string) {
		events = append(events, fmt.Sprintf(`{"tagName":"repositoryStateDumpNode","data":{"name":%q,"typeData":%q}}`, name, data))
	}
	add("engine/render/", "child 1")
	add("Engine/Render/Main_%.cs", "addr 123")
	add("Engine/Render/Main_%.cs", "addr duplicate")
	add("Engine/Render/Main-X.cs", "addr 999")
	add("../Main_%.cs", "addr 456")
	add("c\\Main_%.cs", "addr 456")
	for i := range 101 {
		add(fmt.Sprintf("engine/render/File%03d_%%.cs", i), "addr 456")
	}
	events = append(events, `{"tagName":"repositoryDumpEnd","data":{}}`, `{"tagName":"complete","data":{"status":0}}`)
	oversize := false
	cli := &workbenchCappedCLI{fakeCLI: &fakeCLI{run: func(_ context.Context, dir string, offline bool, args []string) (string, error) {
		if dir != filepath.Join(root, storage) || !offline || strings.Join(args, " ") != "--json repository dump --revision "+revision {
			t.Fatalf("unexpected dump invocation: %q %t %v", dir, offline, args)
		}
		if oversize {
			return "", lore.ErrOutputLimit
		}
		return strings.Join(events, "\n"), nil
	}}}
	mux := newTestMux(t, db, cli, root)
	query := func(q string) string {
		return path + "?q=" + url.QueryEscape(q) + "&revision=" + revision
	}
	if rec := request(t, mux, http.MethodGet, query("eNgInE/ReNdEr/MaIn_%"), seed.OutsiderID, nil); rec.Code != 404 || len(cli.calls) != 0 {
		t.Fatalf("private file search accessed Lore: %d %s", rec.Code, rec.Body)
	}
	for _, invalid := range []string{path + "?q=+", query(strings.Repeat("x", 129)), path + "?q=main&revision=--remote", path + "?q=main&revision=" + strings.Repeat("a", 65)} {
		if rec := request(t, mux, http.MethodGet, invalid, seed.OwnerID, nil); rec.Code != 422 || len(cli.calls) != 0 {
			t.Fatalf("invalid search accessed Lore: %s: %d %s", invalid, rec.Code, rec.Body)
		}
	}
	type response struct {
		Items     []treeEntryResponse
		Truncated bool
	}
	rec := request(t, mux, http.MethodGet, query("eNgInE/ReNdEr/MaIn_%"), seed.OwnerID, nil)
	one := decode[response](t, rec)
	if rec.Code != 200 || one.Truncated || len(one.Items) != 1 || one.Items[0] != (treeEntryResponse{Path: "Engine/Render/Main_%.cs", Kind: "file"}) {
		t.Fatalf("literal matching failed: %d %+v", rec.Code, one)
	}
	rec = request(t, mux, http.MethodGet, query("_%"), seed.OwnerID, nil)
	many := decode[response](t, rec)
	if rec.Code != 200 || !many.Truncated || len(many.Items) != 100 || many.Items[99].Path != "engine/render/File098_%.cs" {
		t.Fatalf("result limit failed: %d, truncated=%t, %d files", rec.Code, many.Truncated, len(many.Items))
	}
	rec = request(t, mux, http.MethodGet, query("unmatched-query"), seed.OwnerID, nil)
	if got := decode[response](t, rec); rec.Code != 200 || got.Items == nil || len(got.Items) != 0 || got.Truncated {
		t.Fatalf("unexpected empty result: %d %+v", rec.Code, got)
	}
	if cli.limit <= 0 || cli.limit > 16<<20 {
		t.Fatalf("CLI output limit not bounded: %d", cli.limit)
	}
	oversize = true
	rec = request(t, mux, http.MethodGet, query("file"), seed.OwnerID, nil)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize dump: %d %s", rec.Code, rec.Body)
	}
}

func TestWorkbenchRepositoryStarsRespectViewAccess(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	private, _ := insertActiveRepository(t, db, seed, "private")
	public, _ := insertActiveRepository(t, db, seed, "public")
	if _, err := db.Exec("ALTER TABLE user_work_stars ADD COLUMN user_id TEXT NOT NULL DEFAULT ''"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO user_work_stars (repository_id,user_id) VALUES (?,?),(?,?),(?,?)", public, seed.OwnerID, public, seed.OutsiderID, private, seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	mux := newTestMux(t, db, nil, t.TempDir())
	type stars struct {
		Starred bool
		Count   int
	}
	for _, tc := range []struct {
		repo, user string
		status     int
		want       stars
	}{
		{public, seed.OwnerID, 200, stars{true, 2}},
		{public, seed.OutsiderID, 200, stars{true, 2}},
		{public, "", 200, stars{false, 2}},
		{private, seed.OwnerID, 200, stars{true, 1}},
		{private, seed.OutsiderID, 404, stars{}},
		{private, "", 404, stars{}},
		{"not-a-repo-id", seed.OwnerID, 422, stars{}},
	} {
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+tc.repo+"/star", tc.user, nil)
		if rec.Code != tc.status {
			t.Fatalf("stars: %d want %d: %s", rec.Code, tc.status, rec.Body)
		}
		if tc.status == 200 && decode[stars](t, rec) != tc.want {
			t.Fatalf("wrong star count/status: %s", rec.Body)
		}
	}
}

func TestWorkbenchPullsAreRepositoryScopedGatedAndPaginated(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	private, _ := insertActiveRepository(t, db, seed, "private")
	public, _ := insertActiveRepository(t, db, seed, "public")
	disabled, _ := insertActiveRepository(t, db, seed, "public")
	if _, err := db.Exec("UPDATE repositories SET pulls_enabled=FALSE WHERE id=?", disabled); err != nil {
		t.Fatal(err)
	}
	const stamp = "2026-12-07T15:00:00Z"
	insert := func(repo, id, title, state string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO pull_requests
			(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
			VALUES (?,?,?,?,'secret pull description',?,'topic/main','main',?,?)`, id, repo, seed.OwnerID, title, state, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 26 {
		insert(private, fmt.Sprintf("pull-%02d", i), "Private pull", "open")
	}
	publicPull := uuid.NewString()
	insert(private, "z-closed", "Closed without merge", "closed")
	insert(private, "z-merged", "Merged pull", "merged")
	if _, err := db.Exec("UPDATE pull_requests SET draft=TRUE WHERE id=? AND repository_id=?", "pull-00", private); err != nil {
		t.Fatal(err)
	}
	insert(public, publicPull, "Public pull", "merged")
	insert(disabled, uuid.NewString(), "Disabled pull", "open")
	root := t.TempDir()
	config, err := instanceconfig.Open(filepath.Join(root, "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, nil, Options{Root: root, Configuration: config})
	type response struct {
		listpage.Result[workbenchPull]
		Next *int `json:"next_offset"`
	}
	get := func(repo, user, query string, status int) response {
		t.Helper()
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repo+"/pulls"+query, user, nil)
		if rec.Code != status || strings.Contains(rec.Body.String(), "secret pull description") || (status != 200 && strings.Contains(rec.Body.String(), `"total"`)) {
			t.Fatalf("pull list: %d want %d: %s", rec.Code, status, rec.Body)
		}
		if status == 200 {
			return decode[response](t, rec)
		}
		return response{}
	}
	get(private, seed.OutsiderID, "?state=open", 404)
	get(private, "", "", 404)
	get(disabled, "", "", 404)
	get(disabled, seed.OwnerID, "", 404)
	get(public, seed.OwnerID, "?offset=-1", 400)
	get(public, seed.OwnerID, "?offset=10001", 400)
	pub := get(public, "", "", 200)
	signed := get(public, seed.OutsiderID, "", 200)
	if len(pub.Items) != 1 || len(signed.Items) != 1 || pub.Items[0] != signed.Items[0] {
		t.Fatalf("guest and member public rows differ: %+v %+v", pub, signed)
	}
	var owner, slug string
	if err := db.QueryRow("SELECT u.username, r.slug FROM users u JOIN repositories r ON r.owner_id=u.id WHERE r.id=?", public).Scan(&owner, &slug); err != nil {
		t.Fatal(err)
	}
	if len(pub.Items) != 1 || pub.Next != nil || pub.Items[0] != (workbenchPull{
		ID: publicPull, Title: "Public pull", State: "merged", SourceBranch: "topic/main", TargetBranch: "main", UpdatedAt: stamp, Href: "/" + owner + "/" + slug + "/pulls/" + publicPull,
	}) {
		t.Fatalf("public repo scope/shape: %+v", pub)
	}
	get(public, seed.OwnerID, "?state=unknown", 400)
	merged := get(private, seed.OwnerID, "?state=merged", 200)
	if len(merged.Items) != 1 || merged.Items[0].ID != "z-merged" || merged.Items[0].State != "merged" || merged.Next != nil {
		t.Fatalf("invalid merged page: %+v", merged)
	}
	closed := get(private, seed.OwnerID, "?state=closed", 200)
	if len(closed.Items) != 2 || closed.Items[0].State != "closed" || closed.Items[1].State != "merged" || closed.Next != nil {
		t.Fatalf("invalid closed page: %+v", closed)
	}
	closedOffset := get(private, seed.OwnerID, "?state=closed&offset=1", 200)
	if len(closedOffset.Items) != 1 || closedOffset.Items[0].ID != "z-merged" || closedOffset.Next != nil {
		t.Fatalf("closed offset was not scoped to the filtered results: %+v", closedOffset)
	}
	closedEmpty := get(private, seed.OwnerID, "?state=closed&offset=2", 200)
	if closedEmpty.Items == nil || len(closedEmpty.Items) != 0 || closedEmpty.Next != nil {
		t.Fatalf("invalid empty closed page: %+v", closedEmpty)
	}

	numbered := get(private, seed.OwnerID, "?state=open", 200)
	if len(numbered.Items) != 20 || numbered.Total != 26 || numbered.Page != 1 || numbered.PerPage != 20 || numbered.TotalPages != 2 ||
		numbered.Items[0].ID != "pull-00" || !numbered.Items[0].Draft || numbered.Items[19].ID != "pull-19" {
		t.Fatalf("invalid numbered first pull page: %+v", numbered)
	}
	numbered = get(private, seed.OwnerID, "?state=open&page=2&q=private", 200)
	if len(numbered.Items) != 6 || numbered.Total != 26 || numbered.Page != 2 || numbered.TotalPages != 2 ||
		numbered.Items[0].ID != "pull-20" || numbered.Items[5].ID != "pull-25" {
		t.Fatalf("invalid filtered numbered second pull page: %+v", numbered)
	}
	numbered = get(private, seed.OwnerID, "?state=closed&q=merged&page=10000", 200)
	if numbered.Items == nil || len(numbered.Items) != 0 || numbered.Total != 1 || numbered.TotalPages != 1 || numbered.Page != 10000 {
		t.Fatalf("out-of-range page omitted its authorized filtered total: %+v", numbered)
	}
	get(private, seed.OwnerID, "?offset=0&page=1", 400)
	if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.RepositoryWorkItemsPerPageKey: json.RawMessage("5"),
	}); err != nil {
		t.Fatal(err)
	}
	numbered = get(private, seed.OwnerID, "?state=open&page=2", 200)
	if len(numbered.Items) != 5 || numbered.Total != 26 || numbered.Page != 2 || numbered.PerPage != 5 || numbered.TotalPages != 6 ||
		numbered.Items[0].ID != "pull-05" {
		t.Fatalf("live page setting not reflected: %+v", numbered)
	}
	first := get(private, seed.OwnerID, "?state=open&offset=0", 200)
	if len(first.Items) != 25 || first.Items[0].ID != "pull-00" || !first.Items[0].Draft || first.Items[24].ID != "pull-24" || first.Next == nil || *first.Next != 25 {
		t.Fatalf("invalid first pull page: %+v", first)
	}
	second := get(private, seed.OwnerID, "?state=open&offset=25", 200)
	if len(second.Items) != 1 || second.Items[0].ID != "pull-25" || second.Next != nil {
		t.Fatalf("invalid second pull page: %+v", second)
	}
	empty := get(private, seed.OwnerID, "?state=open&offset=26", 200)
	if empty.Items == nil || len(empty.Items) != 0 || empty.Next != nil {
		t.Fatalf("empty pull page shape: %+v", empty)
	}
}

func TestScopedNativeTreePath(t *testing.T) {
	for _, row := range []struct{ parent, emitted, expected string }{
		{"", "Engine", "Engine"},
		{"Engine", "Engine/Source", "Engine/Source"},
		{"Engine/Source", "Source/Renderer", "Engine/Source/Renderer"},
		{"Engine/Source", "Engine/Source/Renderer", "Engine/Source/Renderer"},
		{"Engine/Source", "Other/Renderer", "Other/Renderer"},
		{"Engine/Source", "Source/../Other", "Engine/Source/../Other"},
	} {
		if got := scopedTreePath(row.parent, row.emitted); got != row.expected {
			t.Errorf("scope %q emitted %q normalized to %q, want %q", row.parent, row.emitted, got, row.expected)
		}
	}
}
