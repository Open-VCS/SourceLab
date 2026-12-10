package workfeed

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestContributionPrivacyAndAttribution(t *testing.T) {
	db := database(t)
	exec(t, db, "ALTER TABLE users ADD COLUMN suspended BOOLEAN NOT NULL DEFAULT FALSE")
	exec(t, db, "CREATE TABLE personal_profiles (user_id TEXT PRIMARY KEY, published BOOLEAN NOT NULL)")
	now := time.Now().UTC()
	day := now.Format(time.DateOnly)
	when := day + "T00:00:00Z"
	project := "project-org-other"
	addRepo(t, db, "public", "bob", project, "public", "active")
	addRepo(t, db, "alice-private", "alice", project, "private", "active")
	addRepo(t, db, "removed", "bob", project, "private", "active")
	addRepo(t, db, "pending", "alice", project, "public", "pending")
	addIssue(t, db, "Opened", "public", "alice", when)
	addIssue(t, db, "Secret owned", "alice-private", "alice", when)
	addIssue(t, db, "Not active", "pending", "alice", when)
	addIssue(t, db, "No access", "removed", "alice", when)
	addIssue(t, db, "Bob's issue", "public", "bob", when)
	addIssue(t, db, "Outside", "public", "alice", now.AddDate(0, 0, -365).Format(time.RFC3339Nano))
	addIssue(t, db, "Future", "public", "alice", now.AddDate(0, 0, 1).Format(time.RFC3339Nano))
	exec(t, db, "INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES ('grant','alice-private','bob','read',?)", when)
	for i, origin := range []string{"web", "observed", "baseline"} {
		exec(t, db, `INSERT INTO work_lore_revisions (id,repository_id,actor_id,origin,revision,title,occurred_at)
 VALUES (?,?,?,?,?,?,?)`, fmt.Sprint(i), "public", "alice", origin, fmt.Sprintf("%064d", i+1), origin, when)
	}
	exec(t, db, "INSERT INTO pull_requests (id,repository_id,author_id,title,state,created_at) VALUES ('pr','public','alice','Public PR','open',?)", when)
	for i, kind := range []string{"review", "comment"} {
		exec(t, db, `INSERT INTO pull_request_discussion (id,pull_request_id,author_id,body,kind,verdict,occurred_at)
 VALUES (?,'pr','alice','never serialize this',?,'comment',?)`, fmt.Sprint(i), kind, when)
	}

	server := registered(db)
	public := "/api/v1/users/alice/contributions"
	owner := "/api/v1/user/profile/contributions"
	get := func(path, viewer string, expected int) contributionPage {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-Test-Caller", viewer)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != expected {
			t.Fatalf("%s as %s: %d (want %d) %s", path, viewer, rec.Code, expected, rec.Body)
		}
		if rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("activity response can be cached")
		}
		if strings.Contains(rec.Body.String(), "never serialize this") {
			t.Fatal("discussion body was returned")
		}
		var result contributionPage
		if rec.Code == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	get(public, "", 404)
	get(public, "alice", 404)
	get(owner, "", 401)
	private := get(owner, "alice", 200)
	if len(private.Days) != 1 || private.Days[0] != (contributionDay{day, 5}) || len(private.Items) != 5 {
		t.Fatalf("owner activity: %+v", private)
	}

	exec(t, db, "INSERT INTO personal_profiles VALUES ('alice',TRUE)")
	for _, viewer := range []string{"", "bob", "alice"} {
		shown := get(public, viewer, 200)
		if len(shown.Days) != 1 || shown.Days[0] != (contributionDay{day, 4}) || len(shown.Items) != 4 {
			t.Fatalf("public activity as %q: %+v", viewer, shown)
		}
		for _, event := range shown.Items {
			if event.Repository != "bob/public" || !strings.HasPrefix(event.Href, "/") {
				t.Fatalf("private or bad event in public response: %+v", event)
			}
		}
	}
	get(public+"?month=1900-01", "", 400)
	get(public+"?month="+day[:7]+"&month="+day[:7], "", 400)
	exec(t, db, "UPDATE personal_profiles SET published = FALSE WHERE user_id = 'alice'")
	get(public, "", 404)
	exec(t, db, "UPDATE users SET suspended = TRUE WHERE id = 'alice'")
	get(owner, "alice", 404)
}

func TestContributionTimelineLimitDoesNotChangeCalendarCounts(t *testing.T) {
	db := database(t)
	exec(t, db, "ALTER TABLE users ADD COLUMN suspended BOOLEAN NOT NULL DEFAULT FALSE")
	exec(t, db, "CREATE TABLE personal_profiles (user_id TEXT PRIMARY KEY, published BOOLEAN NOT NULL)")
	addRepo(t, db, "releases", "alice", "project-org-other", "public", "active")
	for i := 0; i < monthActivityLimit+4; i++ {
		addIssue(t, db, fmt.Sprintf("issue-%02d", i), "releases", "alice", "2026-12-03T08:30:00Z")
	}
	addIssue(t, db, "earlier_month", "releases", "alice", "2026-11-03T08:30:00Z")
	result, err := loadContributions(t.Context(), db, "", "alice", "2026-01-01", "2026-12-09", "2026-12")
	if err != nil || !result.HasMore || len(result.Items) != monthActivityLimit || len(result.Days) != 2 || result.Days[1].Count != monthActivityLimit+4 {
		t.Fatalf("calendar detail cap: %+v, %v", result, err)
	}
}
