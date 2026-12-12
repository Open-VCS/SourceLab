package main

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfficialLoreDiffDisplayLimitsBrowser(t *testing.T) {
	bin, daemon := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	web, script := os.Getenv("VERSIONLAB_TEST_DIFF_LIMITS_WEB"), os.Getenv("VERSIONLAB_TEST_DIFF_LIMITS_BROWSER")
	if bin == "" || daemon == "" || web == "" || script == "" {
		t.Skip("official Lore, compiled VersionLab frontend and browser script required")
	}
	site := newRestoreDrillSite(t, bin, daemon, freePort(t), freePort(t), freePort(t))
	config, err := os.ReadFile(site.config)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, site.config, []byte(strings.Replace(string(config), "[server]\n", fmt.Sprintf("[server]\nweb_directory = %q\n", web), 1)))
	seedOrgProject(t, site.db, mirrorTeamNamespaceID, mirrorProjectID)
	stop := startMirrorProcess(t, site.root, site.webURL, site.config)
	t.Cleanup(stop)
	owner := newSessionClient(t, site.webURL)
	id := owner.register(t, "diffowner", "diffowner@example.test", "disposable-diff-limits-passphrase")
	insertMembership(t, site.db, mirrorTeamNamespaceID, id, "owner")
	ca := filepath.Join(site.lore, "tls", "ca.crt")
	d := mirrorInstance{root: site.root, webURL: site.webURL, loreURL: site.loreURL, ca: ca, dbPath: site.db, workspaces: site.workspaces, owner: owner}
	repo := d.create(t, "diff-limits")
	base := d.seed(t, repo, "base.txt", []byte("base text\n"))

	native := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "owner")
	mirrorLogin(t, bin, t.TempDir(), home, ca, d.webURL, native, owner.createManagedToken(t, "diff-limits-fixture"))
	dir := filepath.Join(t.TempDir(), "native")
	mirrorCLI(t, bin, t.TempDir(), home, ca, "clone", native, dir)
	branch := mirrorField(t, mirrorCLI(t, bin, dir, home, ca, "repository", "info", native), "repositoryData", "defaultBranch")
	mirrorCLI(t, bin, dir, home, ca, "branch", "create", "feature", "--scope", "default")
	mirrorCLI(t, bin, dir, home, ca, "branch", "switch", "feature")
	for _, file := range []struct{ name, text string }{
		{"a.txt", strings.Repeat("long line A for web diff\n", 80)},
		{"b.txt", "short line B\n"},
		{"c.txt", strings.Repeat("long line C for web diff\n", 80)},
		{"d.txt", "short line D\n"},
	} {
		mirrorWrite(t, filepath.Join(dir, file.name), []byte(file.text))
		mirrorCLI(t, bin, dir, home, ca, "stage", file.name)
	}
	mirrorCLI(t, bin, dir, home, ca, "commit", "Four files for real diff display")
	mirrorCLI(t, bin, dir, home, ca, "push")
	info := mirrorCLI(t, bin, dir, home, ca, "--remote", "branch", "info", "feature")
	source := mirrorField(t, info, "branchInfo", "id")
	head := mirrorField(t, info, "branchInfo", "latestRemote")
	var pull struct{ ID string }
	drillJSON(t, owner, http.MethodPost, "/api/v1/repos/"+repo.ID+"/pulls",
		map[string]string{"title": "Display limit check", "source": source, "target": branch}, &pull, http.StatusCreated)
	child := exec.CommandContext(t.Context(), "node", script, site.webURL, repo.Native, repo.ID, pull.ID, base, head)
	out, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("Chromium: %v\n%s", err, out)
	}
	t.Log(string(out))
}
