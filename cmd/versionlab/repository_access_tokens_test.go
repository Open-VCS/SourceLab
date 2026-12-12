package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/store"
)

func testNativeRepositoryReadToken(t *testing.T, cli, root, dbPath, baseURL string, port int,
	projectID, firstID, firstRemote, personalToken string, owner, outsider *sessionClient) {
	t.Helper()
	code, body := owner.request(t, http.MethodPost, "/api/v1/projects/"+projectID+"/repos",
		map[string]string{"slug": "other-private", "visibility": "private"})
	var second struct {
		ID             string `json:"id"`
		LoreRemoteName string `json:"lore_remote_name"`
	}
	if code != http.StatusCreated || json.Unmarshal(body, &second) != nil || second.LoreRemoteName == "" {
		t.Fatalf("create second repo = %d: %s", code, body)
	}
	otherRemote := fmt.Sprintf("lore://localhost:%d/%s", port, second.LoreRemoteName)
	personal := filepath.Join(root, "second-personal")
	loginNativeToken(t, cli, root, personal, otherRemote, personalToken)
	mustRunLore(t, cli, root, personal, "clone", otherRemote, filepath.Join(root, "second-personal-clone"))

	path := "/api/v1/repos/" + firstID + "/access-tokens"
	request := map[string]any{"name": "build mirror", "expires_in_days": 1}
	if code, _ := outsider.request(t, http.MethodPost, path, request); code == http.StatusCreated {
		t.Fatal("outsider issued a repository token")
	}
	type createdToken struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	create := func() createdToken {
		t.Helper()
		status, raw := owner.request(t, http.MethodPost, path, request)
		var created createdToken
		if status != http.StatusCreated || json.Unmarshal(raw, &created) != nil || created.ID == "" || created.Token == "" {
			t.Fatalf("create repository token = %d (redacted)", status)
		}
		return created
	}
	scoped := create()
	if code, raw := owner.request(t, http.MethodGet, path, nil); code != http.StatusOK ||
		!strings.Contains(string(raw), scoped.ID) || strings.Contains(string(raw), scoped.Token) || strings.Contains(string(raw), "jti") {
		t.Fatalf("list token metadata = %d (redacted)", code)
	}
	anon, err := http.NewRequest(http.MethodGet, baseURL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	anon.Header.Set("Authorization", "Bearer "+scoped.Token)
	response, err := http.DefaultClient.Do(anon)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("native token authenticated to the web API: status %d", response.StatusCode)
	}

	requireDenied := func(dir, home string, args ...string) {
		t.Helper()
		if _, err := runLoreCommand(cli, dir, home, args...); err == nil {
			t.Fatalf("native %s unexpectedly authorized", args[0])
		}
	}
	login := func(name, remote, token, tokenType string) string {
		t.Helper()
		home := filepath.Join(root, name)
		command := exec.Command(cli, "auth", "login", remote,
			"--token-type", tokenType, "--auth-url", baseURL, "--no-browser", "--non-interactive")
		command.Dir = root
		command.Env = append(os.Environ(), "LORE_ACCESS_TOKEN=", "LORE_IDENTITY_TOKEN=", "LORE_TOKEN="+token,
			"HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
			"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"))
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("native scoped login (%s) failed: %v\n%s", tokenType, err,
				strings.ReplaceAll(string(output), token, "[redacted]"))
		}
		return home
	}
	home := login("repository-read-token", firstRemote, scoped.Token, "api-key")
	clone := filepath.Join(root, "repository-read-clone")
	mustRunLore(t, cli, root, home, "clone", firstRemote, clone)
	if got, err := os.ReadFile(filepath.Join(clone, "README.md")); err != nil || string(got) != "from native\n" {
		t.Fatalf("scoped clone has wrong bytes: %q (%v)", got, err)
	}
	listed, err := runLoreCommand(cli, root, home, "repository", "list", fmt.Sprintf("lore://localhost:%d", port))
	if err != nil || !strings.Contains(listed, "http-native") || strings.Contains(listed, "other-private") {
		t.Fatalf("native repo listing outside expected scope: %v\n%s", err, listed)
	}
	createDir := filepath.Join(root, "scoped-create")
	if err := os.Mkdir(createDir, 0o700); err != nil {
		t.Fatal(err)
	}
	requireDenied(createDir, home, "repository", "create", fmt.Sprintf("lore://localhost:%d/owner/scoped-create", port))
	otherHome := login("repository-read-other", otherRemote, scoped.Token, "lore")
	requireDenied(root, otherHome, "clone", otherRemote, filepath.Join(root, "scoped-other-clone"))
	if err := os.WriteFile(filepath.Join(clone, "README.md"), []byte("local scoped write\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunLore(t, cli, clone, home, "--repository", clone, "stage", "README.md")
	mustRunLore(t, cli, clone, home, "--repository", clone, "commit", "local scoped write")
	requireDenied(clone, home, "--repository", clone, "push")

	otherPath := "/api/v1/repos/" + second.ID + "/access-tokens/" + scoped.ID
	if code, _ := owner.request(t, http.MethodDelete, otherPath, nil); code != http.StatusNotFound {
		t.Fatalf("revoke token via other repo = %d", code)
	}
	originalHome := login("repository-original", firstRemote, scoped.Token, "lore")
	if code, _ := owner.request(t, http.MethodDelete, path+"/"+scoped.ID, nil); code != http.StatusNoContent {
		t.Fatalf("revoke token = %d", code)
	}
	requireDenied(root, home, "clone", firstRemote, filepath.Join(root, "revoked-scoped-clone"))
	requireDenied(root, originalHome, "clone", firstRemote, filepath.Join(root, "revoked-original-clone"))

	expired := create()
	expiredHome := login("repository-expired-token", firstRemote, expired.Token, "lore")
	ctx := t.Context()
	db, err := store.Open(ctx, "sqlite://"+dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "UPDATE repository_lore_tokens SET expires_at = ? WHERE id = ?", "2000-01-01T00:00:00Z", expired.ID); err != nil {
		t.Fatal(err)
	}
	requireDenied(root, expiredHome, "clone", firstRemote, filepath.Join(root, "expired-scoped-clone"))
	// The personal credential retains its established authority.
	mustRunLore(t, cli, root, personal, "clone", otherRemote, filepath.Join(root, "still-personal-clone"))
}
