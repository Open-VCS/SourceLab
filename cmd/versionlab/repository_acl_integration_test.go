package main

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func TestOfficialLoreWebAndNativeRepositoryACLTransitions(t *testing.T) {
	binary, server := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("set VERSIONLAB_TEST_LORESERVER and VERSIONLAB_TEST_LORE to official v0.15.0 binaries")
	}
	for _, bin := range []string{binary, server} {
		out, err := exec.Command(bin, "--version").CombinedOutput()
		if err != nil || !strings.Contains(string(out), "0.15.0") {
			t.Fatal("test requires official 0.15.0 binaries")
		}
	}
	d := startMirrorInstance(t, binary, server)
	repo := d.create(t, "acl-transitions")
	pin := d.seed(t, repo, "base.txt", []byte("baseline"))
	tree := "/api/v1/repos/" + repo.ID + "/tree?revision="
	status, body := d.owner.request(t, http.MethodGet, tree+pin, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "base.txt") {
		t.Fatalf("warm pinned private tree: HTTP %d: %s", status, body)
	}
	foreign := d.create(t, "acl-foreign-pin")
	foreignPin := d.seed(t, foreign, "other.txt", []byte("unrelated revision"))
	status, body = d.owner.request(t, http.MethodGet, tree+foreignPin, nil)
	if status == http.StatusOK || strings.Contains(string(body), "other.txt") {
		t.Fatalf("foreign revision unexpectedly readable in pinned tree: HTTP %d: %s", status, body)
	}
	member := newSessionClient(t, d.webURL)
	user := member.register(t, "member", "member@example.test", "disposable-strong-password")
	remote := d.loreURL + "/" + repo.Native
	root := t.TempDir()
	home := filepath.Join(root, "lore-home")
	token := member.createManagedToken(t, "acl-transition")
	db, err := store.Open(t.Context(), "sqlite://"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	apply := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	web := func(code int, wantWrite, wantIssue bool) {
		t.Helper()
		status, body := member.request(t, http.MethodGet, "/api/v1/repos/"+repo.ID+"/permissions", nil)
		if status != code {
			t.Fatalf("web ACL status %d != %d: %s", status, code, body)
		}
		treeStatus, treeBody := member.request(t, http.MethodGet, tree+pin, nil)
		if treeStatus != code {
			t.Fatalf("pinned tree ACL status %d != %d: %s", treeStatus, code, treeBody)
		}
		if status == 200 {
			var pinnedTree struct {
				Pin string `json:"verified_revision"`
			}
			if err := json.Unmarshal(treeBody, &pinnedTree); err != nil || pinnedTree.Pin != pin || !strings.Contains(string(treeBody), "base.txt") {
				t.Fatalf("unexpected historical pinned tree %s (%v)", treeBody, err)
			}
			var data struct {
				View  bool `json:"can_view"`
				Write bool `json:"can_write"`
				Issue bool `json:"can_create_issue"`
				Admin bool `json:"can_admin"`
			}
			if err := json.Unmarshal(body, &data); err != nil || !data.View || data.Write != wantWrite || data.Issue != wantIssue || data.Admin {
				t.Fatalf("unexpected web ACL %s (%v)", body, err)
			}
		}
	}
	denyNative := func(dir string, args ...string) {
		t.Helper()
		out, err := e2eLoreRunErr(binary, dir, home, d.ca, args...)
		if err == nil || (!loreAuthorizationDenied(out) && !strings.Contains(strings.ToLower(out), "not found")) {
			t.Fatalf("expected native denial for %v: %v %s", args, err, out)
		}
	}
	web(http.StatusNotFound, false, false)
	apply("INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?,?,?,?,?)", uuid.NewString(), mirrorTeamNamespaceID, user, "reporter", time.Now().UTC().Format(time.RFC3339Nano))
	web(http.StatusOK, false, true)
	mirrorLogin(t, binary, root, home, d.ca, d.webURL, remote, token)
	clone := filepath.Join(root, "clone")
	mirrorCLI(t, binary, root, home, d.ca, "clone", remote, clone)
	mirrorWrite(t, filepath.Join(clone, "reporter-test.txt"), []byte("permission fixture"))
	mirrorCLI(t, binary, clone, home, d.ca, "stage", "reporter-test.txt")
	mirrorCLI(t, binary, clone, home, d.ca, "commit", "Check repository membership")
	denyNative(clone, "push")

	// The existing PAT gains no fixed snapshot of the project role. A
	// fresh CLI command checks the same current role as the web request.
	apply("UPDATE memberships SET role='developer' WHERE team_id=? AND user_id=?", mirrorTeamNamespaceID, user)
	web(http.StatusOK, true, true)
	mirrorCLI(t, binary, clone, home, d.ca, "push")
	apply("DELETE FROM memberships WHERE team_id=? AND user_id=?", mirrorTeamNamespaceID, user)
	web(http.StatusNotFound, false, false)
	denyNative(root, "clone", remote, filepath.Join(root, "revoked-org"))

	// Grant this now unrelated user only direct repository read access.
	status, body = d.owner.request(t, http.MethodPost, "/api/v1/repos/"+repo.ID+"/collaborators", map[string]string{"user_id": user, "role": "read"})
	if status != 201 {
		t.Fatalf("direct collaborator setup %d %s", status, body)
	}
	web(http.StatusOK, false, false)
	mirrorCLI(t, binary, root, home, d.ca, "clone", remote, filepath.Join(root, "direct-read"))
	status, body = d.owner.request(t, http.MethodPatch, "/api/v1/admin/users/"+user, map[string]bool{"suspended": true})
	if status != 200 {
		t.Fatalf("suspend fixture %d %s", status, body)
	}
	// Optional-auth repository routes treat a revoked login as anonymous.
	web(http.StatusNotFound, false, false)
	denyNative(root, "clone", remote, filepath.Join(root, "suspended"))
}
