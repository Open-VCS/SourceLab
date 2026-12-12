package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/store"
)

type teamFixtureResponse struct {
	ID                string   `json:"id"`
	Revision          string   `json:"revision"`
	Name              string   `json:"name"`
	Memberships       []string `json:"membership_ids"`
	Repositories      []string `json:"repository_ids"`
	OwnerMembershipID string   `json:"owner_membership_id"`
	CreatorUserID     string   `json:"creator_user_id"`
}

func TestOfficialAccessGroupStockLoreAndLifecycle(t *testing.T) {
	binary, server := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore CLI/loreserver required")
	}
	d := startMirrorInstance(t, binary, server)
	a, b := d.create(t, "team-one"), d.create(t, "team-two")
	d.seed(t, a, "base.txt", []byte("editable"))
	d.seed(t, b, "base.txt", []byte("other"))
	member := newSessionClient(t, d.webURL)
	memberID := member.register(t, "teams-member", "teams-member@example.test", "disposable-strong-password")
	teamsPath := "/api/v1/teams/" + mirrorTeamNamespaceID + "/access-groups"
	memberPath := "/api/v1/teams/" + mirrorTeamNamespaceID + "/members"
	req := func(client *sessionClient, method, endpoint string, input any, expect int) []byte {
		t.Helper()
		got, data := client.request(t, method, endpoint, input)
		if got != expect {
			t.Fatalf("%s %s = %d, want %d: %s", method, endpoint, got, expect, data)
		}
		return data
	}
	addMember := func() string {
		t.Helper()
		var result struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(req(d.owner, http.MethodPost, memberPath, map[string]string{"username": "teams-member", "role": "guest"}, 201), &result); err != nil || result.ID == "" {
			t.Fatalf("decode member: %v %+v", err, result)
		}
		return result.ID
	}
	membership := addMember()
	req(member, http.MethodGet, teamsPath, nil, 403)
	req(member, http.MethodPost, teamsPath, map[string]string{"name": "Unauthorized"}, 403)
	initial := req(d.owner, http.MethodGet, teamsPath, nil, 200)
	if !strings.Contains(string(initial), a.ID) || !strings.Contains(string(initial), b.ID) {
		t.Fatalf("repository selection did not use real teamNamespace repositories: %s", initial)
	}
	var ownerMembership string
	teamInput := func(name, revision, memberID, repoID string, gen int, grant bool) map[string]any {
		repos := []map[string]any{}
		if grant {
			repos = append(repos, map[string]any{"id": repoID, "generation": gen})
		}
		payload := map[string]any{"name": name, "membership_ids": []string{memberID}, "repositories": repos}
		if revision != "" {
			payload["revision"] = revision
			payload["membership_ids"] = []string{ownerMembership, memberID}
		}
		return payload
	}
	decode := func(raw []byte) teamFixtureResponse {
		t.Helper()
		var team teamFixtureResponse
		if err := json.Unmarshal(raw, &team); err != nil || team.ID == "" || team.Revision == "" {
			t.Fatalf("decode team: %v: %s", err, raw)
		}
		return team
	}
	team := decode(req(d.owner, http.MethodPost, teamsPath, teamInput("Level-Design", "", membership, a.ID, 0, true), 201))
	ownerMembership = team.OwnerMembershipID
	if ownerMembership == "" || team.CreatorUserID == "" || ownerMembership == membership ||
		!slices.Contains(team.Memberships, ownerMembership) || !slices.Contains(team.Memberships, membership) {
		t.Fatalf("team did not enroll the creator in addition to the selected member: %+v", team)
	}
	teamPath := teamsPath + "/" + team.ID
	req(d.owner, http.MethodPost, teamsPath, teamInput("level-design", "", membership, a.ID, 0, true), 409)
	check := func(repo mirrorRepo, write bool) {
		t.Helper()
		var acl struct {
			View  bool `json:"can_view"`
			Write bool `json:"can_write"`
			Admin bool `json:"can_admin"`
		}
		body := req(member, http.MethodGet, "/api/v1/repos/"+repo.ID+"/permissions", nil, 200)
		if err := json.Unmarshal(body, &acl); err != nil || !acl.View || acl.Write != write || acl.Admin {
			t.Fatalf("unexpected permissions %s: %v", body, err)
		}
	}
	check(a, true)
	check(b, false)
	req(member, http.MethodPost, "/api/v1/repos/"+a.ID+"/issues", map[string]string{"title": "Team issue", "body": "in selected repository"}, 201)
	req(member, http.MethodPost, "/api/v1/repos/"+b.ID+"/issues", map[string]string{"title": "No access", "body": "outside selected repository"}, 403)
	root := t.TempDir()
	home, ownerHome := filepath.Join(root, "member-home"), filepath.Join(root, "owner-home")
	remote := func(repo mirrorRepo) string { return d.loreURL + "/" + repo.Native }
	mirrorLogin(t, binary, root, home, d.ca, d.webURL, remote(a), member.createManagedToken(t, "team-native"))
	mirrorLogin(t, binary, root, ownerHome, d.ca, d.webURL, remote(a), d.owner.createManagedToken(t, "team-owner"))
	clone := func(repo mirrorRepo, principalHome, name string) string {
		dir := filepath.Join(root, name)
		mirrorCLI(t, binary, root, principalHome, d.ca, "clone", remote(repo), dir)
		return dir
	}
	commit := func(dir, name string) {
		mirrorWrite(t, filepath.Join(dir, name), []byte(name))
		mirrorCLI(t, binary, dir, home, d.ca, "stage", name)
		mirrorCLI(t, binary, dir, home, d.ca, "commit", "Team fixture "+name)
	}
	deny := func(dir string, args ...string) {
		t.Helper()
		raw, err := e2eLoreRunErr(binary, dir, home, d.ca, args...)
		if err == nil || !loreAuthorizationDenied(raw) {
			t.Fatalf("expected denied native %v: %v %s", args, err, raw)
		}
	}
	selected := clone(a, home, "selected")
	other := clone(b, home, "other")
	ownerClone := clone(a, ownerHome, "owner")
	branch := mirrorField(t, mirrorCLI(t, binary, root, ownerHome, d.ca, "repository", "info", remote(a)), "repositoryData", "defaultBranch")
	branch = strings.TrimSpace(branch)
	commit(selected, "writer.txt")
	mirrorCLI(t, binary, selected, home, d.ca, "push")
	commit(other, "off-repo.txt")
	deny(other, "push")
	mirrorCLI(t, binary, ownerClone, ownerHome, d.ca, "--remote", "branch", "protect", branch)
	deny(selected, "--remote", "branch", "unprotect", branch)
	commit(selected, "protected.txt")
	deny(selected, "push")
	mirrorCLI(t, binary, ownerClone, ownerHome, d.ca, "--remote", "branch", "unprotect", branch)

	renamed := decode(req(d.owner, http.MethodPut, teamPath, teamInput("Engine", team.Revision, membership, a.ID, 0, true), 200))
	if renamed.ID != team.ID {
		t.Fatal("rename changed stable team ID")
	}
	req(d.owner, http.MethodPut, teamPath, teamInput("stale", team.Revision, membership, a.ID, 0, true), 409)
	team = decode(req(d.owner, http.MethodPut, teamPath, teamInput("Engine", renamed.Revision, membership, a.ID, 0, false), 200))
	check(a, false)
	deny(selected, "push")
	clone(a, home, "read-after-revoke")
	team = decode(req(d.owner, http.MethodPut, teamPath, teamInput("Engine", team.Revision, membership, a.ID, 0, true), 200))
	check(a, true)

	req(d.owner, http.MethodPatch, "/api/v1/repos/"+a.ID, map[string]bool{"archived": true}, 200)
	req(d.owner, http.MethodPatch, "/api/v1/repos/"+a.ID, map[string]bool{"archived": false}, 200)
	check(a, false)
	deny(selected, "push")
	req(d.owner, http.MethodPut, teamPath, teamInput("stale-repository", team.Revision, membership, a.ID, 0, true), 409)
	team = decode(req(d.owner, http.MethodPut, teamPath, teamInput("Engine", team.Revision, membership, a.ID, 1, true), 200))
	check(a, true)
	req(d.owner, http.MethodDelete, memberPath+"/"+membership, nil, 204)
	replacement := addMember()
	if membership == replacement {
		t.Fatal("teamNamespace member ID was reused")
	}
	check(a, false)
	req(d.owner, http.MethodPut, teamPath, teamInput("stale-member", team.Revision, membership, a.ID, 1, true), 409)
	team = decode(req(d.owner, http.MethodPut, teamPath, teamInput("Engine", team.Revision, replacement, a.ID, 1, true), 200))
	check(a, true)
	recipient := newSessionClient(t, d.webURL)
	recipientID := recipient.register(t, "team-recipient", "team-recipient@example.test", "disposable-strong-password")
	req(d.owner, http.MethodPost, "/api/v1/repos/"+a.ID+"/transfer", map[string]string{"user_id": recipientID}, 200)
	check(a, false)
	deny(selected, "push")
	req(d.owner, http.MethodPut, teamPath, teamInput("stale-owner", team.Revision, replacement, a.ID, 1, true), 409)
	team = decode(req(d.owner, http.MethodPut, teamPath, teamInput("Engine", team.Revision, replacement, a.ID, 2, true), 200))
	check(a, true)
	req(d.owner, http.MethodDelete, teamPath+"?revision="+team.Revision, nil, 204)
	check(a, false)
	deny(selected, "push")

	// Verify clean disposal on real account and teamNamespace deletions.
	team = decode(req(d.owner, http.MethodPost, teamsPath, teamInput("Cleanup", "", replacement, a.ID, 2, true), 201))
	db, err := store.Open(t.Context(), "sqlite://"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	empty := func(query, id string) {
		t.Helper()
		var count int
		if err := db.QueryRow(query, id).Scan(&count); err != nil || count != 0 {
			t.Fatalf("stale team state %q=%d: %v", query, count, err)
		}
	}
	// This authenticated team lifecycle test goes through the same protected
	// account removal contract as the Users page.
	deleteUserPath := "/api/v1/admin/users/" + memberID
	req(d.owner, http.MethodDelete, deleteUserPath, nil, 400)
	req(d.owner, http.MethodDelete, deleteUserPath, map[string]string{
		"confirmation": "teams-member", "current_password": "disposable-strong-password",
	}, 204)
	empty("SELECT COUNT(*) FROM access_group_members WHERE membership_id=?", replacement)
	req(d.owner, http.MethodDelete, "/api/v1/teams/"+mirrorTeamNamespaceID, nil, 204)
	empty("SELECT COUNT(*) FROM access_group_repositories WHERE access_group_id=?", team.ID)
	empty("SELECT COUNT(*) FROM access_groups WHERE id=?", team.ID)
}
