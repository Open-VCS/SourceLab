package repoapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/adminapi"
	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/google/uuid"
)

func TestInstanceCanPauseNewCIClaimsWithoutInterruptingLeases(t *testing.T) {
	for _, kind := range []string{"revision", "repository pool", "shared pool"} {
		t.Run(kind, func(t *testing.T) {
			f := newCISharedAdminFixture(t)
			f.s.registerCIQueue(f.mux)
			f.s.issueRunnerCheckoutToken = func(context.Context, string) (string, error) { return "fixture-read-token", nil }
			configFile := filepath.Join(t.TempDir(), "sourcelab.toml")
			cfg, err := instanceconfig.Open(configFile, instanceconfig.Options{})
			if err != nil {
				t.Fatal(err)
			}
			f.s.configuration = cfg
			db, err := f.orm.DB()
			if err != nil {
				t.Fatal(err)
			}
			adminapi.Register(f.mux, db, testUserID, adminapi.Options{Configuration: cfg})
			f.exec(t, "UPDATE users SET is_admin=TRUE WHERE id=?", f.seed.OutsiderID)
			updatePolicy := func(actor string, enabled bool, want int) {
				t.Helper()
				res := request(t, f.mux, "PATCH", "/api/v1/admin/configuration", actor, map[string]any{
					"revision": cfg.Snapshot().Revision, "changes": map[string]bool{instanceconfig.CIRunnerClaimsEnabledKey: enabled},
				})
				if res.Code != want {
					t.Fatalf("admin settings update: %d, want %d: %s", res.Code, want, res.Body)
				}
			}
			checkPauseViews := func(paused bool) {
				t.Helper()
				for _, sample := range []struct {
					path, actor, field string
					affected           bool
				}{
					{"/api/v1/repos/" + f.repoID + "/ci-pipeline-history", f.seed.OwnerID, "dispatch_paused", true},
					{"/api/v1/admin/background-jobs?queue=ci", f.seed.OutsiderID, "scheduling_paused", true},
					{"/api/v1/admin/background-jobs?queue=revision_checks", f.seed.OutsiderID, "scheduling_paused", true},
					{"/api/v1/admin/background-jobs?queue=mirrors", f.seed.OutsiderID, "scheduling_paused", false},
				} {
					res := request(t, f.mux, "GET", sample.path, sample.actor, nil)
					var body map[string]json.RawMessage
					if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &body) != nil ||
						(string(body[sample.field]) == "true") != (paused && sample.affected) {
						t.Fatalf("dispatch view %s incorrect: %d %s", sample.path, res.Code, res.Body)
					}
				}
			}
			checkPauseViews(false)
			endpoint := CIPoolWorkerPath
			claim := map[string]string{"action": "claim"}
			now := time.Now().Unix()
			var token, runnerID string
			if kind == "revision" {
				endpoint = CIWorkerPath
				id, secret, digest, err := revisionstatus.Issue()
				if err != nil {
					t.Fatal(err)
				}
				runnerID, token = id, ciSecret(secret)
				if err := f.orm.Create(&cijob.Runner{ID: id, RepositoryID: f.repoID, NativeID: f.nativeID,
					ActorID: f.seed.OwnerID, Branch: f.nativeID, Context: "ci/smoke", Digest: digest, ExpiresAt: now + 3600}).Error; err != nil {
					t.Fatal(err)
				}
			} else {
				regPath := "/api/v1/repos/" + f.repoID + "/ci-pool-runners"
				input := map[string]any{"name": "Test worker", "expires_in_days": 1}
				if kind == "shared pool" {
					regPath = "/api/v1/repos/" + f.repoID + "/ci-shared-runners"
					input["executor"], input["os"], input["arch"], input["run_untagged"] = "docker", "linux", "amd64", true
					claim["executor"], claim["os"], claim["arch"] = "docker", "linux", "amd64"
				}
				var runner struct{ Token string }
				if err := json.Unmarshal([]byte(f.request(t, "POST", regPath, f.seed.OwnerID, input, 201)), &runner); err != nil || runner.Token == "" {
					t.Fatalf("runner token unavailable: %v", err)
				}
				token = runner.Token
			}
			queue := func(created int64, revision string) string {
				t.Helper()
				id := uuid.NewString()
				if kind == "revision" {
					err := f.orm.Create(&cijob.Job{ID: id, RunnerID: runnerID, Branch: f.nativeID, Revision: revision, State: "queued", Created: created}).Error
					if err != nil {
						t.Fatal(err)
					}
				} else {
					err := f.orm.Create(&cijob.PoolRun{ID: id, RepositoryID: f.repoID, NativeID: f.nativeID, ActorID: f.seed.OwnerID,
						Branch: f.nativeID, Revision: revision, State: "queued", SerialApprovalPolicy: ciSerialApprovalPolicy, Created: created}).Error
					if err != nil {
						t.Fatal(err)
					}
				}
				return id
			}
			worker := func(credential string, data map[string]string, want int) []byte {
				t.Helper()
				raw, _ := json.Marshal(data)
				req := httptest.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
				req.Header.Set("Authorization", "Bearer "+credential)
				req.Header.Set("Content-Type", "application/json")
				res := httptest.NewRecorder()
				f.mux.ServeHTTP(res, req)
				if res.Code != want || (want == 204 && res.Body.Len() != 0) {
					t.Fatalf("%s: status %d, want %d", data["action"], res.Code, want)
				}
				return res.Body.Bytes()
			}
			first := queue(now, strings.Repeat("a", 64))
			var assignment struct{ ID, Lease string }
			if err := json.Unmarshal(worker(token, claim, 200), &assignment); err != nil || assignment.ID != first || assignment.Lease == "" {
				t.Fatalf("wrong first assignment: %v", err)
			}
			updatePolicy(f.seed.OwnerID, false, 403)
			if cfg.Value(instanceconfig.CIRunnerClaimsEnabledKey) != true {
				t.Fatal("repository owner changed instance policy")
			}
			updatePolicy(f.seed.OutsiderID, false, 200)
			checkPauseViews(true)
			reopened, err := instanceconfig.Open(configFile, instanceconfig.Options{ReadOnly: true})
			if err != nil || reopened.Value(instanceconfig.CIRunnerClaimsEnabledKey) != false {
				t.Fatalf("CI pause did not persist: %v", err)
			}
			second := queue(now+1, strings.Repeat("b", 64))
			worker("wrong", claim, 401)
			worker(token, map[string]string{"action": "heartbeat", "id": first, "lease": assignment.Lease}, 204)
			if kind == "shared pool" {
				worker(token, map[string]string{"action": "checkout", "id": first, "lease": assignment.Lease}, 200)
			}
			worker(token, map[string]string{"action": "finish", "id": first, "lease": assignment.Lease, "result": "success"}, 204)
			worker(token, claim, 204)
			updatePolicy(f.seed.OutsiderID, true, 200)
			checkPauseViews(false)
			var resumed struct{ ID, Lease string }
			if err := json.Unmarshal(worker(token, claim, 200), &resumed); err != nil || resumed.ID != second || resumed.Lease == "" || resumed.Lease == assignment.Lease {
				t.Fatalf("wrong resumed assignment: %v", err)
			}
		})
	}
}
