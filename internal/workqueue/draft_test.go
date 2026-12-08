package workqueue_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDraftReadinessAuthorPermissionsAndPendingMerge(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "viewer")
	execute(t, db, `INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES ('reader','repo','viewer','read',?), ('other','repo','stranger','read',?)`, createdAt, createdAt)
	call := func(user, payload string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/user/work/pulls/pr/draft", strings.NewReader(payload))
		req.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("draft change by %s: %d %s, want %d", user, w.Code, w.Body, want)
		}
	}
	call("", `{"draft":true}`, http.StatusUnauthorized)
	call("stranger", `{"draft":true}`, http.StatusForbidden)
	call("viewer", `{}`, http.StatusUnprocessableEntity)
	call("viewer", `{"draft":true,"unexpected":true}`, http.StatusBadRequest)
	call("viewer", `{"draft":true}`, http.StatusNoContent)
	call("viewer", `{"draft":true}`, http.StatusNoContent)
	detail := request(mux, "owner", "pulls/pr")
	if detail.Code != http.StatusOK || !strings.Contains(detail.Body.String(), `"draft":true`) ||
		!strings.Contains(detail.Body.String(), `"can_change_draft":true`) {
		t.Fatal(detail.Code, detail.Body)
	}
	list := request(mux, "owner", "items?filter=all_pulls")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"draft":true`) {
		t.Fatal(list.Code, list.Body)
	}
	call("owner", `{"draft":false}`, http.StatusNoContent)
	for _, transition := range []struct{ block, unblock string }{
		{"UPDATE pull_requests SET merge_revision='candidate' WHERE id='pr'", "UPDATE pull_requests SET merge_revision=NULL WHERE id='pr'"},
		{"UPDATE pull_requests SET state='closed' WHERE id='pr'", "UPDATE pull_requests SET state='open' WHERE id='pr'"},
		{"UPDATE repositories SET archived=TRUE WHERE id='repo'", "UPDATE repositories SET archived=FALSE WHERE id='repo'"},
	} {
		execute(t, db, transition.block)
		call("owner", `{"draft":true}`, http.StatusConflict)
		execute(t, db, transition.unblock)
	}
	execute(t, db, "INSERT INTO mirror_resolution_reviews (pull_id, peer_revision) VALUES ('pr','peer')")
	call("owner", `{"draft":true}`, http.StatusConflict)
}
