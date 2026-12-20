package adminapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/google/uuid"
)

func TestAdminTeamDirectory(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("operator", "operator@example.test", "password-operator")
	owner := env.register("member", "member@example.test", "password-member")
	suspended := env.register("suspended", "suspended@example.test", "password-suspended")
	const route = "/api/v1/admin/teams"
	request := func(path string, actor testClient, status int) teamDirectoryPage {
		t.Helper()
		rec := env.request(http.MethodGet, path, actor, nil)
		if rec.Code != status || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s returned %d, expected %d: %s", path, rec.Code, status, rec.Body)
		}
		if rec.Code != http.StatusOK {
			return teamDirectoryPage{}
		}
		for _, forbidden := range []string{owner.Email, owner.UserID, owner.Username + "@", suspended.Email, "private-repository-name", "secret-storage-name"} {
			if strings.Contains(rec.Body.String(), forbidden) {
				t.Fatalf("directory leaked %q: %s", forbidden, rec.Body)
			}
		}
		return decodeJSONBody[teamDirectoryPage](t, rec)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := env.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	request(route, testClient{}, http.StatusUnauthorized)
	request(route, owner, http.StatusForbidden)
	empty := request(route, admin, http.StatusOK)
	if empty.Items == nil || len(empty.Items) != 0 || empty.Next != nil {
		t.Fatalf("invalid empty response %+v", empty)
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	personal, studio, prefix := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, row := range []struct{ id, slug, name string }{
		{personal, accountnamespace.DefaultNamespaceSlug(owner.UserID), "Personal"},
		{studio, "studio", "Studio_Assets"},
		{prefix, "default-platform", "Platform"},
	} {
		exec("INSERT INTO teams(id,slug,name,created_at) VALUES (?,?,?,?)", row.id, row.slug, row.name, stamp)
	}
	exec("UPDATE users SET suspended=TRUE WHERE id=?", suspended.UserID)
	for _, m := range []struct{ team, user string }{{personal, owner.UserID}, {studio, owner.UserID}, {studio, suspended.UserID}} {
		exec("INSERT INTO memberships(id,team_id,user_id,role,created_at) VALUES (?,?,?,'owner',?)", uuid.NewString(), m.team, m.user, stamp)
	}
	project := uuid.NewString()
	exec("INSERT INTO projects(id,team_id,slug,name,created_at) VALUES (?,?,'art','Art',?)", project, studio, stamp)
	exec(`INSERT INTO repositories(id,project_id,storage_id,owner_id,slug,visibility,archived,lore_remote_name,provisioning_state,created_at)
	    VALUES (?,?,?,?,'private-repository-name','private',TRUE,'secret-storage-name','active',?)`, uuid.NewString(), project, uuid.NewString(), owner.UserID, stamp)
	exec(`INSERT INTO repositories(id,project_id,storage_id,owner_id,slug,visibility,archived,lore_remote_name,provisioning_state,created_at)
	    VALUES (?,?,?,?,'failed-provisioning','private',FALSE,'other-storage-name','failed',?)`, uuid.NewString(), project, uuid.NewString(), owner.UserID, stamp)

	initial := request(route, admin, http.StatusOK)
	if len(initial.Items) != 2 || initial.Items[0].ID != prefix || initial.Items[1].ID != studio {
		t.Fatalf("unexpected Team projection: %+v", initial)
	}
	got := initial.Items[1]
	if got.ActiveMemberCount != 1 || got.ActiveOwnerCount != 1 || got.RepositoryCount != 1 {
		t.Fatalf("wrong counts: %+v", got)
	}
	stats := decodeJSONBody[statsResponse](t, env.request(http.MethodGet, "/api/v1/admin/stats", admin, nil))
	if stats.Teams != 2 {
		t.Fatalf("overview disagrees: %+v", stats)
	}
	if p := request(route+"?q=_", admin, http.StatusOK); len(p.Items) != 1 || p.Items[0].ID != studio {
		t.Fatalf("wildcard not matched literally: %+v", p)
	}
	unicodeName := strings.Repeat("界", 128)
	unicodeTeam := uuid.NewString()
	exec("INSERT INTO teams(id,slug,name,created_at) VALUES (?,?,?,?)", unicodeTeam, "unicode-team", unicodeName, stamp)
	if p := request(route+"?q="+url.QueryEscape(unicodeName), admin, http.StatusOK); len(p.Items) != 1 || p.Items[0].ID != unicodeTeam {
		t.Fatalf("valid Unicode query did not find the Team: %+v", p)
	}
	request(route+"?q="+url.QueryEscape(unicodeName+"界"), admin, http.StatusBadRequest)
	request(route+"?q=%FF", admin, http.StatusBadRequest)
	request(route+"?q="+strings.Repeat("x", 129), admin, http.StatusBadRequest)
	request(route+"?after="+strings.Repeat("x", 256), admin, http.StatusBadRequest)

	for i := range teamDirectoryPageSize {
		slug := fmt.Sprintf("studio-%02d", i)
		exec("INSERT INTO teams(id,slug,name,created_at) VALUES (?,?,?,?)", uuid.NewString(), slug, slug, stamp)
	}
	first := request(route+"?q=studio", admin, http.StatusOK)
	if len(first.Items) != 25 || first.Next == nil || *first.Next != "studio-23" {
		t.Fatalf("bad first page: %+v", first)
	}
	last := request(route+"?q=studio&after="+url.QueryEscape(*first.Next), admin, http.StatusOK)
	if len(last.Items) != 1 || last.Items[0].Slug != "studio-24" || last.Next != nil {
		t.Fatalf("bad tail: %+v", last)
	}
	request(route, owner, http.StatusForbidden)
}
