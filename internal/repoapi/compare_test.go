package repoapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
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
