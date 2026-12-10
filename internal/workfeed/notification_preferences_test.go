package workfeed

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestNotificationPreferencesScopeVisibilityAndReadHistory(t *testing.T) {
	db := database(t)
	addRepo(t, db, "public-watch", "bob", "project-org-other", "public", "active")
	for _, viewer := range []string{"alice", "carol"} {
		if err := SetRepositoryWatch(t.Context(), db, "public-watch", viewer, true); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, db, "UPDATE repository_watches SET started_at = ?", clock)
	at := "2026-12-07T15:01:00Z"
	issueID, pullID := uuid.NewString(), uuid.NewString()
	addIssue(t, db, issueID, "public-watch", "bob", at)
	exec(t, db, `INSERT INTO pull_requests(id,repository_id,author_id,title,state,created_at)
 VALUES(?, 'public-watch', 'bob', 'Actual pull', 'open', ?)`, pullID, at)
	exec(t, db, `INSERT INTO pull_request_discussion(id,pull_request_id,author_id,kind,verdict,occurred_at)
 VALUES(?,?, 'bob', 'review', 'approve', ?)`, uuid.NewString(), pullID, at)
	mux := registered(db)
	const settings = "/api/v1/user/work/notification-preferences"
	const inbox = "/api/v1/user/work/notifications"
	call := func(method, path, caller, payload string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(payload))
		req.Header.Set("X-Test-Caller", caller)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s as %s: %d %s", method, path, caller, w.Code, w.Body)
		}
		return w
	}
	prefs := func(caller string) map[string]bool {
		t.Helper()
		var body struct{ Enabled map[string]bool }
		if err := json.Unmarshal(call("GET", settings, caller, "", http.StatusOK).Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Enabled
	}
	items := func(caller string) map[string]notification {
		t.Helper()
		var body notificationPage
		if err := json.Unmarshal(call("GET", inbox, caller, "", http.StatusOK).Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		out := map[string]notification{}
		for _, item := range body.Items {
			out[item.Kind] = item
		}
		return out
	}
	call("GET", settings, "", "", http.StatusUnauthorized)
	call("PUT", settings+"/issues", "", `{"enabled":false}`, http.StatusUnauthorized)
	call("PUT", settings+"/unknown", "alice", `{"enabled":false}`, http.StatusNotFound)
	for _, body := range []string{`{}`, `{"enabled":null}`, `{"enabled":"false"}`, `{"enabled":false,"user_id":"carol"}`} {
		call("PUT", settings+"/issues", "alice", body, http.StatusBadRequest)
	}
	defaults := prefs("alice")
	if len(defaults) != 3 || !defaults["issues"] || !defaults["pull_requests"] || !defaults["reviews"] || len(items("alice")) != 3 {
		t.Fatalf("existing watch defaults changed: %v", defaults)
	}
	read := inbox + "/issue_opened/" + issueID + "/read"
	call("PUT", read, "alice", "", http.StatusNoContent)
	call("PUT", settings+"/issues", "alice", `{"enabled":false}`, http.StatusOK)
	call("PUT", settings+"/issues", "alice", `{"enabled":false}`, http.StatusOK)
	call("PUT", settings+"/pull_requests", "alice", `{"enabled":false}`, http.StatusOK)
	if got := items("alice"); len(got) != 1 || got["pull_request_reviewed"].Kind == "" {
		t.Fatalf("issue and PR preferences affect wrong categories: %+v", got)
	}
	call("PUT", read, "alice", "", http.StatusNotFound)
	if got := prefs("carol"); !got["issues"] || !got["pull_requests"] || len(items("carol")) != 3 {
		t.Fatalf("another account's preferences changed: %v", got)
	}
	call("PUT", settings+"/reviews", "alice", `{"enabled":false}`, http.StatusOK)
	if got := items("alice"); len(got) != 0 {
		t.Fatalf("disabled events remain visible: %+v", got)
	}
	call("PUT", settings+"/issues", "alice", `{"enabled":true}`, http.StatusOK)
	if got := items("alice"); len(got) != 1 || !got["issue_opened"].Read || !prefs("alice")["issues"] {
		t.Fatalf("reenabling did not restore read state: %+v", got)
	}
}
