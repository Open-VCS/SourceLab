package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/google/uuid"
)

func TestCancelManualPipeline(t *testing.T) {
	for _, shared := range []bool{false, true} {
		name := "legacy"
		if shared {
			name = "shared"
		}
		t.Run(name, func(t *testing.T) {
			f := newCISharedAdminFixture(t)
			f.s.registerCIPool(f.mux)
			if shared {
				f.s.issueRunnerCheckoutToken = func(context.Context, string) (string, error) {
					t.Error("cancelled pipeline attempted to mint a checkout credential")
					return "", errors.New("mint denied")
				}
			}
			repo := "/api/v1/repos/" + f.repoID
			create := func(state string) cijob.PoolRun {
				t.Helper()
				run := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: f.repoID, NativeID: f.nativeID, ActorID: f.seed.OwnerID,
					Branch: f.nativeID, Revision: f.nativeID + f.nativeID, State: state, SerialApprovalPolicy: ciSerialApprovalPolicy, Created: time.Now().Unix()}
				if state == "success" {
					run.Finished = run.Created
				}
				if err := f.orm.Create(&run).Error; err != nil {
					t.Fatal(err)
				}
				return run
			}
			endpoint := func(base string, run cijob.PoolRun) string { return base + "/ci-pipelines/" + run.ID + "/cancel" }
			queued, complete := create("queued"), create("success")
			f.request(t, "POST", endpoint(repo, queued), "", nil, 401)
			f.request(t, "POST", endpoint(repo, queued), f.seed.OutsiderID, nil, 403)
			f.request(t, "POST", endpoint("/api/v1/repos/"+f.siblingID, queued), f.seed.OwnerID, nil, 404)
			f.request(t, "POST", endpoint(repo, complete), f.seed.OwnerID, nil, 409)
			var cancelled cijob.PoolRun
			value := f.request(t, "POST", endpoint(repo, queued), f.seed.OwnerID, nil, 200)
			if err := json.Unmarshal([]byte(value), &cancelled); err != nil || cancelled.State != "cancelled" ||
				cancelled.Finished == 0 || cancelled.ID != queued.ID || cancelled.RunnerID != "" {
				t.Fatalf("queued cancellation: %+v (%v)", cancelled, err)
			}
			f.request(t, "POST", endpoint(repo, queued), f.seed.OwnerID, nil, 200)

			registration := map[string]any{"name": "Test worker", "expires_in_days": 1}
			regPath := repo + "/ci-pool-runners"
			claim := map[string]string{"action": "claim"}
			if shared {
				regPath = repo + "/ci-shared-runners"
				registration["executor"], registration["os"], registration["arch"], registration["run_untagged"] = "docker", "linux", "amd64", true
				claim["executor"], claim["os"], claim["arch"] = "docker", "linux", "amd64"
			}
			var runner struct{ ID, Token string }
			if err := json.Unmarshal([]byte(f.request(t, "POST", regPath, f.seed.OwnerID, registration, 201)), &runner); err != nil || runner.Token == "" {
				t.Fatal("registration did not return a worker token")
			}
			worker := func(data map[string]string, want int) []byte {
				t.Helper()
				jsonData, _ := json.Marshal(data)
				r := httptest.NewRequest(http.MethodPost, CIPoolWorkerPath, bytes.NewReader(jsonData))
				r.Header.Set("Authorization", "Bearer "+runner.Token)
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				f.mux.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("%s status %d, want %d: %s", data["action"], w.Code, want, w.Body)
				}
				return w.Body.Bytes()
			}
			worker(claim, 204) // queued cancellation cannot be claimed
			running := create("queued")
			var assignment struct{ ID, Lease string }
			if err := json.Unmarshal(worker(claim, 200), &assignment); err != nil || assignment.ID != running.ID || assignment.Lease == "" {
				t.Fatalf("wrong assignment: %+v (%v)", assignment, err)
			}
			f.request(t, "POST", endpoint(repo, running), f.seed.OwnerID, nil, 200)
			for _, action := range []string{"heartbeat", "checkout", "finish"} {
				if action == "checkout" && !shared {
					continue
				}
				data := map[string]string{"action": action, "id": assignment.ID, "lease": assignment.Lease}
				if action == "finish" {
					data["result"] = "success"
				}
				worker(data, 409)
			}
			worker(claim, 204)
			var stored cijob.PoolRun
			if err := f.orm.Take(&stored, "id=?", running.ID).Error; err != nil || stored.State != "cancelled" || stored.Finished == 0 ||
				stored.Lease != "" || stored.LeaseUntil != 0 || stored.RunnerID != runner.ID || stored.Attempts != 1 || stored.Revision != running.Revision {
				t.Fatalf("cancelled run lost its history or retained its lease: %+v (%v)", stored, err)
			}
			var events int64
			if err := f.orm.Table("repository_audit_events").Where("repository_id=? AND action=?", f.repoID, "cancel_ci_pool_run").Count(&events).Error; err != nil || events != 2 {
				t.Fatalf("cancellation audit count = %d (%v)", events, err)
			}
		})
	}
}
