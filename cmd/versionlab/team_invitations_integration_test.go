package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestOfficialTeamInvitationGrantsOnlySelectedRepository(t *testing.T) {
	binary, server := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore CLI/loreserver required")
	}
	d := startMirrorInstance(t, binary, server)
	assigned, unrelated := d.create(t, "invited-art"), d.create(t, "private-code")
	d.seed(t, assigned, "base.txt", []byte("art base"))
	d.seed(t, unrelated, "base.txt", []byte("code base"))
	client := newSessionClient(t, d.webURL)
	client.register(t, "invited-member", "invited-member@example.test", "disposable-strong-password")
	request := func(who *sessionClient, method, path string, body any, expected int) []byte {
		t.Helper()
		code, raw := who.request(t, method, path, body)
		if code != expected {
			t.Fatalf("%s %s = %d, expected %d: %s", method, path, code, expected, raw)
		}
		return raw
	}
	org := "/api/v1/teams/" + mirrorTeamNamespaceID
	var team teamFixtureResponse
	payload := map[string]any{"name": "Art", "repositories": []map[string]any{{"id": assigned.ID, "generation": 0}}}
	raw := request(d.owner, http.MethodPost, org+"/access-groups", payload, 201)
	if err := json.Unmarshal(raw, &team); err != nil || team.ID == "" {
		t.Fatalf("team fixture: %v %s", err, raw)
	}
	const configPath = "/api/v1/admin/configuration"
	var config instanceconfig.Snapshot
	drillJSON(t, d.owner, http.MethodGet, configPath, nil, &config, 200)
	update := map[string]any{"revision": config.Revision, "changes": map[string]int{instanceconfig.TeamInvitationLifetimeKey: 3}}
	drillJSON(t, client, http.MethodPatch, configPath, update, nil, 403)
	drillJSON(t, d.owner, http.MethodPatch, configPath, update, nil, 200)

	invite := map[string]string{"username": "invited-member", "role": "guest", "access_group_id": team.ID, "access_group_revision": team.Revision}
	sentAt := time.Now()
	request(d.owner, http.MethodPost, org+"/invitations", invite, 204)
	permissions := func(repo mirrorRepo) string { return "/api/v1/repos/" + repo.ID + "/permissions" }
	request(client, http.MethodGet, permissions(assigned), nil, 404)

	inboxPath := "/api/v1/user/team-invitations"
	var inbox []struct {
		ID        string
		ExpiresAt int64 `json:"expires_at"`
	}
	raw = request(client, http.MethodGet, inboxPath, nil, 200)
	if err := json.Unmarshal(raw, &inbox); err != nil || len(inbox) != 1 || inbox[0].ID == "" {
		t.Fatalf("invitation fixture: %v %s", err, raw)
	}
	if expiry := inbox[0].ExpiresAt; expiry < sentAt.Add(3*time.Hour).Unix() || expiry > time.Now().Add(3*time.Hour).Unix() {
		t.Fatalf("Team invitation expiry did not reflect the live 3-hour policy: %d", expiry)
	}
	request(client, http.MethodPost, inboxPath+"/"+inbox[0].ID+"/accept", nil, 204)
	for repo, writes := range map[mirrorRepo]bool{assigned: true, unrelated: false} {
		var acl struct {
			View  bool `json:"can_view"`
			Write bool `json:"can_write"`
			Admin bool `json:"can_admin"`
		}
		raw = request(client, http.MethodGet, permissions(repo), nil, 200)
		if err := json.Unmarshal(raw, &acl); err != nil || !acl.View || acl.Write != writes || acl.Admin {
			t.Fatalf("unexpected permissions on %s: %v %s", repo.Native, err, raw)
		}
	}

	root := t.TempDir()
	home := filepath.Join(root, "cli")
	assignedURL := d.loreURL + "/" + assigned.Native
	mirrorLogin(t, binary, root, home, d.ca, d.webURL, assignedURL, client.createManagedToken(t, "invite-native"))
	sync := func(repo mirrorRepo, name string) string {
		t.Helper()
		clone := filepath.Join(root, name)
		mirrorCLI(t, binary, root, home, d.ca, "clone", d.loreURL+"/"+repo.Native, clone)
		mirrorWrite(t, filepath.Join(clone, "test.txt"), []byte("team fixture"))
		mirrorCLI(t, binary, clone, home, d.ca, "stage", "test.txt")
		mirrorCLI(t, binary, clone, home, d.ca, "commit", "Invitation scope fixture")
		return clone
	}
	mirrorCLI(t, binary, sync(assigned, "allowed"), home, d.ca, "push")
	if out, err := e2eLoreRunErr(binary, sync(unrelated, "denied"), home, d.ca, "push"); err == nil || !loreAuthorizationDenied(out) {
		t.Fatalf("team invitation granted unexpected native writes: %v %s", err, out)
	}
}
