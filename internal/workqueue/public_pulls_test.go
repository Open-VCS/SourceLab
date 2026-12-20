package workqueue_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/workqueue"
)

func TestPublicRepositoryPullProjection(t *testing.T) {
	db, mux := newFixture(t)
	for _, v := range []struct {
		id, visibility, provision, state string
		enabled                          bool
	}{
		{"public", "public", "active", "open", true}, {"private", "private", "active", "open", true},
		{"disabled", "public", "active", "open", false}, {"inactive", "public", "failed", "open", true},
		{"deleted", "public", "active", "deleted", true},
	} {
		repository(t, db, v.id, "project", "owner", v.visibility, v.provision, true, v.enabled)
		pull(t, db, v.id+"-pr", v.id, v.state, "owner")
	}
	execute(t, db, "UPDATE pull_requests SET work_number=3,description=?,base_revision=?,head_revision=? WHERE id='public-pr'", "Shared **description**", strings.Repeat("a", 64), strings.Repeat("b", 64))
	if created := postDiscussion(mux, "owner", "public-pr", `{"kind":"comment","verdict":"comment","body":"Public **comment**"}`); created.Code != http.StatusCreated {
		t.Fatalf("seed comment: %d %s", created.Code, created.Body)
	}
	get := func(path string, want int) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/public/repositories/"+path, nil))
		if rec.Code != want || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
		}
		return rec.Body.Bytes()
	}
	base := "public/pulls/public-pr"
	var detail map[string]any
	if err := json.Unmarshal(get(base, 200), &detail); err != nil {
		t.Fatal(err)
	}
	if detail["description"] != "Shared **description**" || detail["number"] != float64(3) || detail["head_revision"] != strings.Repeat("b", 64) {
		t.Fatalf("incomplete detail: %+v", detail)
	}
	for _, key := range []string{"author_id", "source_branch_id", "reviewers", "can_merge", "mirror_id", "merge_revision"} {
		if _, ok := detail[key]; ok {
			t.Fatalf("unexpected public detail field %s", key)
		}
	}
	var page discussionTestPage
	body := get(base+"/discussion", 200)
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Author != "owner" || page.Items[0].Body != "Public **comment**" || page.CanComment || page.CanReview || strings.Contains(string(body), `"author_id"`) {
		t.Fatalf("unexpected public discussion: %s", body)
	}
	get(base+"/discussion?offset=-1", 400)
	for _, path := range []string{"public/pulls/private-pr", "private/pulls/private-pr", "disabled/pulls/disabled-pr", "inactive/pulls/inactive-pr", "deleted/pulls/deleted-pr", "public/pulls/missing"} {
		get(path, 404)
		get(path+"/discussion", 404)
	}
	execute(t, db, "UPDATE repositories SET visibility='private' WHERE id='public'")
	get(base, 404)
	get(base+"/discussion", 404)
	if rec := request(mux, "", "pulls/public-pr"); rec.Code != 401 {
		t.Fatalf("personal work route: %d", rec.Code)
	}
	if rec := postDiscussion(mux, "", "public-pr", `{"kind":"comment","body":"anonymous","verdict":"comment"}`); rec.Code != 401 {
		t.Fatalf("anonymous comment: %d", rec.Code)
	}
}

func TestPublicInlineThreadAndReplyScope(t *testing.T) {
	db, mux := newFixture(t)
	workqueue.RegisterReviewThreads(mux, db, func(r *http.Request) (string, error) { return "", nil }, nil, nil)
	for _, repo := range []string{"first", "second"} {
		repository(t, db, repo, "project", "owner", "public", "active", true, true)
		pull(t, db, repo+"-pr", repo, "open", "owner")
		execute(t, db, `INSERT INTO pull_review_threads
			(id,pull_id,author_id,body,base,head,file_path,side,start_line,end_line,occurred_at,resolved_at,resolved_by)
			VALUES (?,?,'owner',?,'before','after','README.md','head',1,1,?,?,'owner')`,
			repo+"-thread", repo+"-pr", repo+" published thread", createdAt, updatedAt)
		execute(t, db, `INSERT INTO pull_review_replies (id,thread_id,author_id,body,occurred_at) VALUES (?,?,'owner',?,?)`,
			repo+"-reply", repo+"-thread", repo+" published reply", updatedAt)
	}
	execute(t, db, `INSERT INTO pull_review_drafts (id,pull_id,author_id,version,body,base,head,file_path,side,start_line,end_line,occurred_at)
		VALUES ('draft','first-pr','owner','v1','unpublished text','before','after','README.md','head',1,1,?)`, createdAt)
	base := "/api/v1/public/repositories/first/pulls/first-pr"
	list := base + "/review-threads"
	replies := list + "/first-thread/replies"
	do := func(method, path string, status int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		if rec.Code != status {
			t.Fatalf("%s %s: got %d, want %d (%s)", method, path, rec.Code, status, rec.Body)
		}
		return rec.Body.String()
	}
	for _, tc := range []struct{ path, want string }{{list, "first published thread"}, {replies, "first published reply"}} {
		body := do("GET", tc.path, 200)
		if !strings.Contains(body, tc.want) {
			t.Fatalf("missing published record in %s", body)
		}
		for _, not := range []string{"unpublished text", "second published", `"author_id"`, `"resolved_by":"owner"`, `"can_resolve":true`, `"can_comment":true`} {
			if strings.Contains(body, not) {
				t.Fatalf("unexpected %s in %s", not, body)
			}
		}
		do("GET", tc.path+"?offset=-1", 400)
		do("POST", tc.path, 405)
	}
	do("GET", list+"/second-thread/replies", 404)
	do("GET", strings.Replace(list, "/first/pulls/", "/second/pulls/", 1), 404)
	do("GET", base+"/review-drafts", 404)
	do("GET", "/api/v1/user/work/pulls/first-pr/review-drafts", 401)
	do("PATCH", list+"/first-thread", 404)
	execute(t, db, "UPDATE repositories SET pulls_enabled=FALSE WHERE id='first'")
	do("GET", list, 404)
	do("GET", replies, 404)
	execute(t, db, "UPDATE repositories SET pulls_enabled=TRUE,visibility='private' WHERE id='first'")
	do("GET", list, 404)
	do("GET", replies, 404)
}
