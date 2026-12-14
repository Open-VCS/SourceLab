package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/repoapi"
)

func TestOfficialLoreParallelPipelineJobLeases(t *testing.T) {
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if lore == "" || daemon == "" {
		t.Skip("stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	selected := d.create(t, "parallel-build")
	raw := []byte("version: 2\nstages: [build, test]\njobs:\n  - {name: Lint, stage: build, steps: [[echo, lint-sentinel]]}\n  - {name: Build, stage: build, steps: [[echo, build-sentinel]]}\n  - {name: Test, stage: test, needs: [Build], steps: [[echo, test-sentinel]]}\n")
	pin := d.seed(t, selected, ".sourcelab-ci.yml", raw)
	expected := sha256.Sum256(raw)
	digest := hex.EncodeToString(expected[:])
	remote := d.loreURL + "/" + selected.Native
	roots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	authRoot, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	certs := filepath.Join(t.TempDir(), "roots.pem")
	mirrorWrite(t, certs, append(roots, authRoot...))
	owner := filepath.Join(t.TempDir(), "owner")
	mirrorLogin(t, lore, t.TempDir(), owner, certs, d.authURL, remote, d.owner.createManagedToken(t, "parallel-owner"))
	branch := mirrorField(t, mirrorCLI(t, lore, t.TempDir(), owner, certs, "repository", "info", remote), "repositoryData", "defaultBranch")
	d.seed(t, selected, ".sourcelab-ci.yml", []byte("version: 1\nsteps: [[echo, changed-legacy]]\n"))
	base := "/api/v1/repos/" + selected.ID
	url := base + "/ci-pipelines"
	request := map[string]any{"branch_id": branch, "revision": pin, "parallel": true}
	status, body := d.owner.request(t, http.MethodPost, url, request)
	var run struct {
		ID       string
		Parallel bool
	}
	if status != 201 || json.Unmarshal(body, &run) != nil || !run.Parallel || run.ID == "" {
		t.Fatalf("pinned pipeline was not queued: HTTP %d %s", status, body)
	}
	register := func(name string) string {
		t.Helper()
		status, body := d.owner.request(t, http.MethodPost, base+"/ci-shared-runners", map[string]any{
			"name": name, "expires_in_days": 1, "executor": "docker", "os": "linux", "arch": "amd64", "run_untagged": true,
		})
		var r struct{ Token string }
		if status != 201 || json.Unmarshal(body, &r) != nil || !strings.HasPrefix(r.Token, "sl_shared_runner_") {
			t.Fatalf("registration failed: HTTP %d", status)
		}
		return r.Token
	}
	a, b := register("Lint worker"), register("Build worker")
	machine := func(token string, fields map[string]string, want int) map[string]string {
		t.Helper()
		res, err := machineRequest(d.webURL+repoapi.CIPoolWorkerPath, token, fields)
		if err != nil || res.status != want {
			t.Fatalf("%s HTTP %d want %d: %v", fields["action"], res.status, want, err)
		}
		var response map[string]string
		if want == 200 && json.Unmarshal(res.body, &response) != nil {
			t.Fatal("invalid machine response")
		}
		return response
	}
	claim := map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64", "pipeline_protocol": "dag-v1"}
	for i, worker := range []string{a, b} {
		job := machine(worker, claim, 200)
		if job["pipeline_job"] != []string{"Lint", "Build"}[i] || job["pipeline_digest"] != digest || job["revision"] != pin {
			t.Fatal("wrong native pin, job, or pipeline file digest")
		}
		checkout := machine(worker, map[string]string{"action": "checkout", "id": job["id"], "lease": job["lease"]}, 200)
		if checkout["pipeline_digest"] != digest || checkout["pipeline_job"] != job["pipeline_job"] || checkout["lore_token"] == "" {
			t.Fatal("checkout lease disagrees with validated job")
		}
		home, dir := filepath.Join(t.TempDir(), "worker"), filepath.Join(t.TempDir(), "source")
		mirrorLogin(t, lore, t.TempDir(), home, certs, d.authURL, remote, checkout["lore_token"])
		mirrorCLI(t, lore, t.TempDir(), home, certs, "clone", "--revision", branch+"@"+pin, remote, dir)
		data, err := os.ReadFile(filepath.Join(dir, ".sourcelab-ci.yml"))
		if err != nil || sha256.Sum256(data) != expected {
			t.Fatal("official Lore checkout did not return pinned plan bytes")
		}
	}
}
