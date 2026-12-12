package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/repoapi"
)

func TestOfficialVersionLabRunnerCheckoutCredential(t *testing.T) {
	lore, daemon := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if lore == "" || daemon == "" {
		t.Skip("stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	authCA := filepath.Join(t.TempDir(), "combined-ca.pem")
	roots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	authRoot, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, authCA, append(roots, authRoot...))
	selected := d.create(t, "leased-checkout")
	other := d.create(t, "checkout-foreign")
	const contents = "selected native repository"
	pin := d.seed(t, selected, "asset.txt", []byte(contents))
	otherPin := d.seed(t, other, "asset.txt", []byte("other private repo with the same owner"))
	remote := d.loreURL + "/" + selected.Native

	ownerHome := filepath.Join(t.TempDir(), "owner")
	mirrorLogin(t, lore, t.TempDir(), ownerHome, authCA, d.authURL, remote, d.owner.createManagedToken(t, "checkout-verify-owner"))
	branch := mirrorField(t, mirrorCLI(t, lore, t.TempDir(), ownerHome, authCA, "repository", "info", remote), "repositoryData", "defaultBranch")
	path := "/api/v1/repos/" + selected.ID
	post := func(endpoint string, fields map[string]any) map[string]string {
		t.Helper()
		status, body := d.owner.request(t, http.MethodPost, endpoint, fields)
		// These API responses also contain numeric fields. Decode only the
		// strings used here to avoid printing fixture credentials on failures.
		var raw map[string]json.RawMessage
		if status != http.StatusCreated || json.Unmarshal(body, &raw) != nil {
			t.Fatalf("create %s: HTTP %d", endpoint, status)
		}
		out := make(map[string]string)
		for _, key := range []string{"id", "token", "owner_membership_id"} {
			var value string
			if data := raw[key]; len(data) > 0 && json.Unmarshal(data, &value) == nil {
				out[key] = value
			}
		}
		return out
	}
	run := post(path+"/ci-pipelines", map[string]any{"branch_id": branch, "revision": pin})
	makeRunner := func(endpoint, name string) string {
		t.Helper()
		registration := post(endpoint, map[string]any{
			"name": name, "expires_in_days": 1, "executor": "docker", "os": "linux",
			"arch": "amd64", "run_untagged": true,
		})
		if registration["id"] == "" || !strings.HasPrefix(registration["token"], "sl_shared_runner_") {
			t.Fatal("registration did not return a shared worker credential")
		}
		return registration["token"]
	}
	first, second := makeRunner(path+"/ci-shared-runners", "lease-holder"), makeRunner(path+"/ci-shared-runners", "wrong-worker")
	machine := func(token string, input map[string]string, want int) map[string]string {
		t.Helper()
		res, err := machineRequest(d.webURL+repoapi.CIPoolWorkerPath, token, input)
		if err != nil || res.status != want {
			t.Fatalf("runner %s: HTTP %d, want %d (%v)", input["action"], res.status, want, err)
		}
		var response map[string]string
		if want == http.StatusOK && json.Unmarshal(res.body, &response) != nil {
			t.Fatalf("non-string contract in runner %s response", input["action"])
		}
		return response
	}
	claim := map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64"}
	machine(first, map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "arm64"}, 409)
	assignment := machine(first, claim, 200)
	if assignment["id"] != run["id"] || assignment["lore_token"] != "" {
		t.Fatal("claim did not return exact assignment or leaked checkout credential")
	}
	request := map[string]string{"action": "checkout", "id": assignment["id"], "lease": assignment["lease"]}
	machine(second, request, 409)
	machine(first, map[string]string{"action": "checkout", "id": assignment["id"], "lease": "b7407622-c045-46d7-aa72-90398ce4501d"}, 409)
	credential := machine(first, request, 200)
	for _, key := range []string{"id", "lease", "repository_id", "native_repository_id", "branch_id", "revision"} {
		if credential[key] == "" || credential[key] != assignment[key] {
			t.Fatalf("checkout altered assignment %s", key)
		}
	}
	if credential["repository_path"] != selected.Native || credential["lore_token"] == "" {
		t.Fatal("checkout did not bind canonical native path and credential")
	}
	login := func(home, token string, want bool) {
		t.Helper()
		command := e2eLoreCommand(lore, t.TempDir(), home, authCA, "auth", "login", remote,
			"--token-type", "api-key", "--auth-url", d.authURL, "--no-browser", "--non-interactive")
		command.Env = append(command.Env, "LORE_TOKEN="+token)
		if output, err := command.CombinedOutput(); (err == nil) != want {
			t.Fatalf("stock Lore login success should be %t: %v (%s)", want, err, strings.ReplaceAll(string(output), token, "[redacted]"))
		}
	}
	home := filepath.Join(t.TempDir(), "lease")
	login(home, credential["lore_token"], true)
	clone := filepath.Join(t.TempDir(), "workspace")
	mirrorCLI(t, lore, t.TempDir(), home, authCA, "clone", remote, clone)
	actual, err := os.ReadFile(filepath.Join(clone, "asset.txt"))
	if err != nil || string(actual) != contents {
		t.Fatalf("stock checkout lost native bytes: %q (%v)", actual, err)
	}
	deny := func(dir string, args ...string) {
		t.Helper()
		cmd := e2eLoreCommand(lore, dir, home, authCA, args...)
		if _, err := cmd.CombinedOutput(); err == nil {
			t.Fatalf("native %s should deny checkout credential", args[0])
		}
	}
	otherRemote := d.loreURL + "/" + other.Native
	deny(t.TempDir(), "clone", otherRemote, filepath.Join(t.TempDir(), "forbidden"))
	mirrorCLI(t, lore, t.TempDir(), ownerHome, authCA, "clone", otherRemote, filepath.Join(t.TempDir(), "authorized"))
	mirrorWrite(t, filepath.Join(clone, "asset.txt"), []byte("write must be denied"))
	mirrorCLI(t, lore, clone, home, authCA, "stage", "asset.txt")
	mirrorCLI(t, lore, clone, home, authCA, "commit", "unpushable change")
	deny(clone, "push")
	// The exact same local commit and remote are writable with the valid
	// owner credential, so transport or a stale branch cannot explain denial.
	mirrorCLI(t, lore, clone, ownerHome, authCA, "push")

	machine(first, map[string]string{"action": "finish", "id": assignment["id"], "lease": assignment["lease"], "result": "success"}, 204)
	machine(first, request, 409)
	login(filepath.Join(t.TempDir(), "fresh-retired"), credential["lore_token"], false)

	otherBranch := mirrorField(t, mirrorCLI(t, lore, t.TempDir(), ownerHome, authCA, "repository", "info", otherRemote), "repositoryData", "defaultBranch")
	post("/api/v1/repos/"+other.ID+"/ci-pipelines", map[string]any{"branch_id": otherBranch, "revision": otherPin})
	// Queue the selected repo again at its original authenticated pin. The
	// owner advanced the tip above, and the other repo is not opted in.
	selectedRun := post(path+"/ci-pipelines", map[string]any{"branch_id": branch, "revision": pin})
	orgTeams := "/api/v1/teams/" + mirrorTeamNamespaceID + "/access-groups"
	team := post(orgTeams, map[string]any{"name": "Lore-runner-team",
		"membership_ids": []string{}, "repositories": []map[string]any{{"id": selected.ID, "generation": 0}}})
	if team["id"] == "" || team["owner_membership_id"] == "" {
		t.Fatal("team setup did not return a team ID")
	}
	for _, scope := range []struct {
		name, endpoint, scopeID string
	}{
		{"instance", "/api/v1/admin/ci-shared-runners", ""},
		{"access_group", orgTeams + "/" + team["id"] + "/ci-shared-runners", team["id"]},
	} {
		worker := makeRunner(scope.endpoint, scope.name+"-scope")
		machine(worker, claim, 204)
		grantPath := path + "/ci-shared-runner-grants"
		grant := post(grantPath, map[string]any{"scope": scope.name, "scope_id": scope.scopeID})
		leased := machine(worker, claim, 200)
		if leased["id"] != selectedRun["id"] || leased["repository_id"] != selected.ID ||
			leased["revision"] != pin || leased["lore_token"] != "" {
			t.Fatalf("%s runner did not select only the opted-in repo's pinned job", scope.name)
		}
		fetch := map[string]string{"action": "checkout", "id": leased["id"], "lease": leased["lease"]}
		credential := machine(worker, fetch, 200)
		if credential["repository_path"] != selected.Native || credential["lore_token"] == "" {
			t.Fatalf("%s checkout did not return one scoped credential", scope.name)
		}
		home := filepath.Join(t.TempDir(), "shared")
		login(home, credential["lore_token"], true)
		sharedClone := filepath.Join(t.TempDir(), "shared-clone")
		mirrorCLI(t, lore, t.TempDir(), home, authCA, "clone", remote, sharedClone)
		// Clone sees the newer native tip, then the worker materializes the
		// immutable revision in its assignment, not those newer contents.
		asset := filepath.Join(sharedClone, "asset.txt")
		if current, err := os.ReadFile(asset); err != nil || string(current) != "write must be denied" {
			t.Fatalf("%s positive-control newer tip: %q (%v)", scope.name, current, err)
		}
		mirrorCLI(t, lore, sharedClone, home, authCA, "sync", leased["revision"])
		if pinned, err := os.ReadFile(asset); err != nil || string(pinned) != contents {
			t.Fatalf("%s checkout did not materialize assigned native bytes: %q (%v)", scope.name, pinned, err)
		}
		if result, _ := d.owner.request(t, http.MethodDelete, grantPath+"/"+grant["id"], nil); result != 204 {
			t.Fatalf("revoke %s grant: HTTP %d", scope.name, result)
		}
		machine(worker, fetch, 409)
		login(filepath.Join(t.TempDir(), "shared-retired"), credential["lore_token"], false)
		machine(worker, claim, 204)
	}
}
