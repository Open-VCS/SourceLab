package issueapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestTeamMilestoneCrossRepositoryProgressAndLifecycle(t *testing.T) {
	s, seed := newIssueTestStore(t)
	ctx := t.Context()
	owner := "owner-1"
	viewer := "guest-1"
	team := seed.orgID
	exec := func(q string, args ...any) {
		t.Helper()
		if err := s.orm.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := "2026-12-17T00:00:00Z"
	second, a, b := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec("INSERT INTO users(id,username,email,created_at) VALUES(?,?,?,?)", viewer, "guest", "guest@example.test", now)
	exec("UPDATE repositories SET visibility='public' WHERE id=?", seed.repository)
	exec("INSERT INTO repositories(id,project_id,owner_id,slug,name,visibility,created_at) VALUES(?,?,?,?,?,'private',?)", second, seed.projectID, "repo-owner-1", "second", "Second", now)
	for _, v := range [][4]string{{a, seed.repository, "Shared work", "open"}, {b, second, "Secret work", "closed"}} {
		exec("INSERT INTO issues(id,repository_id,author_id,title,body,state,created_at) VALUES(?,?,?,?,'',?,?)", v[0], v[1], owner, v[2], v[3], now)
	}
	local := uuid.NewString()
	exec("INSERT INTO milestones(id,repository_id,title,state,created_at) VALUES(?,?,?,'open',?)", local, seed.repository, "Repo-only", now)
	exec("INSERT INTO issue_milestones(issue_id,milestone_id) VALUES(?,?)", a, local)
	id, err := s.createTeamMilestone(ctx, team, owner, "Studio launch")
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range []string{a, a, b} {
		if err := s.linkTeamMilestone(ctx, team, owner, id, issue, true); err != nil {
			t.Fatal(err)
		}
	}
	verify := func(actor string, total, closed int) {
		t.Helper()
		got, err := s.listTeamMilestones(ctx, team, actor, 0)
		if err != nil || len(got.Items) != 1 || got.Items[0].Total != total || got.Items[0].Closed != closed {
			t.Fatalf("list: %+v %v", got, err)
		}
		items, err := s.teamMilestoneItems(ctx, team, actor, id, "", false, 0)
		if err != nil || len(items.Items) != total {
			t.Fatalf("items: %+v %v", items, err)
		}
	}
	verify(owner, 2, 1)
	verify(viewer, 2, 1)
	// Existing canonical guest role grants read on this Team's repos. An
	// unrecognised role is still a member, but receives no implicit repo grant.
	exec("UPDATE memberships SET role='unrecognised' WHERE user_id=?", viewer)
	verify(viewer, 1, 0)
	if _, err := s.teamMilestoneItems(ctx, team, viewer, id, "Secret", true, 0); !errors.Is(err, errForbidden) {
		t.Fatal(err)
	}
	if err := s.linkTeamMilestone(ctx, team, viewer, id, b, false); !errors.Is(err, errForbidden) {
		t.Fatal(err)
	}
	if _, err := s.listTeamMilestones(ctx, team, "repo-owner-1", 0); !errors.Is(err, errNotFound) {
		t.Fatal(err)
	}
	if err := s.updateTeamMilestone(ctx, team, owner, id, "Launch", "closed", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.updateTeamMilestone(ctx, team, owner, id, "Stale", "open", 1); !errors.Is(err, errConflict) {
		t.Fatal(err)
	}
	if err := s.linkTeamMilestone(ctx, team, owner, id, a, false); !errors.Is(err, errConflict) {
		t.Fatal(err)
	}
	if err := s.updateTeamMilestone(ctx, team, owner, id, "Launch", "open", 2); err != nil {
		t.Fatal(err)
	}
	exec("UPDATE repositories SET archived=TRUE WHERE id=?", second)
	verify(owner, 2, 1)
	if err := s.linkTeamMilestone(ctx, team, owner, id, b, false); !errors.Is(err, errNotFound) {
		t.Fatal(err)
	}
	exec("UPDATE repositories SET issues_enabled=FALSE WHERE id=?", second)
	verify(owner, 1, 0)
	var n int64
	if err := s.orm.Table("issue_milestones").Where("issue_id=? AND milestone_id=?", a, local).Count(&n).Error; err != nil || n != 1 {
		t.Fatal("local milestone changed", n, err)
	}
	if err := s.linkTeamMilestone(ctx, team, owner, id, a, false); err != nil {
		t.Fatal(err)
	}
	verify(owner, 0, 0)
	exec("UPDATE memberships SET role='guest' WHERE user_id=?", owner)
	if err := s.updateTeamMilestone(ctx, team, owner, id, "invalid", "open", 3); !errors.Is(err, errForbidden) {
		t.Fatal(err)
	}
	exec("UPDATE users SET suspended=TRUE WHERE id=?", viewer)
	if _, err := s.listTeamMilestones(ctx, team, viewer, 0); !errors.Is(err, errNotFound) {
		t.Fatal(err)
	}
}
func TestTeamMilestoneEndpointsRejectUnusableInput(t *testing.T) {
	s, seed := newIssueTestStore(t)
	mux := http.NewServeMux()
	registerTeamMilestones(mux, s, func(r *http.Request) (string, error) { return r.Header.Get("actor"), nil })
	for _, tc := range []struct {
		actor, method, suffix, body string
		status                      int
	}{
		{"", "GET", "", "", 401}, {"repo-owner-1", "GET", "", "", 404}, {"owner-1", "GET", "?page=oops", "", 400}, {"owner-1", "POST", "", "{}", 422}, {"owner-1", "POST", "", "{\"title\":\"X\",\"unknown\":1}", 400},
		{"owner-1", "GET", "/" + uuid.NewString() + "/issues?q=", "", 400}, {"owner-1", "DELETE", "/" + uuid.NewString() + "/issues/bad", "", 404},
	} {
		r := httptest.NewRequest(tc.method, "/api/v1/teams/"+seed.orgID+"/milestones"+tc.suffix, strings.NewReader(tc.body))
		r.Header.Set("actor", tc.actor)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s %s: %d %s", tc.method, tc.suffix, w.Code, w.Body.String())
		}
	}
}
