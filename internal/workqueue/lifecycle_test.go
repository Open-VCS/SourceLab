package workqueue_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPullCloseHonorsInstanceAdminWithoutBypassingPrivacyOrArchives(t *testing.T) {
	db, mux := newFixture(t)
	execute(t, db, "UPDATE users SET is_admin=TRUE WHERE id='stranger'")
	repository(t, db, "public", "project", "owner", "public", "active", true, true)
	repository(t, db, "private", "project", "owner", "private", "active", true, true)
	repository(t, db, "archived", "project", "owner", "public", "active", true, true)
	execute(t, db, "UPDATE repositories SET archived=TRUE WHERE id='archived'")
	pull(t, db, "public-pr", "public", "open", "viewer")
	pull(t, db, "private-pr", "private", "open", "viewer")
	pull(t, db, "archived-pr", "archived", "open", "viewer")
	change := func(actor, id, next string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/user/work/pulls/"+id+"/state", strings.NewReader(`{"state":"`+next+`"}`))
		req.Header.Set("X-Test-User", actor)
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	for _, item := range []struct {
		name, actor, id, target string
		status                  int
	}{
		{"instance admin closes a visible pull", "stranger", "public-pr", "closed", http.StatusNoContent},
		{"instance role does not extend reopen", "stranger", "public-pr", "open", http.StatusForbidden},
		{"private pull remains concealed", "stranger", "private-pr", "closed", http.StatusNotFound},
		{"archive policy blocks closing", "owner", "archived-pr", "closed", http.StatusConflict},
	} {
		t.Run(item.name, func(t *testing.T) {
			got := change(item.actor, item.id, item.target)
			if got.Code != item.status {
				t.Fatalf("got %d want %d: %s", got.Code, item.status, got.Body)
			}
		})
	}
}
