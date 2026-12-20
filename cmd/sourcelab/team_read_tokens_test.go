package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/opaquebearer"
	"github.com/Open-VCS/SourceLab/internal/teamreadapi"
	"github.com/google/uuid"
)

func TestTeamReportingTokenBoundariesAndLifecycle(t *testing.T) {
	app, manager, db := serveWebPolicyFixture(t, "")
	const password = "disposable-fixture-password"
	admin, owner, successor := newSessionClient(t, app.URL), newSessionClient(t, app.URL), newSessionClient(t, app.URL)
	adminID := admin.register(t, "reportingadmin", "admin@reporting.test", password)
	ownerID := owner.register(t, "reportingowner", "owner@reporting.test", password)
	successorID := successor.register(t, "reportingnext", "next@reporting.test", password)
	execSQL := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	const timestamp = "2026-12-01T00:00:00Z"
	team, project, otherTeam, otherProject := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	member, successorMember := uuid.NewString(), uuid.NewString()
	for _, pair := range []struct{ team, project, slug string }{{team, project, "readonly-group"}, {otherTeam, otherProject, "other-group"}} {
		execSQL("INSERT INTO teams(id,slug,name,created_at) VALUES (?,?,?,?)", pair.team, pair.slug, pair.slug, timestamp)
		execSQL("INSERT INTO projects(id,team_id,slug,name,created_at) VALUES (?,?,?,?,?)", pair.project, pair.team, "main", "Main", timestamp)
	}
	execSQL("INSERT INTO memberships(id,team_id,user_id,role,created_at) VALUES(?,?,?,'owner',?)", member, team, ownerID, timestamp)
	execSQL("INSERT INTO memberships(id,team_id,user_id,role,created_at) VALUES(?,?,?,'maintainer',?)", successorMember, team, successorID, timestamp)
	addRepo := func(project, slug, actor, visibility string) (id, issue string) {
		t.Helper()
		id, issue = uuid.NewString(), uuid.NewString()
		execSQL(`INSERT INTO repositories(id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
			VALUES (?,?,?,?,?,?,?,?,'active',?)`, id, project, uuid.NewString(), actor, slug, visibility, strings.ReplaceAll(uuid.NewString(), "-", ""), "test/"+slug, timestamp)
		execSQL(`INSERT INTO issues(id,repository_id,author_id,title,body,state,created_at) VALUES(?,?,?,?,?,'open',?)`, issue, id, actor, "issue-"+slug, "reporting fixture", timestamp)
		return id, issue
	}
	first, firstIssue := addRepo(project, "first-private", ownerID, "private")
	second, secondIssue := addRepo(project, "second-private", ownerID, "private")
	external, _ := addRepo(otherProject, "external-public", adminID, "public")
	base := "/api/v1/teams/" + team + "/access-tokens"
	machine := "/api/v1/teams/" + team + "/automation/repos"
	issues := "team:issues:read"
	list := "team:repositories:read"
	firstPath := machine + "/" + first + "/issues"
	secondPath := machine + "/" + second + "/issues"

	read := func(raw, method, path string, want int) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, app.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if raw != "" {
			req.Header.Set("Authorization", "Bearer "+raw)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, res.StatusCode, want, body)
		}
		if res.Header.Get("Cache-Control") != "private, no-store" || res.Header.Get("Set-Cookie") != "" ||
			raw != "" && strings.Contains(string(body), raw) {
			t.Fatal("reporting response violated the cookie or secret boundary")
		}
		return string(body)
	}
	type minted struct{ ID, Token string }
	issue := func(c *sessionClient, repos, scopes []string, replace string, want int) minted {
		t.Helper()
		var out minted
		code, body := c.request(t, http.MethodPost, base, map[string]any{
			"name": "scheduled report", "repository_ids": repos, "scopes": scopes, "expires_in_days": 1, "replace_token_id": replace,
		})
		if code != want {
			t.Fatalf("issue reporting token returned %d, want %d: %s", code, want, body)
		}
		if want == 201 && (json.Unmarshal(body, &out) != nil || !opaquebearer.ValidID(out.ID) || !strings.HasPrefix(out.Token, teamreadapi.Prefix)) {
			t.Fatal("issue did not return a valid one-time credential")
		}
		return out
	}
	read("", http.MethodGet, machine, 401)
	issue(admin, []string{first}, []string{issues}, "", 403)
	issue(successor, []string{first}, []string{issues}, "", 403)
	csrf := owner.csrf
	owner.csrf = ""
	issue(owner, []string{first}, []string{issues}, "", 403)
	owner.csrf = csrf
	issue(owner, []string{first, external}, []string{issues}, "", 404)
	issue(owner, []string{first, first}, []string{issues}, "", 422)
	issue(owner, []string{first}, []string{"team:issues:write"}, "", 422)
	status, choices := owner.request(t, http.MethodGet, base+"/repositories?q=private", nil)
	if status != 200 || !strings.Contains(string(choices), first) || !strings.Contains(string(choices), second) || strings.Contains(string(choices), external) {
		t.Fatalf("incorrect management choices: %d %s", status, choices)
	}

	listOnly := issue(owner, []string{first}, []string{list}, "", 201)
	proof := read(listOnly.Token, http.MethodGet, machine, 200)
	if !strings.Contains(proof, first) || strings.Contains(proof, second) || strings.Contains(proof, external) {
		t.Fatal("roster exceeded selected repository")
	}
	read(listOnly.Token, http.MethodGet, firstPath, 401)
	issueOnly := issue(owner, []string{first, second}, []string{issues}, "", 201)
	read(issueOnly.Token, http.MethodGet, machine, 401)
	body := read(issueOnly.Token, http.MethodGet, firstPath+"/"+firstIssue, 200)
	if !strings.Contains(body, "issue-first-private") {
		t.Fatal("expected private issue was not returned")
	}
	read(issueOnly.Token, http.MethodGet, firstPath+"/"+secondIssue, 404)
	read(issueOnly.Token, http.MethodPost, firstPath, 401)
	read(issueOnly.Token, http.MethodGet, "/api/v1/auth/me", 401)
	read(issueOnly.Token, http.MethodGet, "/api/v1/repos/"+first, 401)
	read(issueOnly.Token, http.MethodGet, "/api/v1/teams/"+otherTeam+"/automation/repos", 401)

	future, _ := addRepo(project, "future-private", ownerID, "private")
	read(issueOnly.Token, http.MethodGet, machine+"/"+future+"/issues", 401)
	execSQL("UPDATE repositories SET issues_enabled=FALSE WHERE id=?", first)
	read(issueOnly.Token, http.MethodGet, firstPath, 404)
	execSQL("UPDATE repositories SET issues_enabled=TRUE WHERE id=?", first)
	read(issueOnly.Token, http.MethodGet, firstPath, 200)

	issue(owner, []string{external}, []string{issues}, issueOnly.ID, 404)
	read(issueOnly.Token, http.MethodGet, firstPath, 200)
	rotated := issue(owner, []string{first, second}, []string{list, issues}, issueOnly.ID, 201)
	read(issueOnly.Token, http.MethodGet, firstPath, 401)
	read(rotated.Token, http.MethodGet, firstPath, 200)
	drillJSON(t, owner, http.MethodDelete, base+"/"+rotated.ID+"/repositories/"+first, nil, nil, 204)
	read(rotated.Token, http.MethodGet, firstPath, 401)
	read(rotated.Token, http.MethodGet, secondPath, 200)
	freshConsent := issue(owner, []string{first}, []string{issues}, "", 201)
	read(rotated.Token, http.MethodGet, firstPath, 401)
	read(freshConsent.Token, http.MethodGet, firstPath, 200)

	for _, action := range []string{"archive", "unarchive"} {
		drillJSON(t, owner, http.MethodPost, "/api/v1/repos/"+second+"/"+action, nil, nil, 200)
		read(rotated.Token, http.MethodGet, secondPath, 401)
	}
	drillJSON(t, owner, http.MethodPost, "/api/v1/repos/"+first+"/transfer", map[string]string{"user_id": successorID}, nil, 200)
	read(freshConsent.Token, http.MethodGet, firstPath, 401)
	newAccess := issue(owner, []string{first}, []string{issues}, "", 201)
	read(newAccess.Token, http.MethodGet, firstPath, 200)

	transfer := "/api/v1/teams/" + team + "/ownership-transfer"
	drillJSON(t, owner, http.MethodPost, transfer, map[string]string{"membership_id": successorMember, "confirm_username": "reportingnext"}, nil, 200)
	read(newAccess.Token, http.MethodGet, firstPath, 401)
	drillJSON(t, successor, http.MethodPost, transfer, map[string]string{"membership_id": member, "confirm_username": "reportingowner"}, nil, 200)
	read(newAccess.Token, http.MethodGet, firstPath, 401)

	expires := issue(owner, []string{first}, []string{issues}, "", 201)
	execSQL("UPDATE team_read_tokens SET expires_at=? WHERE id=?", time.Now().UTC().Unix()-1, expires.ID)
	read(expires.Token, http.MethodGet, firstPath, 401)
	final := issue(owner, []string{first}, []string{issues}, "", 201)
	drillJSON(t, owner, http.MethodDelete, base+"/"+final.ID, nil, nil, 204)
	read(final.Token, http.MethodGet, firstPath, 401)

	suspended := issue(owner, []string{first}, []string{issues}, "", 201)
	for _, value := range []bool{true, false} {
		drillJSON(t, admin, http.MethodPatch, "/api/v1/admin/users/"+ownerID, map[string]bool{"suspended": value}, nil, 200)
		read(suspended.Token, http.MethodGet, firstPath, 401)
	}

	var auditCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_audit_events WHERE action IN ('grant_team_reporting_token','revoke_team_reporting_token','revoke_team_reporting_grant') AND actor_id=?", ownerID).Scan(&auditCount); err != nil || auditCount < 10 {
		t.Fatalf("expected minimal per-repository audit, found %d, %v", auditCount, err)
	}
	owner = newSessionClient(t, app.URL)
	drillJSON(t, owner, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "owner@reporting.test", "password": password}, nil, 200)
	owner.csrf = owner.cookie("sourcelab_csrf")
	terms := issue(owner, []string{first}, []string{issues}, "", 201)
	markdown, _ := json.Marshal("# Reporting terms")
	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.WebPolicyRequiredKey: json.RawMessage("true"),
		instanceconfig.WebPolicyMarkdownKey: markdown,
	}); err != nil {
		t.Fatal(err)
	}
	read(terms.Token, http.MethodGet, firstPath, 403)
}
