package workfeed

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestRepositoryNotificationsDeliveryAndReadLifecycle(t *testing.T) {
	db := database(t)
	addRepo(t, db, "watched", "bob", "project-org-other", "private", "active")
	addRepo(t, db, "not-watched", "bob", "project-org-other", "public", "active")
	exec(t, db, "INSERT INTO repository_collaborators(id,repository_id,user_id,role) VALUES(?,?,?,?)",
		"alice-grant", "watched", "alice", "read")
	for _, user := range []string{"alice", "carol"} {
		if err := SetRepositoryWatch(t.Context(), db, "watched", user, true); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, db, "UPDATE repository_watches SET started_at = ?", clock)
	if err := SetRepositoryWatch(t.Context(), db, "watched", "alice", true); err != nil {
		t.Fatal(err)
	}

	latest := "2026-12-07T15:00:00.1Z"
	newIssue, selfIssue, beforeWatch := uuid.NewString(), uuid.NewString(), uuid.NewString()
	addIssue(t, db, selfIssue, "watched", "alice", latest)
	addIssue(t, db, beforeWatch, "watched", "bob", clock)
	addIssue(t, db, uuid.NewString(), "not-watched", "bob", latest)
	addIssue(t, db, newIssue, "watched", "bob", latest)
	comment := uuid.NewString()
	exec(t, db, "INSERT INTO issue_comments(id,issue_id,author_id,body,created_at) VALUES(?,?,?,?,?)",
		comment, newIssue, "bob", "never return this body", "2026-12-07T15:00:00.2Z")
	pull, review := uuid.NewString(), uuid.NewString()
	exec(t, db, `INSERT INTO pull_requests(id,repository_id,author_id,title,state,created_at,merged_at,merged_by) VALUES(?,?,?,?,?,?,?,?)`,
		pull, "watched", "bob", "A real pull", "merged", "2026-12-07T15:00:00.3Z", "2026-12-07T15:00:00.5Z", "bob")
	exec(t, db, `INSERT INTO pull_request_discussion(id,pull_request_id,author_id,kind,verdict,occurred_at) VALUES(?,?,?,?,?,?)`,
		review, pull, "bob", "review", "approve", "2026-12-07T15:00:00.4Z")
	mux := registered(db)
	const path = "/api/v1/user/work/notifications"
	call := func(method, caller, suffix string, code int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path+suffix, nil)
		req.Header.Set("X-Test-Caller", caller)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != code || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s as %s: %d, %s", method, caller, rec.Code, rec.Body)
		}
		return rec
	}
	read := func(caller string) []notification {
		t.Helper()
		var out notificationPage
		if err := json.Unmarshal(call(http.MethodGet, caller, "", http.StatusOK).Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Items
	}
	call(http.MethodGet, "", "", http.StatusUnauthorized)
	if got := read("carol"); len(got) != 0 {
		t.Fatalf("private watch leaked: %+v", got)
	}
	items := read("alice")
	if len(items) != 5 || items[0].Kind != "pull_request_merged" || items[0].Href != "/dashboard/pulls/"+pull ||
		items[3].ID != "issue_commented:"+comment || items[4].ID != "issue_opened:"+newIssue || items[4].Read {
		t.Fatalf("wrong delivery: %+v", items)
	}
	readRoute := "/issue_opened/" + newIssue + "/read"
	call(http.MethodPut, "carol", readRoute, http.StatusNotFound)
	call(http.MethodPut, "alice", "/issue_opened/"+selfIssue+"/read", http.StatusNotFound)
	call(http.MethodPut, "alice", readRoute, http.StatusNoContent)
	call(http.MethodPut, "alice", readRoute, http.StatusNoContent)
	if after := read("alice"); !after[4].Read || after[3].Read {
		t.Fatalf("read mark not scoped to the selected event: %+v", after)
	}
	exec(t, db, "UPDATE repositories SET issues_enabled = FALSE WHERE id = 'watched'")
	if disabled := read("alice"); len(disabled) != 3 {
		t.Fatalf("disabled issue features still delivered: %+v", disabled)
	}
	exec(t, db, "UPDATE repositories SET issues_enabled = TRUE WHERE id = 'watched'")
	exec(t, db, "DELETE FROM repository_collaborators WHERE id = 'alice-grant'")
	if revoked := read("alice"); len(revoked) != 0 {
		t.Fatalf("notifications survived loss of private repository access: %+v", revoked)
	}
	call(http.MethodPut, "alice", readRoute, http.StatusNotFound)
	if err := SetRepositoryWatch(t.Context(), db, "watched", "alice", false); err != nil {
		t.Fatal(err)
	}
	var marks int64
	if err := db.Model(&notificationRead{}).Count(&marks).Error; err != nil || marks != 0 {
		t.Fatalf("read marks leaked after unwatch: %d, %v", marks, err)
	}
}
