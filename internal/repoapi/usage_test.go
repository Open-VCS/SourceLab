package repoapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func newUsageTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

const usageRevision = "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
const usageBranchID = "cdef0123456789abcdef0123456789ab"

func usageDump(revision string, nodes ...string) string {
	var lines []string
	lines = append(lines, fmt.Sprintf(`{"tagName":"repositoryDumpBegin","data":{"revision":%q}}`, revision))
	for _, node := range nodes {
		lines = append(lines, `{"tagName":"repositoryStateDumpNode","data":`+node+`}`)
	}
	lines = append(lines, `{"tagName":"repositoryDumpEnd","data":{}}`)
	return strings.Join(lines, "\n")
}

func TestParseRepositoryUsage(t *testing.T) {
	var nodes []string
	for index := 1; index <= 7; index++ {
		nodes = append(nodes, fmt.Sprintf(`{"name":"folder%d/","typeData":"child 1","size":999}`, index),
			fmt.Sprintf(`{"name":"folder%d/file","typeData":"addr content","size":%d,"mode":33188}`, index, index))
	}
	nodes = append(nodes, `{"name":"root.txt","typeData":"addr content","size":100}`,
		`{"name":"linked-file","typeData":"addr content","size":999,"flags":2}`,
		`{"name":"symbolic-link","typeData":"addr content","size":999,"mode":40960}`)
	result, err := parseRepositoryUsage(parseLoreEvents(usageDump(usageRevision, nodes...)), usageRevision)
	if err != nil || result.Bytes != 128 || result.Files != 8 ||
		result.ExcludedEntries != 2 || len(result.Groups) != maxUsageGroups {
		t.Fatalf("result = %+v, error = %v", result, err)
	}
	if root := result.Groups[0]; root != (repositoryUsageGroup{Kind: "root", Bytes: 100, Files: 1}) {
		t.Fatalf("root = %+v", root)
	}
	if folder := result.Groups[1]; folder != (repositoryUsageGroup{Kind: "directory", Name: "folder7", Bytes: 7, Files: 1}) {
		t.Fatalf("folder = %+v", folder)
	}
	if other := result.Groups[len(result.Groups)-1]; other != (repositoryUsageGroup{Kind: "other", Bytes: 6, Files: 3}) {
		t.Fatalf("other = %+v", other)
	}
	empty, err := parseRepositoryUsage(parseLoreEvents(usageDump(usageRevision)), usageRevision)
	if err != nil || empty.Bytes != 0 || empty.Groups == nil || len(empty.Groups) != 0 {
		t.Fatalf("empty = %+v, error = %v", empty, err)
	}
}

func TestRepositoryUsageTypeAggregation(t *testing.T) {
	nodes := []string{
		`{"name":"Content/Foo.TXT","typeData":"addr content","size":10}`,
		`{"name":"readme.txt","typeData":"addr content","size":15}`,
		`{"name":"Content/.gitignore","typeData":"addr content","size":3}`,
		`{"name":"Content/final.","typeData":"addr content","size":0}`,
		`{"name":"README","typeData":"addr content","size":6}`,
		`{"name":"Content/.config.JSON","typeData":"addr content","size":10}`,
		`{"name":"Content/source.tar.GZ","typeData":"addr content","size":1000}`,
		`{"name":"Content/a.A","typeData":"addr content","size":10}`,
		`{"name":"folder.with.dot/file","typeData":"addr content","size":2}`,
		`{"name":"Content/link.ZIP","typeData":"addr content","size":999,"flags":2}`,
		`{"name":"symbolic.GZ","typeData":"addr content","size":999,"mode":40960}`,
	}
	report, err := parseRepositoryUsage(parseLoreEvents(usageDump(usageRevision, nodes...)), usageRevision)
	if err != nil || report.Files != 9 || report.Bytes != 1056 || report.ExcludedEntries != 2 {
		t.Fatalf("report = %+v, error = %v", report, err)
	}
	want := []repositoryUsageType{
		{Extension: ".gz", Files: 1, Bytes: 1000},
		{Extension: ".txt", Files: 2, Bytes: 25},
		{Extension: "", Files: 4, Bytes: 11},
		{Extension: ".a", Files: 1, Bytes: 10},
		{Extension: ".json", Files: 1, Bytes: 10},
	}
	if !slices.Equal(report.types, want) {
		t.Fatalf("types = %+v, want %+v", report.types, want)
	}
}

func TestRepositoryUsageMeasurementRetention(t *testing.T) {
	var measurements repositoryUsageMeasurements
	now := time.Now()
	first := measurements.add("first", repositoryUsageResponse{}, now)
	if _, ok := measurements.get("other", first.id, now); ok {
		t.Fatal("measurement escaped its repository")
	}
	for i := 0; i < maxUsageMeasurements-1; i++ {
		measurements.add("another", repositoryUsageResponse{}, now)
	}
	if len(measurements.recent) != maxUsageMeasurements {
		t.Fatalf("unexpected cache size: %d", len(measurements.recent))
	}
	if _, ok := measurements.get("first", first.id, now); !ok {
		t.Fatal("removed a measurement early")
	}
	measurements.add("latest", repositoryUsageResponse{}, now)
	if _, ok := measurements.get("first", first.id, now); ok {
		t.Fatal("old measurement survived eviction")
	}
	measurements.get("first", first.id, now.Add(usageMeasurementTTL))
	if len(measurements.recent) != 0 {
		t.Fatal("expired measurements were retained")
	}
}

func TestParseRepositoryUsageRejectsInexactTree(t *testing.T) {
	for _, bad := range []struct{ name, output string }{
		{"wrong-pin", usageDump(strings.Repeat("a", 64))},
		{"truncated", strings.Split(usageDump(usageRevision), "\n")[0]},
		{"missing-size", usageDump(usageRevision, `{"name":"a","typeData":"addr hash"}`)},
		{"unknown", usageDump(usageRevision, `{"name":"a","typeData":"unknown","size":0}`)},
		{"duplicates", usageDump(usageRevision, `{"name":"a","typeData":"addr hash","size":1}`, `{"name":"a","typeData":"addr hash","size":1}`)},
		{"overflow", usageDump(usageRevision, `{"name":"a","typeData":"addr hash","size":9007199254740991}`, `{"name":"b","typeData":"addr hash","size":1}`)},
	} {
		t.Run(bad.name, func(t *testing.T) {
			if _, err := parseRepositoryUsage(parseLoreEvents(bad.output), usageRevision); err == nil {
				t.Fatal("accepted unverified tree usage")
			}
		})
	}
}

func TestRepositoryUsagePermissionAndFreshMeasurement(t *testing.T) {
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "usage-test", "public")
	root := t.TempDir()
	scans := 0
	cli := &remoteCLI{runHook: func(_ string, args []string) (string, bool) {
		switch strings.Join(args[1:], " ") {
		case "--remote repository info":
			return fmt.Sprintf(`{"tagName":"repositoryData","data":{"defaultBranch":%q}}`, usageBranchID), true
		case "--remote branch info " + usageBranchID:
			return fmt.Sprintf(`{"tagName":"branchInfo","data":{"id":%q,"name":"main","latestRemote":%q}}`, usageBranchID, usageRevision), true
		case "--remote repository dump --revision " + usageBranchID + "@" + usageRevision:
			scans++
			return usageDump(usageRevision, fmt.Sprintf(`{"name":"file","typeData":"addr content","size":%d}`, scans)), true
		default:
			t.Errorf("unexpected CLI calls: %v", args)
			return "", true
		}
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: root, RemoteBaseURL: "lore://127.0.0.1:41337"})
	path := "/api/v1/repos/" + repoID + "/usage"
	privateID, _ := insertRepositoryWithSlug(t, db, seed, "private-usage-test", "private")
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+privateID+"/usage", seed.OutsiderID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("private outsider status = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, path, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out status = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, path, seed.OutsiderID, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider status = %d", rec.Code)
	}
	for scan := 1; scan <= 2; scan++ {
		rec := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("scan %d: status = %d, body = %s, headers = %v", scan, rec.Code, rec.Body, rec.Header())
		}
		usage := decode[repositoryUsageResponse](t, rec)
		if usage.Files != 1 || usage.Bytes != uint64(scan) || usage.MeasuredAt == "" || usage.Branch != "main" {
			t.Fatalf("scan %d = %+v", scan, usage)
		}
	}
}

func TestRepositoryUsageFileTypePagesReuseOneMeasurement(t *testing.T) {
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "category-pages", "public")
	otherRepo, _ := insertRepositoryWithSlug(t, db, seed, "other-category-pages", "public")
	scans := 0
	cli := &remoteCLI{runHook: func(_ string, args []string) (string, bool) {
		switch strings.Join(args[1:], " ") {
		case "--remote repository info":
			return fmt.Sprintf(`{"tagName":"repositoryData","data":{"defaultBranch":%q}}`, usageBranchID), true
		case "--remote branch info " + usageBranchID:
			return fmt.Sprintf(`{"tagName":"branchInfo","data":{"id":%q,"name":"main","latestRemote":%q}}`, usageBranchID, usageRevision), true
		case "--remote repository dump --revision " + usageBranchID + "@" + usageRevision:
			scans++
			var nodes []string
			for i := 0; i < usageTypesPageSize+2; i++ {
				nodes = append(nodes, fmt.Sprintf(`{"name":"Content/file.type%02d","typeData":"addr content","size":%d}`, i, scans))
			}
			return usageDump(usageRevision, nodes...), true
		default:
			t.Errorf("unexpected CLI calls: %v", args)
			return "", true
		}
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{Root: t.TempDir(), RemoteBaseURL: "lore://127.0.0.1:41337"})
	path := "/api/v1/repos/" + repoID + "/usage"
	get := func(path, actor string, wanted int) *httptest.ResponseRecorder {
		t.Helper()
		rec := request(t, mux, http.MethodGet, path, actor, nil)
		if rec.Code != wanted {
			t.Fatalf("get %s = %d, want %d; %s", path, rec.Code, wanted, rec.Body)
		}
		return rec
	}
	first := decode[repositoryUsageResponse](t, get(path, seed.OwnerID, 200))
	paging := "?measurement=" + first.FileTypes.MeasurementID
	if first.FileTypes.Page != 1 || first.FileTypes.Pages != 2 || first.FileTypes.Total != 22 ||
		len(first.FileTypes.Groups) != usageTypesPageSize {
		t.Fatalf("first page = %+v", first.FileTypes)
	}
	get(path+paging+"&page=2", seed.OutsiderID, 403)
	get("/api/v1/repos/"+otherRepo+"/usage"+paging+"&page=2", seed.OwnerID, 404)
	get(path+"?measurement="+uuid.NewString()+"&page=2", seed.OwnerID, 404)
	get(path+"?measurement=invalid&page=2", seed.OwnerID, 422)
	get(path+"?page=2", seed.OwnerID, 422)
	get(path+paging+"&page=3", seed.OwnerID, 422)
	// Recalculate gets a fresh scan without replacing the in-progress
	// measurement used by another open page.
	fresh := decode[repositoryUsageResponse](t, get(path, seed.OwnerID, 200))
	rec := get(path+paging+"&page=2", seed.OwnerID, 200)
	second := decode[repositoryUsageResponse](t, rec)
	if scans != 2 || second.FileTypes.Page != 2 || len(second.FileTypes.Groups) != 2 ||
		second.Revision != first.Revision || second.MeasuredAt != first.MeasuredAt ||
		second.Bytes != first.Bytes || fresh.Bytes == first.Bytes ||
		second.FileTypes.Groups[0].Extension != ".type20" || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("first=%+v fresh=%+v second=%+v; scanned %d times", first, fresh, second, scans)
	}
}

type usageNativeProbe struct {
	lore.CLI
	calls []string
}

func (p *usageNativeProbe) RunLimitedWithAccessToken(ctx context.Context, dir, token string, limit int, args ...string) (string, error) {
	if token != "fixture-scoped-token" || limit != maxCompareOutputBytes {
		return "", fmt.Errorf("unexpected fixture token or CLI limit")
	}
	p.calls = append(p.calls, strings.Join(args[3:], " "))
	// The stock daemon in this fixture runs without auth. Production uses
	// the exact scoped credential, separately exercised by loreauth tests.
	return p.CLI.RunLimited(ctx, dir, false, limit, args...)
}

type usageProbeTokens struct {
	actor, repository, native string
	issued, released          bool
}

func (p *usageProbeTokens) LoreAccessToken(context.Context, string) (string, error) {
	return "", nil
}
func (p *usageProbeTokens) LoreBranchReadToken(_ context.Context, actor, repo, native string) (string, func(), error) {
	if actor != p.actor || repo != p.repository || native != p.native {
		return "", nil, fmt.Errorf("incorrect usage credential scope")
	}
	p.issued = true
	return "fixture-scoped-token", func() { p.released = true }, nil
}

func TestOfficialRemoteRepositoryUsageFollowsNativePush(t *testing.T) {
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	probe, tokens := &usageNativeProbe{CLI: cli}, &usageProbeTokens{actor: seed.OwnerID}
	server := RegisterWithOptions(mux, db, testUserID, probe, Options{
		Tokens: tokens, Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	rec := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
		map[string]string{"slug": "native-merge", "visibility": "private"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body)
	}
	repo := decode[repositoryResponse](t, rec)
	path := "/api/v1/repos/" + repo.ID + "/usage"
	read := func() repositoryUsageResponse {
		rec := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("usage = %d, body = %s", rec.Code, rec.Body)
		}
		return decode[repositoryUsageResponse](t, rec)
	}
	if rec := request(t, mux, http.MethodGet, path, seed.OwnerID, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("empty remote has no pinned revision: %d %s", rec.Code, rec.Body)
	}
	// An empty native checkout has no branch tip yet. Seed the server's
	// own workspace before cloning it, as VersionLab does for the first commit.
	var storageID string
	if err := db.QueryRow("SELECT storage_id FROM repositories WHERE id = ?", repo.ID).Scan(&storageID); err != nil {
		t.Fatal(err)
	}
	f.commit(filepath.Join(f.root, storageID), "README.md", "Native baseline")
	var nativeID string
	if err := db.QueryRow("SELECT lore_repository_id FROM repositories WHERE id = ?", repo.ID).Scan(&nativeID); err != nil {
		t.Fatal(err)
	}
	tokens.repository, tokens.native = repo.ID, nativeID
	server.observeOneRepositoryUsage(t.Context(), time.Now())
	ranking, err := store.ReadRepositoryUsageRanking(t.Context(), db)
	if err != nil || ranking.EligibleCount != 1 || ranking.MeasuredCount != 1 ||
		len(ranking.TopRepositories) != 1 || ranking.TopRepositories[0].LogicalBytes != 15 ||
		!tokens.issued || !tokens.released || len(probe.calls) != 3 {
		t.Fatalf("stock metadata scan did not publish expected rank: %+v %v; native calls: %v", ranking, err, probe.calls)
	}
	before := read()
	client := filepath.Join(f.root, "client")
	f.run(f.root, "clone", f.remoteURL, client)
	if err := os.Mkdir(filepath.Join(client, "Assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.commit(client, "Assets/model.bin", strings.Repeat("a", 4096))
	after := read()
	if after.Revision == before.Revision || after.Branch != before.Branch ||
		after.Files != before.Files+1 || after.Bytes != before.Bytes+4096 {
		t.Fatalf("before = %+v; after = %+v", before, after)
	}
	if after.FileTypes == nil || !slices.Equal(after.FileTypes.Groups, []repositoryUsageType{
		{Extension: ".bin", Files: 1, Bytes: 4096},
		{Extension: ".md", Files: 1, Bytes: before.Bytes},
	}) {
		t.Fatalf("wrong native file types: %+v", after.FileTypes)
	}
	if after.Groups[0] != (repositoryUsageGroup{Kind: "directory", Name: "Assets", Files: 1, Bytes: 4096}) {
		t.Fatalf("wrong measured folder: %+v", after.Groups)
	}
	ranking, err = store.ReadRepositoryUsageRanking(t.Context(), db)
	if err != nil || len(ranking.TopRepositories) != 1 ||
		ranking.TopRepositories[0].LogicalBytes != int64(after.Bytes) {
		t.Fatalf("stored rank did not advance after native push: %+v %v", ranking, err)
	}

}

func TestRepositoryUsageObservationCannotReplaceNewerPinOrUnavailableState(t *testing.T) {
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertRepositoryWithSlug(t, db, seed, "usage-observed-order", "private")
	server := RegisterWithOptions(http.NewServeMux(), db, testUserID, nil, Options{})
	repo, err := server.findRepository(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}

	at := time.Now()
	newer := repositoryUsageResponse{Bytes: 15, Revision: usageRevision}
	older := repositoryUsageResponse{Bytes: 999, Revision: strings.Repeat("a", 64)}
	if err := server.recordRepositoryUsage(t.Context(), repo, newer, usageBranchID, at); err != nil {
		t.Fatal(err)
	}
	if err := server.recordRepositoryUsage(t.Context(), repo, older, usageBranchID, at.Add(-time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE repositories SET provisioning_state = 'failed' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	if err := server.recordRepositoryUsage(t.Context(), repo, older, usageBranchID, at.Add(time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	var bytes int64
	var captured string
	if err := db.QueryRow("SELECT usage_logical_bytes, usage_revision FROM repositories WHERE id = ?", id).Scan(&bytes, &captured); err != nil {
		t.Fatal(err)
	}
	if bytes != int64(newer.Bytes) || captured != newer.Revision {
		t.Fatalf("new snapshot replaced: %d %s", bytes, captured)
	}
	ranking, err := store.ReadRepositoryUsageRanking(t.Context(), db)
	if err != nil || ranking.EligibleCount != 0 || len(ranking.TopRepositories) != 0 {
		t.Fatalf("unavailable repository escaped filter: %+v %v", ranking, err)
	}
}
