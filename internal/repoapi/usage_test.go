package repoapi

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
)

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
	db := newTestDB(t)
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

func TestOfficialRemoteRepositoryUsageFollowsNativePush(t *testing.T) {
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
	// own workspace before cloning it, as SourceLab does for the first commit.
	var storageID string
	if err := db.QueryRow("SELECT storage_id FROM repositories WHERE id = ?", repo.ID).Scan(&storageID); err != nil {
		t.Fatal(err)
	}
	f.commit(filepath.Join(f.root, storageID), "README.md", "Native baseline")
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
	if after.Groups[0] != (repositoryUsageGroup{Kind: "directory", Name: "Assets", Files: 1, Bytes: 4096}) {
		t.Fatalf("wrong measured folder: %+v", after.Groups)
	}
}
