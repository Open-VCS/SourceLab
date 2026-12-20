package workqueue_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
