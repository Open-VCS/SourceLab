package workqueue_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/workqueue"
)

func TestInlineReviewThreadLifecycle(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "viewer")
	pull(t, db, "other", "repo", "open", "viewer")
	execute(t, db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES ('c1', 'repo', 'viewer', 'read', ?)`, createdAt)
	base, head, newer := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	execute(t, db, "UPDATE pull_requests SET base_revision=?, head_revision=? WHERE id='pr'", base, head)
	race := false
	workqueue.RegisterReviewThreads(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil },
		func(_ context.Context, actor, repo, b, h string, a workqueue.ReviewAnchor) (bool, error) {
			if race {
				execute(t, db, "UPDATE pull_requests SET head_revision=? WHERE id='pr'", newer)
			}
			return actor == "viewer" && repo == "repo" && b == base && h == head && a == (workqueue.ReviewAnchor{Path: "a.txt", Side: "head", Start: 5, End: 7}), nil
		}, nil)
	call := func(method, user, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/user/work/pulls/"+path, strings.NewReader(body))
		req.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s by %s = %d (%s), expected %d", method, path, user, w.Code, w.Body, want)
		}
		return w
	}
	path := "pr/review-threads"
	in := `{"anchor":{"path":"a.txt","side":"head","start_line":5,"end_line":7},"base_revision":"` + base + `","head_revision":"` + head + `","body":"**Check this**"}`
	call("GET", "", path, "", http.StatusUnauthorized)
	call("GET", "stranger", path, "", http.StatusNotFound)
	call("POST", "viewer", path, strings.Replace(in, "a.txt", "offscreen.txt", 1), http.StatusUnprocessableEntity)
	created := call("POST", "viewer", path, in, http.StatusCreated)
	var thread struct {
		ID   string
		Body string
	}
	if err := json.Unmarshal(created.Body.Bytes(), &thread); err != nil || thread.ID == "" || thread.Body != "**Check this**" {
		t.Fatal(err, created.Body)
	}
	detail := path + "/" + thread.ID
	replies := detail + "/replies"
	call("POST", "owner", replies, `{"body":"Done"}`, http.StatusCreated)
	if w := call("GET", "viewer", replies, "", http.StatusOK); !strings.Contains(w.Body.String(), "Done") {
		t.Fatal(w.Body)
	}
	call("GET", "owner", "other/review-threads/"+thread.ID+"/replies", "", http.StatusNotFound)
	call("PATCH", "owner", detail, `{"resolved":true}`, http.StatusOK)
	if w := call("GET", "owner", path, "", http.StatusOK); strings.Contains(w.Body.String(), `"resolved_at":null`) || !strings.Contains(w.Body.String(), `"resolved_by":"owner"`) {
		t.Fatal(w.Body)
	}
	call("PATCH", "viewer", detail, `{"resolved":false}`, http.StatusOK)
	execute(t, db, "UPDATE repositories SET visibility='public' WHERE id='repo'")
	call("GET", "stranger", path, "", http.StatusOK)
	call("POST", "stranger", replies, `{"body":"Not a collaborator"}`, http.StatusForbidden)
	race = true
	call("POST", "viewer", path, in, http.StatusConflict)
	if w := call("GET", "viewer", path, "", http.StatusOK); !strings.Contains(w.Body.String(), head) || strings.Contains(w.Body.String(), newer) {
		t.Fatal("old thread lost its pin", w.Body)
	}
	execute(t, db, "UPDATE repositories SET archived=TRUE WHERE id='repo'")
	call("PATCH", "owner", detail, `{"resolved":true}`, http.StatusForbidden)
	call("POST", "owner", replies, `{"body":"Archived"}`, http.StatusForbidden)
}

func TestReviewPaginationDoesNotAdvertiseAnInvalidOffset(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "owner")
	workqueue.RegisterReviewThreads(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil }, nil, nil)

	// These SQLite fixtures deliberately include an extra row past the last
	// supported page, in both the conversation and a single review thread.
	const entries = 10000 + pageSize + 1
	const numberedRows = `WITH RECURSIVE numbered(n) AS (
		SELECT 1 UNION ALL SELECT n+1 FROM numbered WHERE n < ?
	)`
	execute(t, db, numberedRows+`
		INSERT INTO pull_review_threads
			(id, pull_id, author_id, body, base, head, file_path, side, start_line, end_line, occurred_at)
		SELECT printf('thread-%05d', n), 'pr', 'owner', 'comment', '', '', 'a.txt', 'head', 1, 1, ?
		FROM numbered`, entries, createdAt)
	execute(t, db, numberedRows+`
		INSERT INTO pull_review_replies (id, thread_id, author_id, body, occurred_at)
		SELECT printf('reply-%05d', n), 'thread-00001', 'owner', 'reply', ? FROM numbered`, entries, createdAt)

	const threads = "pulls/pr/review-threads"
	for _, path := range []string{threads, threads + "/thread-00001/replies"} {
		t.Run(path, func(t *testing.T) {
			prior := listResult(t, request(mux, "owner", path+"?offset=9975"))
			if len(prior.Items) != pageSize || prior.NextOffset == nil || *prior.NextOffset != 10000 {
				t.Fatalf("previous page returned %d items and next offset %v", len(prior.Items), prior.NextOffset)
			}
			final := listResult(t, request(mux, "owner", path+"?offset=10000"))
			if len(final.Items) != pageSize {
				t.Fatalf("last page returned %d items, want %d", len(final.Items), pageSize)
			}
			if final.NextOffset != nil {
				t.Fatalf("last page advertised rejected offset %d", *final.NextOffset)
			}
		})
	}
}
