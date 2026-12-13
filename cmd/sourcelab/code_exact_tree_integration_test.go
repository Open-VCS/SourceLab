package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestOfficialLoreCodeReadsColdHistoricalTree(t *testing.T) {
	cli, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || daemon == "" {
		t.Skip("official Lore tools are not configured")
	}
	d := startMirrorInstance(t, cli, daemon)
	repo := d.create(t, "cold-code-tree")
	d.seed(t, repo, "README.md", []byte("original default branch\n"))
	origin := d.loreURL + "/" + repo.Native
	root := t.TempDir()
	home, clone := filepath.Join(root, "native-home"), filepath.Join(root, "native-clone")
	mirrorLogin(t, cli, root, home, d.ca, d.webURL, origin, d.owner.createManagedToken(t, "cold-code-tree"))
	mirrorCLI(t, cli, root, home, d.ca, "clone", origin, clone)
	mirrorCLI(t, cli, clone, home, d.ca, "branch", "create", "native-feature", "--scope", "default")
	mirrorCLI(t, cli, clone, home, d.ca, "branch", "switch", "native-feature")
	if err := os.MkdirAll(filepath.Join(clone, "Content", "Docs"), 0o700); err != nil {
		t.Fatal(err)
	}
	push := func(path, contents string) string {
		t.Helper()
		mirrorWrite(t, filepath.Join(clone, path), []byte(contents))
		mirrorCLI(t, cli, clone, home, d.ca, "stage", path)
		mirrorCLI(t, cli, clone, home, d.ca, "commit", contents)
		mirrorCLI(t, cli, clone, home, d.ca, "push")
		return mirrorField(t, mirrorCLI(t, cli, clone, home, d.ca, "--remote", "branch", "info", "native-feature"), "branchInfo", "latestRemote")
	}
	pin := push("Content/Docs/before.txt", "older remote revision")
	later := push("Content/Docs/after.txt", "newer native tip")
	workspace := workspaceFor(t, d.dbPath, d.workspaces, repo.ID)
	if out, err := e2eLoreRunErr(cli, workspace, home, d.ca, "--offline", "repository", "dump", "--revision", pin); err == nil {
		t.Fatalf("test setup expected the historical revision to be uncached; got %s", out)
	}

	check := func(revision string, want ...string) {
		t.Helper()
		query := url.Values{"path": {"Content/Docs"}, "revision": {revision}}
		code, body := d.owner.request(t, http.MethodGet, "/api/v1/repos/"+repo.ID+"/tree?"+query.Encode(), nil)
		var result struct {
			Entries  []struct{ Path, Kind string }
			Verified string `json:"verified_revision"`
		}
		if code != http.StatusOK || json.Unmarshal(body, &result) != nil || result.Verified != revision || len(result.Entries) != len(want) {
			t.Fatalf("read cold tree at %q: HTTP %d %s", revision, code, body)
		}
		for _, item := range result.Entries {
			found := false
			for _, expected := range want {
				found = found || (item.Path == expected && item.Kind == "file")
			}
			if !found {
				t.Fatalf("unexpected tree entry %+v", item)
			}
		}
	}
	check(pin, "Content/Docs/before.txt")
	check(later, "Content/Docs/before.txt", "Content/Docs/after.txt")
	check(pin, "Content/Docs/before.txt")
}
