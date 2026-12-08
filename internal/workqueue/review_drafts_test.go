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

func TestPendingInlineReviewOwnershipAtomicPublishAndStalePins(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "viewer")
	execute(t, db, "INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES ('collab','repo','viewer','write',?)", createdAt)
	base, head, moved := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	execute(t, db, "UPDATE pull_requests SET base_revision=?,head_revision=? WHERE id='pr'", base, head)
	verified := 0
	workqueue.RegisterReviewThreads(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil },
		func(_ context.Context, user, repoID, old, new string, a workqueue.ReviewAnchor) (bool, error) {
			verified++
			return user == "owner" && repoID == "repo" && old == base && (new == head || new == moved) &&
				a.Path == "src/game.cpp" && a.Start == 7 && a.End >= a.Start && a.End <= 8 && (a.Side == "base" || a.Side == "head"), nil
		}, nil)

	type ref struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	type item struct {
		ref
		Body string `json:"body"`
	}
	type page struct {
		Items []item `json:"items"`
	}
	call := func(method, user, suffix string, input any, status int) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, "/api/v1/user/work/pulls/pr/"+suffix, strings.NewReader(string(raw)))
		r.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s as %s: got %d want %d, %s", method, suffix, user, w.Code, status, w.Body)
		}
		if strings.Contains(suffix, "review-drafts") && w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("draft response is not private and uncacheable")
		}
		return w
	}
	readItem := func(w *httptest.ResponseRecorder) item {
		var value item
		if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil || value.ID == "" || value.Version == "" {
			t.Fatalf("unexpected draft: %v %s", err, w.Body)
		}
		return value
	}
	list := func(user, path string, count int) {
		t.Helper()
		res := call("GET", user, path, nil, http.StatusOK)
		var found page
		if err := json.Unmarshal(res.Body.Bytes(), &found); err != nil || len(found.Items) != count {
			t.Fatalf("incorrect count for %s: %s (%v)", user, res.Body, err)
		}
	}
	input := func(side, pin, body string, end int) map[string]any {
		return map[string]any{"base_revision": base, "head_revision": pin, "body": body,
			"anchor": workqueue.ReviewAnchor{Path: "src/game.cpp", Side: side, Start: 7, End: end}}
	}
	const path = "review-drafts"
	call("GET", "", path, nil, 401)
	call("GET", "stranger", path, nil, 404)
	execute(t, db, "UPDATE repositories SET visibility='public' WHERE id='repo'")
	list("stranger", path, 0)
	call("POST", "stranger", path, input("head", head, "public outsider", 7), 403)
	execute(t, db, "UPDATE repositories SET visibility='private' WHERE id='repo'")
	call("POST", "owner", path, input("head", head, "doesn't exist", 9), 422)
	baseDraft := readItem(call("POST", "owner", path, input("base", head, "private line", 7), 201))
	headDraft := readItem(call("POST", "owner", path, input("head", head, "private range", 8), 201))
	if verified != 3 {
		t.Fatal("pending lines bypassed the native anchor validator")
	}
	// A different repository participant cannot read these database records or a
	// corresponding public thread until the owner publishes.
	list("owner", path, 2)
	list("viewer", path, 0)
	list("viewer", "review-threads", 0)
	if got := readDiscussion(t, mux, "viewer", "pr", ""); got.Summary.Approved != 0 || got.Summary.ChangesRequested != 0 || len(got.Items) != 0 {
		t.Fatalf("pending comments affected public discussion or decisions: %+v", got)
	}
	call("PATCH", "viewer", path+"/"+baseDraft.ID, map[string]string{"body": "steal", "version": baseDraft.Version}, 404)
	call("DELETE", "viewer", path+"/"+baseDraft.ID, nil, 404)
	publish := func(user string, status int, refs ...ref) {
		t.Helper()
		call("POST", user, path+"/publish", map[string]any{"drafts": refs}, status)
	}
	publish("viewer", 409, baseDraft.ref)
	edited := readItem(call("PATCH", "owner", path+"/"+headDraft.ID, map[string]string{"body": "edited private range", "version": headDraft.Version}, 200))
	if edited.Version == headDraft.Version || edited.Body != "edited private range" {
		t.Fatal("update did not return new version/body")
	}
	// The second old version must roll back the first draft's deletion and
	// public thread insertion, not create a partially submitted review.
	publish("owner", 409, baseDraft.ref, headDraft.ref)
	list("owner", path, 2)
	list("viewer", "review-threads", 0)
	// A database failure on the second publication likewise rolls back the
	// first item, not just a validation failure made before writing.
	execute(t, db, `CREATE TRIGGER second_review_draft_rejected BEFORE INSERT ON pull_review_threads
		WHEN NEW.body='edited private range' BEGIN SELECT RAISE(ABORT,'test insertion failure'); END`)
	publish("owner", 500, baseDraft.ref, edited.ref)
	list("owner", path, 2)
	list("viewer", "review-threads", 0)
	execute(t, db, "DROP TRIGGER second_review_draft_rejected")

	publish("owner", 201, baseDraft.ref, edited.ref)
	list("owner", path, 0)
	list("viewer", "review-threads", 2)
	publish("owner", 409, baseDraft.ref, edited.ref)
	stale := readItem(call("POST", "owner", path, input("head", head, "prior pin", 7), 201))
	execute(t, db, "UPDATE pull_requests SET head_revision=? WHERE id='pr'", moved)
	call("POST", "owner", path, input("head", head, "bad old pin", 7), 409)
	publish("owner", 409, stale.ref)
	list("owner", path, 1)
	list("viewer", "review-threads", 2)
	call("DELETE", "owner", path+"/"+stale.ID, nil, 204)
	list("owner", path, 0)
}
