package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestOfficialLoreScheduledPipeline(t *testing.T) {
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if lore == "" || daemon == "" {
		t.Skip("stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	selected := d.create(t, "scheduled-pipeline")
	pin := d.seed(t, selected, ".sourcelab-ci.yml", []byte("version: 1\nsteps: [[echo, scheduled]]\n"))
	remote := d.loreURL + "/" + selected.Native
	home := filepath.Join(t.TempDir(), "owner")
	certPath := filepath.Join(t.TempDir(), "roots.pem")
	roots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	authRoot, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, certPath, append(roots, authRoot...))
	mirrorLogin(t, lore, t.TempDir(), home, certPath, d.authURL, remote, d.owner.createManagedToken(t, "schedule-owner"))
	branch := mirrorField(t, mirrorCLI(t, lore, t.TempDir(), home, certPath, "repository", "info", remote), "repositoryData", "defaultBranch")
	workspace := filepath.Join(t.TempDir(), "clone")
	mirrorCLI(t, lore, t.TempDir(), home, certPath, "clone", remote, workspace)

	base := "/api/v1/repos/" + selected.ID
	schedule := base + "/ci-pipeline-schedule"
	save := map[string]any{"branch_id": branch, "interval_minutes": 15}
	code, _ := d.owner.request(t, http.MethodPut, schedule, save)
	if code != 422 {
		t.Fatalf("unprotected branch accepted: HTTP %d", code)
	}
	mirrorCLI(t, lore, workspace, home, certPath, "--remote", "branch", "protect", branch)
	code, response := d.owner.request(t, http.MethodPut, schedule, save)
	var first cijob.PipelineSchedule
	if code != 200 || json.Unmarshal(response, &first) != nil || first.Branch != branch || first.NextAt <= time.Now().Unix() {
		t.Fatalf("save protected schedule: HTTP %d (%s)", code, response)
	}
	code, response = d.owner.request(t, http.MethodPut, schedule, save)
	var same cijob.PipelineSchedule
	if code != 200 || json.Unmarshal(response, &same) != nil || first.NextAt != same.NextAt {
		t.Fatalf("same schedule did not keep next run: HTTP %d", code)
	}
	db, err := store.OpenGORM(t.Context(), "sqlite://"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	orm := db
	setDue := func(hold bool) {
		t.Helper()
		now := time.Now().Unix()
		fields := map[string]any{"next_at": now - 3600, "lease_until": int64(0), "lease": ""}
		if hold {
			fields["lease_until"], fields["lease"] = now+30, "fixture-held-lease"
		}
		if err := orm.Model(&cijob.PipelineSchedule{}).Where("repository_id=?", selected.ID).Updates(fields).Error; err != nil {
			t.Fatal(err)
		}
	}
	waitResult := func(expected string) cijob.PipelineSchedule {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			var got cijob.PipelineSchedule
			code, body := d.owner.request(t, http.MethodGet, schedule, nil)
			if code != 200 || json.Unmarshal(body, &got) != nil {
				t.Fatalf("read schedule: HTTP %d", code)
			}
			if got.LastResult == expected {
				return got
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatalf("schedule did not record %s", expected)
		return cijob.PipelineSchedule{}
	}
	setDue(true)
	time.Sleep(1500 * time.Millisecond)
	var count int64
	if err := orm.Model(&cijob.PoolRun{}).Where("repository_id=?", selected.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("unexpired schedule lease allowed another worker: count=%d err=%v", count, err)
	}
	setDue(false)
	queued := waitResult("queued")
	var run cijob.PoolRun
	if err := orm.Where("id=? AND repository_id=?", queued.LastRun, selected.ID).Take(&run).Error; err != nil || run.Branch != branch || run.Revision != pin || !run.ProtectedVariablePin || queued.NextAt <= time.Now().Unix() {
		t.Fatalf("schedule did not enqueue one immutable protected revision: %v", err)
	}
	setDue(false)
	if repeated := waitResult("already_queued"); repeated.LastRun != run.ID {
		t.Fatal("a pending occurrence did not coalesce")
	}
	mirrorCLI(t, lore, workspace, home, certPath, "--remote", "branch", "unprotect", branch)
	d.seed(t, selected, ".sourcelab-ci.yml", []byte(`version: 2
stages: [deploy]
jobs:
  - name: Deploy
    stage: deploy
    requires_approval: true
    steps: [[echo, gated]]
`))
	mirrorCLI(t, lore, workspace, home, certPath, "--remote", "branch", "protect", branch)
	setDue(false)
	if blocked := waitResult("approval_required"); blocked.LastRun != run.ID || blocked.NextAt <= time.Now().Unix() {
		t.Fatalf("approval-required occurrence did not preserve the previous run or schedule cadence: %+v", blocked)
	}
	save["parallel"], save["cache"] = true, true
	drillJSON(t, d.owner, http.MethodPut, schedule, save, nil, 200)
	if blocked := driveParallelScheduleFixture(t, d, selected, "approval_required"); blocked.LastRun != run.ID {
		t.Fatal("cache scheduling replaced an approval-required run")
	}
	mirrorCLI(t, lore, workspace, home, certPath, "--remote", "branch", "unprotect", branch)
	setDue(false)
	waitResult("branch_unavailable")
	if err := orm.Model(&cijob.PoolRun{}).Where("repository_id=?", selected.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("misfire or unprotected branch produced duplicate runs: count=%d err=%v", count, err)
	}
	code, _ = d.owner.request(t, http.MethodDelete, schedule, nil)
	if code != 204 {
		t.Fatalf("delete schedule: HTTP %d", code)
	}
	code, response = d.owner.request(t, http.MethodGet, schedule, nil)
	var removed *cijob.PipelineSchedule
	if code != 200 || json.Unmarshal(response, &removed) != nil || removed != nil {
		t.Fatalf("deleted schedule remained: HTTP %d %s", code, response)
	}
}
