package workqueue_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type discussionTestEvent struct {
	ID         string
	AuthorID   string `json:"author_id"`
	Author     string
	Body       string
	Kind       string
	Verdict    string
	OccurredAt string `json:"occurred_at"`
}

type discussionTestPage struct {
	Items      []discussionTestEvent
	NextOffset *int `json:"next_offset"`
	CanComment bool `json:"can_comment"`
	CanReview  bool `json:"can_review"`
	Summary    struct {
		Approved         int
		ChangesRequested int `json:"changes_requested"`
	}
}

func postDiscussion(mux *http.ServeMux, user, pull, body string) *httptest.ResponseRecorder {
	event := httptest.NewRequest(http.MethodPost, "/api/v1/user/work/pulls/"+pull+"/discussion", strings.NewReader(body))
	event.Header.Set("X-Test-User", user)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, event)
	return w
}

func readDiscussion(t *testing.T, mux *http.ServeMux, user, pull, suffix string) discussionTestPage {
	t.Helper()
	w := request(mux, user, "pulls/"+pull+"/discussion"+suffix)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("GET discussion = %d (%s)", w.Code, w.Body)
	}
	var result discussionTestPage
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestDiscussionPersistsAndComputesEffectiveReviews(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "viewer")
	execute(t, db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES ('c1', 'repo', 'viewer', 'write', ?), ('c2', 'repo', 'stranger', 'read', ?)`, createdAt, createdAt)
	if initial := readDiscussion(t, mux, "viewer", "pr", ""); !initial.CanComment || initial.CanReview || len(initial.Items) != 0 {
		t.Fatalf("author's initial discussion = %+v", initial)
	}
	for _, test := range []struct {
		user, body string
		want       int
	}{
		{"viewer", `{"kind":"review","verdict":"approve","body":""}`, http.StatusForbidden},
		{"viewer", `{"kind":"comment","verdict":"comment","body":"**Ready**"}`, http.StatusCreated},
		{"stranger", `{"kind":"review","verdict":"approve","body":""}`, http.StatusForbidden},
		{"owner", `{"kind":"review","verdict":"request_changes","body":"Please revise"}`, http.StatusCreated},
		{"owner", `{"kind":"review","verdict":"approve","body":""}`, http.StatusCreated},
		{"owner", `{"kind":"review","verdict":"comment","body":"Thanks for the changes."}`, http.StatusCreated},
	} {
		got := postDiscussion(mux, test.user, "pr", test.body)
		if got.Code != test.want {
			t.Fatalf("POST %s %s = %d (%s), want %d", test.user, test.body, got.Code, got.Body, test.want)
		}
	}
	if current := readDiscussion(t, mux, "owner", "pr", ""); !current.CanReview || current.Summary.Approved != 1 ||
		current.Summary.ChangesRequested != 0 || len(current.Items) != 4 || current.Items[0].Body != "**Ready**" ||
		current.Items[0].AuthorID != "viewer" || current.Items[1].Verdict != "request_changes" {
		t.Fatalf("latest discussion = %+v", current)
	}

	if got := requestMethod(mux, "owner", http.MethodPut, "pulls/pr/people/reviewer/stranger"); got.Code != http.StatusNoContent {
		t.Fatalf("request reviewer = %d (%s)", got.Code, got.Body)
	}
	if granted := readDiscussion(t, mux, "stranger", "pr", ""); !granted.CanReview {
		t.Fatalf("requested repository reader cannot review: %+v", granted)
	}
	if got := postDiscussion(mux, "stranger", "pr", `{"kind":"review","verdict":"request_changes","body":"A separate concern"}`); got.Code != http.StatusCreated {
		t.Fatalf("requested review = %d (%s)", got.Code, got.Body)
	}
	if state := readDiscussion(t, mux, "owner", "pr", ""); state.Summary.Approved != 1 || state.Summary.ChangesRequested != 1 {
		t.Fatalf("multiple reviews were not counted: %+v", state)
	}
	execute(t, db, "DELETE FROM repository_collaborators WHERE id = 'c2'")
	if revoked := request(mux, "stranger", "pulls/pr/discussion"); revoked.Code != http.StatusNotFound {
		t.Fatalf("revoked private discussion = %d", revoked.Code)
	}
	if revoked := postDiscussion(mux, "stranger", "pr", `{"kind":"review","verdict":"approve"}`); revoked.Code != http.StatusNotFound {
		t.Fatalf("revoked private review submission = %d", revoked.Code)
	}
	if audit := readDiscussion(t, mux, "owner", "pr", ""); audit.Summary.Approved != 1 ||
		audit.Summary.ChangesRequested != 0 || len(audit.Items) != 5 || audit.Items[4].Author != "stranger" {
		t.Fatalf("revocation removed audit history or retained effective verdict: %+v", audit)
	}
}

func TestDiscussionPaginationAndPublicMutationPermissions(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "public", "active", true, true)
	pull(t, db, "pr", "repo", "open", "owner")
	if public := readDiscussion(t, mux, "stranger", "pr", ""); public.CanComment || public.CanReview {
		t.Fatalf("public visitor may read but not participate: %+v", public)
	}
	if got := postDiscussion(mux, "stranger", "pr", `{"kind":"comment","verdict":"comment","body":"Public visitor"}`); got.Code != http.StatusForbidden {
		t.Fatalf("public nonparticipant comment = %d", got.Code)
	}
	if got := postDiscussion(mux, "", "pr", `{"kind":"comment","verdict":"comment","body":"Anonymous"}`); got.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous comment = %d", got.Code)
	}
	for _, body := range []string{
		`{"kind":"comment","verdict":"approve","body":"not an approval"}`,
		`{"kind":"comment","verdict":"comment","body":" "}`,
		`{"kind":"review","verdict":"comment","body":""}`,
		`{"kind":"review","verdict":"unknown","body":"invalid"}`,
	} {
		if got := postDiscussion(mux, "owner", "pr", body); got.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid event %s = %d (%s)", body, got.Code, got.Body)
		}
	}
	for _, query := range []string{"?offset=-1", "?offset=10001", "?offset=2&offset=3"} {
		if got := request(mux, "owner", "pulls/pr/discussion"+query); got.Code != http.StatusBadRequest {
			t.Fatalf("bad query %s = %d", query, got.Code)
		}
	}
	for n := range pageSize + 1 {
		body := fmt.Sprintf(`{"kind":"comment","verdict":"comment","body":"comment %d"}`, n)
		if got := postDiscussion(mux, "owner", "pr", body); got.Code != http.StatusCreated {
			t.Fatalf("valid event %d = %d (%s)", n, got.Code, got.Body)
		}
	}
	if first := readDiscussion(t, mux, "stranger", "pr", ""); len(first.Items) != pageSize || first.NextOffset == nil ||
		*first.NextOffset != pageSize || first.Items[0].Body != "comment 0" {
		t.Fatalf("first page = %+v", first)
	}
	if next := readDiscussion(t, mux, "stranger", "pr", fmt.Sprintf("?offset=%d", pageSize)); len(next.Items) != 1 ||
		next.NextOffset != nil || next.Items[0].Body != fmt.Sprintf("comment %d", pageSize) {
		t.Fatalf("second page = %+v", next)
	}
}

func TestPendingReviewRequestsClearAndCanBeRenewed(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "public", "active", true, true)
	pull(t, db, "pr", "repo", "open", "owner")
	execute(t, db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES ('c1', 'repo', 'viewer', 'read', ?)`, createdAt)
	setRequest := func(method string) {
		t.Helper()
		w := requestMethod(mux, "owner", method, "pulls/pr/people/reviewer/viewer")
		if w.Code != http.StatusNoContent {
			t.Fatalf("%s reviewer request = %d (%s)", method, w.Code, w.Body)
		}
	}
	verifyPending := func(pending bool) {
		t.Helper()
		want := 0
		if pending {
			want = 1
		}
		for _, filter := range []string{"attention", "review_requested"} {
			page := listResult(t, request(mux, "viewer", "items?filter="+filter))
			if page.Counts[filter] != want || len(page.Items) != want {
				t.Fatalf("%s: pending state differs from %t: %+v", filter, pending, page)
			}
		}
		res := request(mux, "owner", "pulls/pr")
		var detail struct {
			Reviewers []struct {
				ID      string
				Pending bool
			}
		}
		if err := json.Unmarshal(res.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		if res.Code != http.StatusOK || len(detail.Reviewers) != 1 || detail.Reviewers[0].ID != "viewer" || detail.Reviewers[0].Pending != pending {
			t.Fatalf("detail = %+v, status %d, pending should be %t", detail, res.Code, pending)
		}
	}
	setRequest(http.MethodPut)
	verifyPending(true)
	if note := postDiscussion(mux, "viewer", "pr", `{"kind":"comment","verdict":"comment","body":"A standalone comment"}`); note.Code != http.StatusCreated {
		t.Fatalf("standalone comment status = %d: %s", note.Code, note.Body)
	}
	verifyPending(true)
	if review := postDiscussion(mux, "viewer", "pr", `{"kind":"review","verdict":"approve","body":""}`); review.Code != http.StatusCreated {
		t.Fatalf("decisive review status = %d: %s", review.Code, review.Body)
	}
	verifyPending(false)
	// Retrying an identical PUT is idempotent, not a renewal.
	setRequest(http.MethodPut)
	verifyPending(false)
	setRequest(http.MethodDelete)
	if page := readDiscussion(t, mux, "owner", "pr", ""); page.Summary.Approved != 1 {
		t.Fatalf("deleting a request changed an independently submitted verdict: %+v", page)
	}
	setRequest(http.MethodPut)
	verifyPending(true)
	if review := postDiscussion(mux, "viewer", "pr", `{"kind":"review","verdict":"comment","body":"Still looks good"}`); review.Code != http.StatusCreated {
		t.Fatalf("neutral review status = %d: %s", review.Code, review.Body)
	}
	verifyPending(false)
	if page := readDiscussion(t, mux, "owner", "pr", ""); page.Summary.Approved != 1 || len(page.Items) != 3 {
		t.Fatalf("review request lifecycle altered event history or verdict: %+v", page)
	}
	setRequest(http.MethodDelete)
	setRequest(http.MethodPut)
	verifyPending(true)
	// Losing participant access clears attention even though the repo is public.
	execute(t, db, "DELETE FROM repository_collaborators WHERE id = 'c1'")
	verifyPending(false)
}

func TestDiscussionSummariesFollowOrdinarySourceRefreshPolicy(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "viewer")
	execute(t, db, `INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES ('c2','repo','stranger','read',?)`, createdAt)
	old := strings.Repeat("b", 64)
	head := strings.Repeat("c", 64)
	execute(t, db, "UPDATE pull_requests SET head_revision=? WHERE id='pr'", old)
	// One historical review lacks a revision pin; preserve it until the
	// first refresh. Never delete it, even when no longer effective.
	execute(t, db, `INSERT INTO pull_request_discussion (id, pull_request_id, author_id, body, kind, verdict, occurred_at)
		VALUES ('old-approval','pr','owner','','review','approve',?), ('concern','pr','stranger','Please revise','review','request_changes',?)`, createdAt, createdAt)

	check := func(want int) {
		t.Helper()
		got := readDiscussion(t, mux, "owner", "pr", "")
		if got.Summary.Approved != want || got.Summary.ChangesRequested != 1 || len(got.Items) != 2 {
			t.Fatalf("incorrect approval count, outstanding blocker or retained history: %+v", got)
		}
	}
	check(1)
	execute(t, db, "UPDATE pull_requests SET head_revision=?, source_refreshed=TRUE WHERE id='pr'", head)
	check(0)
	execute(t, db, "UPDATE repositories SET invalidate_approvals_on_source_refresh=FALSE WHERE id='repo'")
	check(1)
	execute(t, db, "UPDATE repositories SET invalidate_approvals_on_source_refresh=TRUE WHERE id='repo'")
	check(0)
	for _, stale := range []string{old, ""} {
		rec := postDiscussion(mux, "owner", "pr", fmt.Sprintf(`{"kind":"review","verdict":"approve","body":"","head_revision":%q}`, stale))
		if rec.Code != http.StatusConflict {
			t.Fatalf("stale or missing pin accepted: %d %s", rec.Code, rec.Body)
		}
	}
	rec := postDiscussion(mux, "owner", "pr", fmt.Sprintf(`{"kind":"review","verdict":"approve","body":"","head_revision":%q}`, head))
	if rec.Code != http.StatusCreated {
		t.Fatalf("current review rejected: %d %s", rec.Code, rec.Body)
	}
	fresh := readDiscussion(t, mux, "owner", "pr", "")
	if fresh.Summary.Approved != 1 || fresh.Summary.ChangesRequested != 1 || len(fresh.Items) != 3 {
		t.Fatalf("current review not reflected correctly: %+v", fresh)
	}
}
