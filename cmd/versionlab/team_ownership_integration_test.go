package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestOfficialTeamNamespaceOwnershipTransferChangesLiveGrants(t *testing.T) {
	binary, server := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore CLI/loreserver required")
	}
	d := startMirrorInstance(t, binary, server)
	org := "/api/v1/teams/" + mirrorTeamNamespaceID
	request := func(who *sessionClient, method, path string, input any, want int) []byte {
		t.Helper()
		code, body := who.request(t, method, path, input)
		if code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, code, want, body)
		}
		return body
	}
	invite := func(username, role string) (*sessionClient, string) {
		t.Helper()
		client := newSessionClient(t, d.webURL)
		client.register(t, username, username+"@fixture.test", "disposable-strong-password")
		var row struct{ ID string }
		raw := request(d.owner, http.MethodPost, org+"/members", map[string]string{"username": username, "role": role}, 201)
		if err := json.Unmarshal(raw, &row); err != nil || row.ID == "" {
			t.Fatalf("member fixture: %v %s", err, raw)
		}
		return client, row.ID
	}
	successor, id := invite("ownership-successor", "guest")
	maintainer, _ := invite("repository-creator", "maintainer")

	owned := d.create(t, "owned-repository")
	other := d
	other.owner = maintainer
	project := other.create(t, "project-repository")
	other.seed(t, project, "base.txt", []byte("original"))
	repoAPI := func(repo mirrorRepo) string { return "/api/v1/repos/" + repo.ID }
	request(d.owner, http.MethodGet, repoAPI(project)+"/settings", nil, 200)
	request(successor, http.MethodGet, repoAPI(project)+"/settings", nil, 403)

	root := t.TempDir()
	oldHome, newHome := filepath.Join(root, "old"), filepath.Join(root, "next")
	remote := d.loreURL + "/" + project.Native
	mirrorLogin(t, binary, root, oldHome, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "former-owner-native"))
	mirrorLogin(t, binary, root, newHome, d.ca, d.webURL, remote, successor.createManagedToken(t, "successor-native"))
	oldClone, newClone := filepath.Join(root, "old-clone"), filepath.Join(root, "new-clone")
	mirrorCLI(t, binary, root, oldHome, d.ca, "clone", remote, oldClone)
	mirrorCLI(t, binary, root, newHome, d.ca, "clone", remote, newClone)

	transfer := map[string]string{"membership_id": id, "confirm_username": "ownership-successor"}
	request(d.owner, http.MethodPost, org+"/ownership-transfer", transfer, 200)
	request(d.owner, http.MethodGet, org+"/access-groups", nil, 403)
	request(successor, http.MethodGet, org+"/access-groups", nil, 200)
	request(d.owner, http.MethodGet, repoAPI(project)+"/settings", nil, 403)
	request(successor, http.MethodGet, repoAPI(project)+"/settings", nil, 200)
	request(d.owner, http.MethodGet, repoAPI(owned)+"/settings", nil, 200)
	request(maintainer, http.MethodGet, repoAPI(project)+"/settings", nil, 200)

	commit := func(path, home, name string) {
		t.Helper()
		mirrorWrite(t, filepath.Join(path, name), []byte(name))
		mirrorCLI(t, binary, path, home, d.ca, "stage", name)
		mirrorCLI(t, binary, path, home, d.ca, "commit", "Ownership transfer "+name)
	}
	commit(oldClone, oldHome, "denied.txt")
	if out, err := e2eLoreRunErr(binary, oldClone, oldHome, d.ca, "push"); err == nil || !loreAuthorizationDenied(out) {
		t.Fatalf("fresh native request retained former owner's teamNamespace write grant: %v %s", err, out)
	}
	commit(newClone, newHome, "permitted.txt")
	mirrorCLI(t, binary, newClone, newHome, d.ca, "push")
}
