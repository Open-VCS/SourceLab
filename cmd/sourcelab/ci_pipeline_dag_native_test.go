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
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"

	"github.com/Open-VCS/SourceLab/internal/repoapi"
)

func TestOfficialLoreParallelPipelineJobLeases(t *testing.T) {
	verifyOfficialLoreParallelPipelineJobLeases(t, false)
}

func TestOfficialLoreScheduledParallelPipelineJobLeases(t *testing.T) {
	verifyOfficialLoreParallelPipelineJobLeases(t, true)
}

func verifyOfficialLoreParallelPipelineJobLeases(t *testing.T, scheduled bool) {
	t.Helper()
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
	legacyPlan := []byte("version: 1\nsteps: [[echo, changed-legacy]]\n")
	base := "/api/v1/repos/" + selected.ID
	if scheduled {
		workspace := filepath.Join(t.TempDir(), "protected-schedule")
		mirrorCLI(t, lore, t.TempDir(), owner, certs, "clone", remote, workspace)
		mirrorCLI(t, lore, workspace, owner, certs, "--remote", "branch", "protect", branch)
		scheduledRun := queueScheduledParallelFixture(t, d, selected, branch, pin, false)
		scheduleURL := base + "/ci-pipeline-schedule"
		save := map[string]any{"branch_id": branch, "interval_minutes": 15, "parallel": true, "cache": true}
		drillJSON(t, d.owner, http.MethodPut, scheduleURL, save, nil, 200)
		if attempted := driveParallelScheduleFixture(t, d, selected, "cache_plan_incompatible"); attempted.LastRun != scheduledRun.ID {
			t.Fatal("version 2 plan silently fell back from cache mode")
		}
		save["cache"] = false
		drillJSON(t, d.owner, http.MethodPut, scheduleURL, save, nil, 200)
		mirrorCLI(t, lore, workspace, owner, certs, "--remote", "branch", "unprotect", branch)
		d.seed(t, selected, ".sourcelab-ci.yml", legacyPlan)
		mirrorCLI(t, lore, workspace, owner, certs, "--remote", "branch", "protect", branch)
		if attempted := driveParallelScheduleFixture(t, d, selected, "parallel_plan_incompatible"); attempted.LastRun != scheduledRun.ID {
			t.Fatal("incompatible scheduled plan replaced the previous successful queue record")
		}
	} else {
		d.seed(t, selected, ".sourcelab-ci.yml", legacyPlan)
		url := base + "/ci-pipelines"
		input := map[string]any{"branch_id": branch, "revision": pin, "parallel": true}
		status, body := d.owner.request(t, http.MethodPost, url, input)
		var run struct {
			ID       string
			Parallel bool
		}
		if status != 201 || json.Unmarshal(body, &run) != nil || !run.Parallel || run.ID == "" {
			t.Fatalf("pinned pipeline was not queued: HTTP %d %s", status, body)
		}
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

func queueScheduledParallelFixture(t *testing.T, d mirrorInstance, selected mirrorRepo, branch, revision string, cache bool) cijob.PoolRun {
	t.Helper()
	path := "/api/v1/repos/" + selected.ID + "/ci-pipeline-schedule"
	input := map[string]any{"branch_id": branch, "interval_minutes": 15, "parallel": true}
	role := cijob.PoolDAGRootRole
	if cache {
		input["cache"] = true
		role = cijob.PoolCacheDAGRootRole
	}
	code, body := d.owner.request(t, http.MethodPut, path, input)
	var first cijob.PipelineSchedule
	if code != 200 || json.Unmarshal(body, &first) != nil || !first.Parallel || first.Cache != cache || first.Branch != branch {
		t.Fatalf("parallel schedule was not saved: HTTP %d %s", code, body)
	}
	if cache {
		delete(input, "cache")
	} else {
		delete(input, "parallel")
	}
	code, body = d.owner.request(t, http.MethodPut, path, input)
	var olderClient cijob.PipelineSchedule
	if code != 200 || json.Unmarshal(body, &olderClient) != nil || !olderClient.Parallel || olderClient.Cache != cache || olderClient.NextAt != first.NextAt {
		t.Fatalf("legacy edit altered scheduled parallel mode or cadence: HTTP %d %s", code, body)
	}
	occurrence := driveParallelScheduleFixture(t, d, selected, "queued")
	orm := openParallelScheduleFixtureDB(t, d)
	var run cijob.PoolRun
	if err := orm.Where("id=? AND repository_id=?", occurrence.LastRun, selected.ID).Take(&run).Error; err != nil {
		t.Fatal(err)
	}
	if run.DAGRole != role || run.DAGCacheProtected != cache || run.Executor != "docker" || run.Revision != revision || run.Branch != branch || !run.ProtectedVariablePin {
		t.Fatalf("scheduled root did not preserve the exact revision and parallel mode: %+v", run)
	}
	return run
}

func openParallelScheduleFixtureDB(t *testing.T, d mirrorInstance) *gorm.DB {
	t.Helper()
	orm, err := store.OpenGORM(t.Context(), "sqlite://"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	db, err := orm.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return orm
}

func driveParallelScheduleFixture(t *testing.T, d mirrorInstance, selected mirrorRepo, result string) cijob.PipelineSchedule {
	t.Helper()
	orm := openParallelScheduleFixtureDB(t, d)
	path := "/api/v1/repos/" + selected.ID + "/ci-pipeline-schedule"
	if err := orm.Model(&cijob.PipelineSchedule{}).Where("repository_id=?", selected.ID).Update("next_at", time.Now().Unix()-3600).Error; err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		code, body := d.owner.request(t, http.MethodGet, path, nil)
		var row cijob.PipelineSchedule
		if code != 200 || json.Unmarshal(body, &row) != nil {
			t.Fatalf("could not read schedule: HTTP %d %s", code, body)
		}
		if row.NextAt > time.Now().Unix() {
			if row.LastResult != result {
				t.Fatalf("scheduled occurrence result = %q, want %q (run=%q)", row.LastResult, result, row.LastRun)
			}
			if result == "parallel_plan_incompatible" {
				var runs int64
				if err := orm.Model(&cijob.PoolRun{}).Where("repository_id=?", selected.ID).Count(&runs).Error; err != nil || runs != 1 {
					t.Fatalf("incompatible plan changed queued runs: count=%d err=%v", runs, err)
				}
			}
			return row
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("scheduler did not record %s for the parallel pipeline", result)
	return cijob.PipelineSchedule{}
}
