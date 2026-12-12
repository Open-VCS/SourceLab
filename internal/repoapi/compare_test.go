package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

// diffFake serves revision comparisons and a one-entry history.
type diffFake struct {
	fakeCLI
	latest    string
	diffCalls []string
}

func (f *diffFake) Run(_ context.Context, _ string, _ bool, args ...string) (string, error) {
	joined := strings.Join(args, " ")
	switch {
	case strings.Contains(joined, "history"):
		return `{"tagName":"revisionHistoryEntry","data":{"revision":"` + f.latest + `","revisionNumber":2}}` + "\n" +
			`{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`, nil
	case strings.Contains(joined, "diff"):
		f.diffCalls = append(f.diffCalls, joined)
		return strings.Join([]string{
			`{"tagName":"fileDiff","data":{"path":"a.txt","patch":"--- a.txt@1\n+++ a.txt@2\n@@ -1,2 +1,2 @@\n-old\n+new\n context\n","action":"keep"}}`,
			`{"tagName":"fileDiff","data":{"path":"blob.bin","patch":"Binary files differ\n","action":"add"}}`,
			`{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`,
		}, "\n"), nil
	default:
		return "", errors.New("unexpected lore args: " + joined)
	}
}

func TestCompareRevisionsReturnsPatchAndStats(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "public")
	fake := &diffFake{latest: latestRevision}
	mux := newTestMux(t, db, fake, t.TempDir())

	rec := request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/compare?base="+olderRevision+"&head="+latestRevision, seed.OwnerID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("compare status = %d, body = %s", rec.Code, rec.Body)
	}
	body := decode[compareResponse](t, rec)
	if body.Base != olderRevision || body.Head != latestRevision {
		t.Fatalf("unexpected revisions: %+v", body)
	}
	if body.FilesChanged != 2 || body.Additions != 1 || body.Deletions != 1 {
		t.Fatalf("unexpected stats: %+v", body)
	}
	if body.Files[0].Path != "a.txt" || body.Files[0].Binary {
		t.Fatalf("unexpected text diff: %+v", body.Files[0])
	}
	if !body.Files[1].Binary || body.Files[1].Action != "add" {
		t.Fatalf("binary file was not flagged: %+v", body.Files[1])
	}
	if len(body.Files[0].ReviewHunks) != 0 {
		t.Fatal("normal comparisons should not add review hunk metadata")
	}
	if len(fake.diffCalls) != 1 || !strings.Contains(fake.diffCalls[0], "--source "+olderRevision) {
		t.Fatalf("diff was not requested with the base revision: %v", fake.diffCalls)
	}
	review := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/compare?base="+olderRevision+"&head="+latestRevision+"&review_hunks=true", seed.OwnerID, nil)
	if review.Code != http.StatusOK {
		t.Fatal(review.Code, review.Body)
	}
	files := decode[compareResponse](t, review).Files
	if len(files[0].ReviewHunks) != 1 || files[0].ReviewHunks[0] != (reviewHunkView{1, 1, 2, 2}) || len(files[1].ReviewHunks) != 0 {
		t.Fatalf("review hunk metadata = %+v", files)
	}

}

func TestCompareDefaultsHeadToLatestAndRejectsBadInput(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "public")
	fake := &diffFake{latest: latestRevision}
	mux := newTestMux(t, db, fake, t.TempDir())

	rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/compare?base="+olderRevision, seed.OwnerID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("compare status = %d, body = %s", rec.Code, rec.Body)
	}
	if body := decode[compareResponse](t, rec); body.Head != latestRevision {
		t.Fatalf("head was not resolved: %+v", body)
	}

	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/compare", seed.OwnerID, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing base = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/compare?base=nope", seed.OwnerID, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid base = %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/compare?base="+olderRevision+"&head="+olderRevision, seed.OwnerID, nil); rec.Code != http.StatusOK {
		t.Fatalf("identical revisions = %d", rec.Code)
	} else if body := decode[compareResponse](t, rec); len(body.Files) != 0 {
		t.Fatalf("identical revisions returned files: %+v", body)
	}
	if len(fake.diffCalls) != 1 {
		t.Fatalf("identical revisions should not run a diff: %v", fake.diffCalls)
	}
}

func TestCompareHidesPrivateRepositoryFromOutsiders(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	fake := &diffFake{latest: latestRevision}
	mux := newTestMux(t, db, fake, t.TempDir())

	rec := request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/compare?base="+olderRevision+"&head="+latestRevision, seed.OutsiderID, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("outsider compare = %d, body = %s", rec.Code, rec.Body)
	}
}

func TestPatchStatsIgnoresFileHeaders(t *testing.T) {
	additions, deletions := patchStats("--- a.txt\n+++ b.txt\n@@ -1 +1 @@\n-old\n+new\n")
	if additions != 1 || deletions != 1 {
		t.Fatalf("patchStats = %d/%d", additions, deletions)
	}
}

func TestReviewFileReusesComparisonIndexAndRechecksRepositoryAccess(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	fake := &diffFake{latest: latestRevision}
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	mux := http.NewServeMux()
	server := RegisterWithOptions(mux, db, testUserID, fake, Options{Root: t.TempDir()})
	url := "/api/v1/repos/" + repoID + "/compare?base=" + base + "&head=" + head + "&review_hunks=true"
	if res := request(t, mux, http.MethodGet, url, seed.OwnerID, nil); res.Code != 200 {
		t.Fatal(res.Code, res.Body)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{{"a.txt", true}, {"blob.bin", true}, {"not-found", false}} {
		got, err := server.VerifyReviewFile(t.Context(), seed.OwnerID, repoID, base, head, tc.path)
		if err != nil || got != tc.want {
			t.Fatalf("%s: %v %v", tc.path, got, err)
		}
	}
	if len(fake.diffCalls) != 1 {
		t.Fatal("marking files repeated the native diff", fake.diffCalls)
	}
	if got, err := server.VerifyReviewFile(t.Context(), seed.OutsiderID, repoID, base, head, "a.txt"); err == nil || got {
		t.Fatal("cached private comparison accepted a new unauthorized caller")
	}
}

func TestCompareDisplayLimitsApplyLiveAndKeepAccurateTotals(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	dir := t.TempDir()
	manager, err := instanceconfig.Open(filepath.Join(dir, "versionlab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server := RegisterWithOptions(mux, db, testUserID, &diffFake{}, Options{Root: dir, Configuration: manager})
	old, latest := strings.Repeat("a", 64), strings.Repeat("b", 64)
	url := "/api/v1/repos/" + repoID + "/compare?base=" + old + "&head=" + latest + "&review_hunks=true"
	read := func() compareResponse {
		t.Helper()
		res := request(t, mux, http.MethodGet, url, seed.OwnerID, nil)
		if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal(res.Code, res.Body, res.Header())
		}
		return decode[compareResponse](t, res)
	}
	configure := func(patch, files, lines string) {
		t.Helper()
		result, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
			instanceconfig.DiffMaxPatchBytesKey: json.RawMessage(patch),
			instanceconfig.DiffMaxFilesKey:      json.RawMessage(files),
			instanceconfig.DiffMaxLinesKey:      json.RawMessage(lines),
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, setting := range result.Settings {
			if strings.HasPrefix(setting.Key, "repositories.diff_") && (setting.RestartRequired || setting.RestartPending) {
				t.Fatalf("limit unexpectedly requires restart: %+v", setting)
			}
		}
	}
	full := read()
	if full.FilesOmitted != 0 || full.Files[0].Patch == "" || len(full.Files[0].ReviewHunks) != 1 {
		t.Fatalf("default comparison is unexpectedly limited: %+v", full)
	}

	configure("1", "1", "0")
	small := read()
	if small.FilesChanged != 2 || small.FilesOmitted != 1 || len(small.Files) != 1 || small.Additions != 1 || small.Deletions != 1 ||
		small.Files[0].Patch != "" || len(small.Files[0].ReviewHunks) != 0 || small.Files[0].PatchOmitted != "file_bytes" ||
		small.Files[0].Additions != 1 || small.Files[0].Deletions != 1 {
		t.Fatalf("byte and file limits failed: %+v", small)
	}
	if ok, err := server.VerifyReviewFile(t.Context(), seed.OwnerID, repoID, old, latest, "blob.bin"); !ok || err != nil {
		t.Fatalf("display limit changed review verification: %v %v", ok, err)
	}

	configure("0", "0", "5")
	lineLimited := read()
	if len(lineLimited.Files) != 2 || lineLimited.Files[0].PatchOmitted != "diff_lines" ||
		lineLimited.Files[0].Patch != "" || len(lineLimited.Files[0].ReviewHunks) != 0 ||
		!lineLimited.Files[1].Binary || lineLimited.Files[1].PatchOmitted != "" {
		t.Fatalf("line limit should omit a whole text patch, not a binary file: %+v", lineLimited)
	}
	configure("0", "2", "6")
	exact := read()
	if len(exact.Files) != 2 || exact.Files[0].Patch != full.Files[0].Patch || exact.FilesOmitted != 0 {
		t.Fatalf("exact limit or live reload lost data: %+v", exact)
	}
}
