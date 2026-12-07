package workqueue_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPullStateTransitions(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "viewer")
	pull(t, db, "merged-pr", "repo", "merged", "owner")
	execute(t, db, `INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES ('author', 'repo', 'viewer', 'read', ?), ('guest', 'repo', 'stranger', 'read', ?)`, createdAt, createdAt)
	setState := func(user, id, state string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/user/work/pulls/"+id+"/state", strings.NewReader(`{"state":"`+state+`"}`))
		req.Header.Set("X-Test-User", user)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s changing %s to %s: %d (%s), want %d", user, id, state, res.Code, res.Body, want)
		}
	}
	detail := func(user, id, state string, canChange bool) string {
		t.Helper()
		w := request(mux, user, "pulls/"+id)
		var got struct {
			State          string
			UpdatedAt      string `json:"occurred_at"`
			CanChangeState bool   `json:"can_change_state"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK || got.State != state || got.CanChangeState != canChange {
			t.Fatalf("%s sees %+v (%d), want %s %t", user, got, w.Code, state, canChange)
		}
		return got.UpdatedAt
	}
	setState("", "pr", "closed", http.StatusUnauthorized)
	setState("stranger", "pr", "closed", http.StatusForbidden)
	setState("owner", "pr", "merged", http.StatusUnprocessableEntity)
	setState("owner", "merged-pr", "closed", http.StatusConflict)
	setState("owner", "merged-pr", "open", http.StatusConflict)
	detail("owner", "merged-pr", "merged", false)
	detail("viewer", "pr", "open", true)
	detail("stranger", "pr", "open", false)

	setState("viewer", "pr", "closed", http.StatusNoContent)
	first := detail("viewer", "pr", "closed", true)
	if first == updatedAt || first == "" {
		t.Fatalf("transition did not update timestamp: %q", first)
	}
	setState("viewer", "pr", "closed", http.StatusNoContent)
	if retry := detail("viewer", "pr", "closed", true); retry != first {
		t.Fatalf("idempotent transition updated timestamp: %q -> %q", first, retry)
	}
	setState("owner", "pr", "open", http.StatusNoContent)
	detail("owner", "pr", "open", true)

	execute(t, db, "DELETE FROM repository_collaborators WHERE id = 'author'")
	setState("viewer", "pr", "closed", http.StatusNotFound)
	execute(t, db, "UPDATE repositories SET visibility = 'public' WHERE id = 'repo'")
	setState("viewer", "pr", "closed", http.StatusForbidden)
	detail("viewer", "pr", "open", false)
	execute(t, db, "UPDATE repository_collaborators SET role = 'write' WHERE id = 'guest'")
	setState("stranger", "pr", "closed", http.StatusNoContent)
	detail("stranger", "pr", "closed", true)
}
