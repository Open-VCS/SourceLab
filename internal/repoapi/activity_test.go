package repoapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestRepositoryActivityCountsCurrentRetainedRecords(t *testing.T) {
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	repo, _ := insertRepositoryWithSlug(t, db, seed, "history", "private")
	other, _ := insertRepositoryWithSlug(t, db, seed, "other-history", "private")
	insert := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	day := func(repository, state, when string) {
		t.Helper()
		insert(`INSERT INTO issues (id,repository_id,author_id,title,body,state,created_at)
			VALUES (?,?,?,'Private issue title','Private body',?,?)`, uuid.NewString(), repository, seed.OwnerID, state, when)
		insert(`INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
			VALUES (?,?,?,'Private PR title','Private body',?,'test','main',?,?)`, uuid.NewString(), repository, seed.OwnerID, state, when, when)
	}
	day(other, "open", "2026-12-17T10:00:00Z")
	day(repo, "closed", "2026-11-18T00:00:00Z")
	day(repo, "open", "2026-11-17T23:59:59Z")
	day(repo, "open", "2026-12-18T00:00:00Z")
	day(repo, "open", "2026-12-17 12:00:00")
	insert(`UPDATE pull_requests SET state='deleted' WHERE repository_id=? AND created_at='2026-12-17 12:00:00'`, repo)
	for k, origin := range []string{"web", "baseline", "observed", "web"} {
		repository := repo
		if k == 3 {
			repository = other
		}
		insert(`INSERT INTO work_lore_revisions (id,repository_id,actor_id,origin,revision,title,occurred_at)
			VALUES (?,?,?,?,?,'Private commit message','2026-12-17T12:09:00Z')`, uuid.NewString(), repository, seed.OwnerID, origin, uuid.NewString())
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 1, 0, 0, 0, time.FixedZone("UTC+2", 2*60*60))
	read := func() repositoryActivityReport {
		t.Helper()
		got, ok, err := loadRepositoryActivity(t.Context(), orm, repo, seed.OwnerID, now)
		if !ok || err != nil || len(got.Days) != 30 || got.ObservedAt != "2026-12-17T23:00:00Z" {
			t.Fatalf("activity ok=%v err=%v report=%+v", ok, err, got)
		}
		return got
	}
	got := read()
	first, empty, last := got.Days[0], got.Days[1], got.Days[29]
	if first.Date != "2026-11-18" || first.WebCommits != 0 || *first.IssuesOpened != 1 || *first.PullsOpened != 1 ||
		empty.Date != "2026-11-19" || empty.WebCommits != 0 || *empty.IssuesOpened != 0 || *empty.PullsOpened != 0 ||
		last.Date != "2026-12-17" || last.WebCommits != 1 || *last.IssuesOpened != 1 || *last.PullsOpened != 0 {
		t.Fatalf("unexpected UTC activity boundaries or buckets: first=%+v empty=%+v last=%+v", first, empty, last)
	}
	insert(`UPDATE repositories SET issues_enabled=FALSE,pulls_enabled=FALSE,archived=TRUE WHERE id=?`, repo)
	for _, day := range read().Days {
		if day.IssuesOpened != nil || day.PullsOpened != nil {
			t.Fatalf("disabled feature is not a zero count: %+v", day)
		}
	}
	insert(`UPDATE users SET suspended=TRUE WHERE id=?`, seed.OwnerID)
	if _, ok, err := loadRepositoryActivity(t.Context(), orm, repo, seed.OwnerID, now); err != nil || ok {
		t.Fatalf("suspended administrator obtained a report: ok=%v err=%v", ok, err)
	}
}

func TestRepositoryActivityRequiresCurrentRepositoryAdmin(t *testing.T) {
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	repo, _ := insertRepositoryWithSlug(t, db, seed, "activity-privacy", "private")
	pub, _ := insertRepositoryWithSlug(t, db, seed, "public-activity", "public")
	mux := http.NewServeMux()
	// No Lore is available; analytics must only count SourceLab records.
	RegisterWithOptions(mux, db, testUserID, nil, Options{})
	check := func(repo, user string, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repo+"/activity", user, nil)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("activity read: status=%d want=%d headers=%v body=%s", rec.Code, want, rec.Header(), rec.Body)
		}
		return rec
	}
	check(pub, "", http.StatusUnauthorized)
	check(pub, seed.OutsiderID, http.StatusForbidden)
	check(repo, seed.OutsiderID, http.StatusNotFound)
	check(uuid.NewString(), seed.OutsiderID, http.StatusNotFound)
	empty := decode[repositoryActivityReport](t, check(repo, seed.OwnerID, http.StatusOK))
	if len(empty.Days) != 30 || empty.Days[29].WebCommits != 0 || *empty.Days[29].IssuesOpened != 0 || *empty.Days[29].PullsOpened != 0 {
		t.Fatalf("fresh repository must have actual zeros: %+v", empty)
	}
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES (?,?,?,'admin',?)`, id, repo, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	check(repo, seed.OutsiderID, http.StatusOK)
	if _, err := db.Exec("UPDATE repository_collaborators SET role='read' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	check(repo, seed.OutsiderID, http.StatusForbidden)
	if _, err := db.Exec("UPDATE repositories SET provisioning_state='deleting' WHERE id=?", repo); err != nil {
		t.Fatal(err)
	}
	check(repo, seed.OwnerID, http.StatusNotFound)
}
