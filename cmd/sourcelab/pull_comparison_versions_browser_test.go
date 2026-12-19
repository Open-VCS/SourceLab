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

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/pullversion"
)

func TestOfficialPullComparisonVersionsBrowser(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	web, script := os.Getenv("SOURCELAB_TEST_PULL_VERSIONS_WEB"), os.Getenv("SOURCELAB_TEST_PULL_VERSIONS_BROWSER")
	if bin == "" || daemon == "" || web == "" || script == "" {
		t.Skip("official Lore, compiled SourceLab web and browser script required")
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
	id := owner.register(t, "versionsowner", "versionsowner@example.test", "disposable-pull-versions-passphrase")
	insertMembership(t, site.db, mirrorTeamNamespaceID, id, "owner")
	ca := filepath.Join(site.lore, "tls", "ca.crt")
	d := mirrorInstance{root: site.root, webURL: site.webURL, loreURL: site.loreURL, ca: ca, dbPath: site.db, workspaces: site.workspaces, owner: owner}
	repo := d.create(t, "diff-versions")
	base := d.seed(t, repo, "base.txt", []byte("base text\n"))

	native := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "owner")
	mirrorLogin(t, bin, t.TempDir(), home, ca, d.webURL, native, owner.createManagedToken(t, "comparison-versions-fixture"))
	dir := filepath.Join(t.TempDir(), "native")
	mirrorCLI(t, bin, t.TempDir(), home, ca, "clone", native, dir)
	target := mirrorField(t, mirrorCLI(t, bin, dir, home, ca, "repository", "info", native), "repositoryData", "defaultBranch")
	mirrorCLI(t, bin, dir, home, ca, "branch", "create", "feature", "--scope", "default")
	mirrorCLI(t, bin, dir, home, ca, "branch", "switch", "feature")
	commit := func(file, text string) {
		mirrorWrite(t, filepath.Join(dir, file), []byte(text+"\n"))
		mirrorCLI(t, bin, dir, home, ca, "stage", file)
		mirrorCLI(t, bin, dir, home, ca, "commit", text)
		mirrorCLI(t, bin, dir, home, ca, "push")
	}
	commit("first.txt", "Content in both comparisons")
	info := mirrorCLI(t, bin, dir, home, ca, "--remote", "branch", "info", "feature")
	source := mirrorField(t, info, "branchInfo", "id")
	head := mirrorField(t, info, "branchInfo", "latestRemote")
	var pull struct{ ID string }
	drillJSON(t, owner, http.MethodPost, "/api/v1/repos/"+repo.ID+"/pulls",
		map[string]string{"title": "Comparison history", "source": source, "target": target}, &pull, http.StatusCreated)
	pullEndpoint := "/api/v1/repos/" + repo.ID + "/pulls/" + pull.ID
	policy := func(value string) {
		t.Helper()
		const endpoint = "/api/v1/admin/configuration"
		var snapshot instanceconfig.Snapshot
		drillJSON(t, owner, http.MethodGet, endpoint, nil, &snapshot, http.StatusOK)
		drillJSON(t, owner, http.MethodPatch, endpoint, map[string]any{
			"revision": snapshot.Revision, "changes": map[string]json.RawMessage{instanceconfig.PullMaxComparisonVersionsKey: json.RawMessage(value)},
		}, nil, http.StatusOK)
	}
	policy("1")
	drillJSON(t, owner, http.MethodPost, pullEndpoint+"/refresh-source", map[string]string{"head_revision": head}, nil, http.StatusOK)
	commit("followup.txt", "New content after the refresh")
	updated := mirrorField(t, mirrorCLI(t, bin, dir, home, ca, "--remote", "branch", "info", "feature"), "branchInfo", "latestRemote")
	if code, body := owner.request(t, http.MethodPost, pullEndpoint+"/refresh-source", map[string]string{"head_revision": head}); code != http.StatusConflict ||
		!strings.Contains(string(body), "instance limit of 1 diff version") {
		t.Fatalf("cap should reject the new pins with an actionable reason: %d %s", code, body)
	}
	var blocked struct{ Versions []pullversion.Version }
	drillJSON(t, owner, http.MethodGet, "/api/v1/user/work/pulls/"+pull.ID+"/comparison-versions", nil, &blocked, http.StatusOK)
	if len(blocked.Versions) != 1 || blocked.Versions[0].Head != head {
		t.Fatalf("a rejected refresh changed stored versions: %+v", blocked)
	}
	runBrowser := func(phase string) {
		t.Helper()
		child := exec.CommandContext(t.Context(), "node", script, site.webURL, repo.Native, pull.ID, phase)
		out, err := child.CombinedOutput()
		if err != nil {
			t.Fatalf("Chromium %s: %v\n%s", phase, err, out)
		}
		t.Log(string(out))
	}
	runBrowser("cap-blocked")
	policy("2")
	drillJSON(t, owner, http.MethodPost, pullEndpoint+"/refresh-source", map[string]string{"head_revision": head}, nil, http.StatusOK)
	drillJSON(t, owner, http.MethodPost, pullEndpoint+"/refresh-source", map[string]string{"head_revision": head}, nil, http.StatusConflict)
	drillJSON(t, owner, http.MethodPost, pullEndpoint+"/refresh-source", map[string]string{"head_revision": updated}, nil, http.StatusOK)
	policy("1") // lowering the limit cannot prune versions or block merging the current pins.
	// Exercise normal open-PR review before the separate merge and post-merge checks.
	runBrowser("open")
	runBrowser("versions")
	var history struct{ Versions []pullversion.Version }
	drillJSON(t, owner, http.MethodGet, "/api/v1/user/work/pulls/"+pull.ID+"/comparison-versions", nil, &history, http.StatusOK)
	if len(history.Versions) != 2 || history.Versions[0].Head != updated || history.Versions[0].Reason != pullversion.SourceUpdated ||
		history.Versions[1].Head != head || history.Versions[1].Base != base || history.Versions[1].Reason != pullversion.Opened {
		t.Fatalf("incorrect versions after stale refresh and successful merge: %+v", history)
	}
}
