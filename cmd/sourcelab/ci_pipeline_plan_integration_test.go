package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfficialLorePipelinePlanPreview(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if bin == "" || daemon == "" {
		t.Skip("stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstance(t, bin, daemon)
	repo := d.create(t, "validate-pipeline")
	empty := d.seed(t, repo, "README.md", []byte("repository without a pipeline"))
	draft := []byte("version: 2\nstages: [build, test]\njobs:\n  - {name: compile, stage: build, steps: [[echo, literal-alpha]]}\n  - {name: check, stage: test, needs: [compile], steps: [[verify]]}\n")
	pin := d.seed(t, repo, ".sourcelab-ci.yml", draft)
	remote := d.loreURL + "/" + repo.Native
	home, dir := filepath.Join(t.TempDir(), "home"), filepath.Join(t.TempDir(), "native")
	mirrorLogin(t, bin, t.TempDir(), home, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "preview-native-reader"))
	mirrorCLI(t, bin, t.TempDir(), home, d.ca, "clone", remote, dir)
	branch := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "repository", "info", remote), "repositoryData", "defaultBranch")
	newPin := d.seed(t, repo, ".sourcelab-ci.yml", []byte("version: 2\nstages: [build]\njobs:\n  - {name: loop, stage: build, needs: [loop], steps: [[noop]]}\n"))
	path := "/api/v1/repos/" + repo.ID
	checkURL := func(rev string) string {
		q := url.Values{"branch": {branch}, "revision": {rev}}
		return path + "/ci-pipeline-plan?" + q.Encode()
	}
	code, body := d.owner.request(t, http.MethodGet, checkURL(pin), nil)
	var plan struct {
		Branch   string `json:"branch_id"`
		Revision string `json:"revision"`
		Version  int    `json:"version"`
		Jobs     []struct {
			Name      string
			Stage     string
			Needs     []string
			StepCount int `json:"step_count"`
		}
	}
	if code != 200 || json.Unmarshal(body, &plan) != nil || plan.Revision != pin || plan.Branch != branch || plan.Version != 2 ||
		len(plan.Jobs) != 2 || plan.Jobs[0].Name != "compile" || plan.Jobs[0].StepCount != 1 || plan.Jobs[1].Stage != "test" ||
		len(plan.Jobs[1].Needs) != 1 || plan.Jobs[1].Needs[0] != "compile" || strings.Contains(string(body), "literal-alpha") {
		t.Fatalf("Invalid historical plan (HTTP %d): %s", code, body)
	}
	if code, body := d.owner.request(t, http.MethodGet, checkURL(newPin), nil); code != 422 || !strings.Contains(string(body), "cycles") {
		t.Fatalf("Invalid current plan was not rejected (HTTP %d): %s", code, body)
	}
	if code, body := d.owner.request(t, http.MethodGet, checkURL(empty), nil); code != 404 {
		t.Fatalf("absent pipeline did not return not found (HTTP %d): %s", code, body)
	}
	large := d.seed(t, repo, ".sourcelab-ci.yml", []byte(strings.Repeat("x", (32<<10)+1)))
	if code, body := d.owner.request(t, http.MethodGet, checkURL(large), nil); code != 413 {
		t.Fatalf("oversized pipeline did not return too large (HTTP %d): %s", code, body)
	}
	unrelated := d.create(t, "unrelated-plan")
	foreign := d.seed(t, unrelated, ".sourcelab-ci.yml", draft)
	if code, body := d.owner.request(t, http.MethodGet, checkURL(foreign), nil); code != 422 {
		t.Fatalf("revision from another repository was not rejected (HTTP %d): %s", code, body)
	}
	other := newSessionClient(t, d.webURL)
	other.register(t, "planoutsider", "planoutsider@example.test", "disposable-strong-password")
	if code, _ := other.request(t, http.MethodGet, checkURL(pin), nil); code != 403 && code != 404 {
		t.Fatalf("outsider could view plan (HTTP %d)", code)
	}
	if code, body := d.owner.request(t, http.MethodGet, path+"/ci-pipelines", nil); code != 200 || string(body) != "[]\n" {
		t.Fatalf("preview changed pipeline history (HTTP %d): %s", code, body)
	}
}
